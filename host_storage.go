package storeypole

import (
	"encoding/hex"
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

func storagePrimitive(fn *ssa.Function, args []ssa.Value) hostPrimitive {
	switch fn.Pkg.Pkg.Path() {
	case "os":
		return osPrimitive(fn, args)
	case "strings":
		if fn.Name() == "NewReader" && fn.Signature.Recv() == nil {
			return hostPrimitive{kind: "reader_new", cap: capAlloc}
		}
	case "io":
		if fn.Name() == "ReadAll" && fn.Signature.Recv() == nil {
			return hostPrimitive{kind: "reader_read_all", cap: capAlloc}
		}
	case "encoding/hex":
		if fn.Name() == "EncodeToString" && fn.Signature.Recv() == nil {
			return hostPrimitive{kind: "db_encode_key", cap: capAlloc}
		}
	case "net/http":
		if fn.Signature.Recv() == nil {
			return requestPrimitive(fn.Name())
		}
	}
	return hostPrimitive{}
}

func osPrimitive(fn *ssa.Function, args []ssa.Value) hostPrimitive {
	switch {
	case fn.Name() == "OpenRoot" && fn.Signature.Recv() == nil:
		return hostPrimitive{kind: "fs_open", cap: storageRootCapability(args[0]) | capAlloc}
	case hasReceiver(fn, "os", "Root"):
		return filePrimitive(fn.Name(), fileReceiverCapability(args[0]))
	case hasReceiver(fn, "os", "File") && fn.Name() == "WriteString":
		return hostPrimitive{kind: "io_write_string", cap: capIO}
	}
	return hostPrimitive{}
}

func requestPrimitive(name string) hostPrimitive {
	switch name {
	case "Head":
		return hostPrimitive{kind: "http_head", cap: capHTTP}
	case "Get":
		return hostPrimitive{kind: "http_get", cap: capHTTP}
	case "Post":
		return hostPrimitive{kind: "http_post", cap: capHTTP}
	}
	return hostPrimitive{}
}

func filePrimitive(name string, capability capabilitySet) hostPrimitive {
	switch name {
	case "ReadFile":
		return hostPrimitive{kind: "fs_read", cap: capability | capAlloc}
	case "WriteFile":
		return hostPrimitive{kind: "fs_write", cap: capability | capAlloc}
	case "Close":
		return hostPrimitive{kind: "fs_close", cap: capability}
	default:
		return hostPrimitive{}
	}
}

func hasReceiver(fn *ssa.Function, pkg, name string) bool {
	return fn.Signature.Recv() != nil && isNamedPointer(fn.Signature.Recv().Type(), pkg, name)
}

func isNamedPointer(input types.Type, pkg, name string) bool {
	pointer, ok := types.Unalias(input).(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := types.Unalias(pointer.Elem()).(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == pkg && named.Obj().Name() == name
}

func isStdout(value ssa.Value) bool {
	global, ok := value.(*ssa.Global)
	return ok && global.Pkg.Pkg.Path() == "os" && global.Name() == "Stdout"
}

func hostHandleSort(ty types.Type) sort {
	switch {
	case isNamedPointer(ty, "os", "Root"):
		return fsRootHandle
	case isNamedPointer(ty, "os", "File"):
		return stdoutHandle
	case isNamedPointer(ty, "net/http", "Response"):
		return httpResponseHandle
	case netConnType(ty):
		return netConnHandle
	case isContextType(ty):
		return asyncContextHandle
	case isCancelFuncType(ty):
		return asyncCancelHandle
	case isWaitGroupPointer(ty):
		return waitGroupHandle
	case httpReaderType(ty) || ioWriterType(ty):
		return readerHandle
	}
	return 0
}

func (l *lowering) hostResourceCall(op string, args []term, path string, pos token.Pos) ([]term, error) {
	switch op {
	case "fs_open", "fs_read", "fs_write", "fs_close":
		return l.symbolicFS(op, args, path, pos)
	case "db_encode_key":
		text := l.freeValue(textSort, 0)
		l.environment = append(l.environment, stringDomain(text.code))
		return []term{text}, nil
	case "io_write_string":
		if args[0].sort != stdoutHandle {
			return nil, fmt.Errorf("only os.Stdout is modeled for WriteString")
		}
		l.require(path, args[0].code, pos, "stdout must be available before writing")
		count, wait := l.freeValue(integer, 64), l.freeValue(failure, 0)
		length := app("str.len", args[1].code)
		valid := conjunction(app(">=", count.code, "0"), app("<=", count.code, length),
			implication(app("not", wait.code), app("=", count.code, length)))
		l.environment = append(l.environment, implication(path, valid))
		return []term{count, wait}, nil
	case "http_head", "http_get", "http_post":
		return l.symbolicHTTP(op, args, path)
	case "reader_new", "reader_read_all", "reader_close":
		return l.symbolicReader(op, args, path, pos)
	}
	return nil, fmt.Errorf("unmodeled Go host primitive %q", op)
}

func (l *lowering) symbolicFS(op string, args []term, path string, pos token.Pos) ([]term, error) {
	if op == "fs_open" {
		if args[0].code != smtBytes(".") && args[0].code != smtBytes("db") {
			return nil, fmt.Errorf("os.OpenRoot requires the literal workspace root or the dedicated db root")
		}
		root := l.freeValue(fsRootHandle, 0)
		return []term{root, {code: app("not", root.code), sort: failure}}, nil
	}
	if args[0].sort != fsRootHandle {
		return nil, fmt.Errorf("filesystem operation requires a modeled os.Root")
	}
	l.require(path, args[0].code, pos, "filesystem root must be open before use")
	failed := l.freeValue(failure, 0)
	if op == "fs_read" {
		bytes := l.freeValue(bytesSort, 0)
		l.environment = append(l.environment, stringDomain(bytes.code))
		return []term{bytes, failed}, nil
	}
	return []term{failed}, nil
}

type concreteFSRoot struct {
	open       bool
	capability capabilitySet
}

type concreteStdout struct{}

type concreteHTTPResponse struct {
	status int64
	body   *concreteReader
}

func (h *virtualHost) resourceCall(op string, args []concreteValue) ([]concreteValue, error) {
	switch op {
	case "fs_open", "fs_read", "fs_write", "fs_close":
		return h.filesystem(op, args)
	case "db_encode_key":
		if value, ok := args[0].data.([]byte); ok {
			return []concreteValue{{data: hex.EncodeToString(value)}}, nil
		}
		return nil, fmt.Errorf("hex.EncodeToString expects bytes")
	case "io_write_string":
		if _, ok := args[0].data.(concreteStdout); !ok {
			return nil, fmt.Errorf("only os.Stdout is modeled for WriteString")
		}
		data, ok := args[1].data.(string)
		if !ok {
			return nil, fmt.Errorf("stdout expects a string")
		}
		h.stdout.WriteString(data)
		return []concreteValue{concreteInt(int64(len(data)), 64), {}}, nil
	case "http_head", "http_get", "http_post":
		return h.request(op, args)
	case "reader_new", "reader_close", "reader_read_all":
		return concreteReaderCall(op, args)
	}
	return nil, fmt.Errorf("unmodeled Go host primitive %q", op)
}

func (h *virtualHost) filesystem(op string, args []concreteValue) ([]concreteValue, error) {
	if op == "fs_open" {
		var cap capabilitySet
		switch args[0].data {
		case ".":
			cap = capFS
		case "db":
			cap = capDB
		default:
			return nil, fmt.Errorf("os.OpenRoot requires the literal workspace root or the dedicated db root")
		}
		return []concreteValue{{data: &concreteFSRoot{open: true, capability: cap}}, {}}, nil
	}
	root, ok := args[0].data.(*concreteFSRoot)
	if !ok {
		return nil, fmt.Errorf("filesystem root is nil")
	}
	if !root.open {
		return failedFS(op, "virtual filesystem root is closed"), nil
	}
	if op == "fs_close" {
		root.open = false
		return []concreteValue{{}}, nil
	}
	name, ok := args[1].data.(string)
	if !ok {
		return nil, fmt.Errorf("storage path must be a string")
	}
	store, name, err := h.storage(root, name)
	if err != nil {
		return failedFS(op, err.Error()), nil
	}
	if op == "fs_read" {
		data, exists := store[name]
		if !exists {
			return []concreteValue{{data: []byte(nil)}, {data: concreteError("virtual file absent")}}, nil
		}
		return []concreteValue{{data: []byte(data)}, {}}, nil
	}
	data, ok := args[2].data.([]byte)
	if !ok {
		return nil, fmt.Errorf("filesystem write expects bytes")
	}
	store[name] = string(data)
	return []concreteValue{{}}, nil
}

func failedFS(op, detail string) []concreteValue {
	err := concreteValue{data: concreteError(detail)}
	if op == "fs_read" {
		return []concreteValue{{data: []byte(nil)}, err}
	}
	return []concreteValue{err}
}

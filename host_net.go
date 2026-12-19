package storeypole

import (
	"fmt"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

type netFixture struct {
	body    string
	timeout bool
}

type netKey struct {
	network string
	address string
}

type concreteNetConn struct {
	key    netKey
	index  int
	data   string
	closed bool
	host   *virtualHost
}

func (c *concreteNetConn) drain() (string, error) {
	if c.closed {
		return "", fmt.Errorf("virtual net connection is closed")
	}
	content := c.data
	c.data = ""
	return content, nil
}

func netConnType(input types.Type) bool {
	named, ok := types.Unalias(input).(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "net" && named.Obj().Name() == "Conn"
}

func ioWriterType(input types.Type) bool {
	named, ok := types.Unalias(input).(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "io" && named.Obj().Name() == "Writer"
}

func netHostPrimitive(call *ssa.CallCommon) hostPrimitive {
	if call.IsInvoke() && netConnType(call.Value.Type()) {
		switch call.Method.Name() {
		case "Write":
			return hostPrimitive{kind: "net_write", cap: capNet}
		case "Close":
			return hostPrimitive{kind: "net_close", cap: capNet}
		}
		return hostPrimitive{}
	}
	fn := call.StaticCallee()
	if fn == nil || fn.Pkg == nil || fn.Signature.Recv() != nil {
		return hostPrimitive{}
	}
	switch {
	case fn.Pkg.Pkg.Path() == "net" && fn.Name() == "Dial":
		return hostPrimitive{kind: "net_dial", cap: capNet}
	case fn.Pkg.Pkg.Path() == "io" && fn.Name() == "WriteString":
		return hostPrimitive{kind: "net_write_string", cap: capNet}
	default:
		return hostPrimitive{}
	}
}

func (l *lowering) symbolicNet(op string, args []term, path string, pos token.Pos) ([]term, error) {
	switch op {
	case "net_dial":
		if args[0].code != smtBytes("tcp") {
			return nil, fmt.Errorf("net.Dial models only the literal \"tcp\" network")
		}
		conn, failed := l.freeValue(netConnHandle, 0), l.freeValue(failure, 0)
		l.environment = append(l.environment, implication(path, disjunction(conn.code, failed.code)))
		return []term{conn, failed}, nil
	case "net_write", "net_write_string":
		if args[0].sort != netConnHandle {
			return nil, fmt.Errorf("network write requires a modeled net.Conn")
		}
		l.require(path, args[0].code, pos, "network connection must be non-nil")
		count, failed := l.freeValue(integer, 64), l.freeValue(failure, 0)
		length := app("str.len", args[1].code)
		valid := conjunction(app(">=", count.code, "0"), app("<=", count.code, length),
			implication(app("not", failed.code), app("=", count.code, length)))
		l.environment = append(l.environment, implication(path, valid))
		return []term{count, failed}, nil
	case "net_close":
		if args[0].sort != netConnHandle {
			return nil, fmt.Errorf("network close requires a modeled net.Conn")
		}
		l.require(path, args[0].code, pos, "network connection must be non-nil")
		return []term{l.freeValue(failure, 0)}, nil
	default:
		return nil, fmt.Errorf("unmodeled net primitive %q", op)
	}
}

func (h *virtualHost) netCall(op string, args []concreteValue) ([]concreteValue, error) {
	switch op {
	case "net_dial":
		return h.netDial(args)
	case "net_write", "net_write_string":
		return h.netWrite(op, args)
	case "net_close":
		conn, ok := args[0].data.(*concreteNetConn)
		if !ok {
			return nil, fmt.Errorf("network connection is nil")
		}
		conn.closed = true
		return []concreteValue{{}}, nil
	default:
		return nil, fmt.Errorf("unmodeled net primitive %q", op)
	}
}

func (h *virtualHost) netDial(args []concreteValue) ([]concreteValue, error) {
	network, ok := args[0].data.(string)
	if !ok || network != "tcp" {
		return nil, fmt.Errorf("net.Dial models only the literal \"tcp\" network")
	}
	address, ok := args[1].data.(string)
	if !ok {
		return nil, fmt.Errorf("net.Dial expects a string address")
	}
	key := netKey{network: network, address: address}
	idx := len(h.netCalls[key])
	h.netCalls[key] = append(h.netCalls[key], "")
	fixture, found := h.netFixtures[key]
	if !found || fixture.timeout {
		return []concreteValue{{}, {data: concreteError("virtual net connection refused or timed out")}}, nil
	}
	conn := &concreteNetConn{key: key, index: idx, data: fixture.body, host: h}
	return []concreteValue{{data: conn}, {}}, nil
}

func (h *virtualHost) netWrite(op string, args []concreteValue) ([]concreteValue, error) {
	conn, ok := args[0].data.(*concreteNetConn)
	if !ok {
		return nil, fmt.Errorf("network connection is nil")
	}
	if conn.closed {
		return []concreteValue{concreteInt(0, 64), {data: concreteError("virtual net connection is closed")}}, nil
	}
	var payload string
	if op == "net_write" {
		raw, ok := args[1].data.([]byte)
		if !ok {
			return nil, fmt.Errorf("net.Conn.Write expects bytes")
		}
		payload = string(raw)
	} else {
		text, ok := args[1].data.(string)
		if !ok {
			return nil, fmt.Errorf("io.WriteString expects a string")
		}
		payload = text
	}
	h.netCalls[conn.key][conn.index] += payload
	return []concreteValue{concreteInt(int64(len(payload)), 64), {}}, nil
}

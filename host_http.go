package storeypole

import (
	"fmt"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/ssa"
)

func httpReaderType(input types.Type) bool {
	if isNamedPointer(input, "strings", "Reader") {
		return true
	}
	named, ok := types.Unalias(input).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != "io" {
		return false
	}
	return named.Obj().Name() == "Reader" || named.Obj().Name() == "ReadCloser"
}

func streamInterfaceType(input types.Type) bool {
	return httpReaderType(input) || netConnType(input) || ioWriterType(input)
}

func isHTTPBodyClose(call *ssa.CallCommon) bool {
	if !call.IsInvoke() || call.Method.Name() != "Close" {
		return false
	}
	return httpReaderType(call.Value.Type())
}

func hostField(input ssa.Value, index int) string {
	if !isNamedPointer(input.Type(), "net/http", "Response") {
		return ""
	}
	pointer := input.Type().Underlying().(*types.Pointer)
	record := pointer.Elem().Underlying().(*types.Struct)
	if index >= record.NumFields() {
		return ""
	}
	name := record.Field(index).Name()
	if name == "StatusCode" || name == "Body" {
		return name
	}
	return ""
}

func (l *lowering) httpFieldAddress(f frame, input ssa.Value, index int, path string, pos token.Pos) (term, error) {
	response, err := f.value(input)
	if err != nil || response.sort != httpResponseHandle || len(response.fields) != 2 {
		return term{}, fmt.Errorf("expected a modeled HTTP response")
	}
	l.require(path, response.code, pos, "HTTP response must be non-nil")
	name := hostField(input, index)
	if name == "Body" {
		body := response.fields[1]
		body.sort = readerPointer
		return body, nil
	}
	status := response.fields[0]
	status.sort = bytePointer
	return status, nil
}

func (l *lowering) symbolicHTTP(op string, args []term, path string) ([]term, error) {
	if op == "http_post" && args[2].sort != readerHandle {
		return nil, fmt.Errorf("http.Post requires a modeled string body")
	}
	present, failed := l.freeValue(httpResponseHandle, 0), l.freeValue(failure, 0)
	status := l.freeValue(integer, 64)
	body := l.freeValue(readerHandle, 0)
	present.fields = []term{status, body}
	l.environment = append(l.environment, implication(path, disjunction(present.code, failed.code)),
		bounded(status.code, 64), stringDomain(body.code))
	return []term{present, failed}, nil
}

func (l *lowering) symbolicReader(op string, args []term, path string, pos token.Pos) ([]term, error) {
	if op == "reader_new" {
		return []term{{code: args[0].code, sort: readerHandle}}, nil
	}
	if op == "reader_read_all" && args[0].sort == netConnHandle {
		l.require(path, args[0].code, pos, "network connection must be non-nil")
		value, failed := l.freeValue(bytesSort, 0), l.freeValue(failure, 0)
		l.environment = append(l.environment, stringDomain(value.code))
		return []term{value, failed}, nil
	}
	if args[0].sort != readerHandle {
		return nil, fmt.Errorf("reader must come from a modeled Go string, HTTP response, or net.Conn")
	}
	failed := l.freeValue(failure, 0)
	if op == "reader_close" {
		return []term{failed}, nil
	}
	value := l.freeValue(bytesSort, 0)
	l.environment = append(l.environment, stringDomain(value.code))
	return []term{value, failed}, nil
}

type concreteReader struct {
	data   string
	closed bool
}

func (r *concreteReader) drain() (string, error) {
	if r.closed {
		return "", fmt.Errorf("virtual body is closed")
	}
	content := r.data
	r.data = ""
	return content, nil
}

func (h *virtualHost) request(op string, args []concreteValue) ([]concreteValue, error) {
	url, ok := args[0].data.(string)
	if !ok {
		return nil, fmt.Errorf("HTTP request expects a URL")
	}
	method := strings.ToUpper(strings.TrimPrefix(op, "http_"))
	key := httpKey{method: method, url: url}
	body := ""
	if op == "http_post" {
		reader, ok := args[2].data.(*concreteReader)
		if !ok {
			return nil, fmt.Errorf("http.Post expects a modeled body")
		}
		data, err := reader.drain()
		if err != nil {
			return nil, err
		}
		body = data
	}
	h.requests[key] = append(h.requests[key], body)
	response, found := h.responses[key]
	if !found || response.timeout {
		return []concreteValue{{}, {data: concreteError("virtual HTTP timeout")}}, nil
	}
	return []concreteValue{{data: concreteHTTPResponse{status: int64(response.code), body: &concreteReader{data: response.body}}}, {}}, nil
}

func concreteReaderCall(op string, args []concreteValue) ([]concreteValue, error) {
	if op == "reader_new" {
		if text, ok := args[0].data.(string); ok {
			return []concreteValue{{data: &concreteReader{data: text}}}, nil
		}
	}
	if op == "reader_read_all" {
		if conn, ok := args[0].data.(*concreteNetConn); ok {
			data, err := conn.drain()
			if err != nil {
				return []concreteValue{{data: []byte(nil)}, {data: concreteError(err.Error())}}, nil
			}
			return []concreteValue{{data: []byte(data)}, {}}, nil
		}
	}
	reader, ok := args[0].data.(*concreteReader)
	if !ok {
		return nil, fmt.Errorf("reader must come from a modeled Go string, HTTP response, or net.Conn")
	}
	if op == "reader_close" {
		reader.closed = true
		return []concreteValue{{}}, nil
	}
	data, err := reader.drain()
	if err != nil {
		return []concreteValue{{data: []byte(nil)}, {data: concreteError(err.Error())}}, nil
	}
	return []concreteValue{{data: []byte(data)}, {}}, nil
}

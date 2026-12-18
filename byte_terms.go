package storeypole

import (
	"fmt"
	"go/token"
	"go/types"
	"strconv"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
	"golang.org/x/tools/go/ssa"
)

func isByteSlice(ty types.Type) bool {
	slice, ok := ty.Underlying().(*types.Slice)
	return ok && types.Identical(slice.Elem(), types.Typ[types.Byte])
}

func isByteSequence(s sort) bool {
	return s == bytesSort || s == textSort
}

func bytesValue(text string) (string, bool) {
	if value, ok := syntax.DecodeString(strings.TrimPrefix(text, "b")); ok {
		return value, true
	}
	node, err := syntax.ParseExpr(text)
	if err != nil || node.Op != "list" {
		return "", false
	}
	var buffer strings.Builder
	for _, element := range node.Args {
		value, ok := syntax.ParseInteger(element.Text)
		if element.Op != "literal" || !ok || !value.IsUint64() || value.Uint64() > 255 {
			return "", false
		}
		buffer.WriteByte(byte(value.Uint64()))
	}
	return buffer.String(), true
}

func bytesGoLiteral(text string) string {
	return "[]byte(" + strconv.Quote(text) + ")"
}

func decodeBytesGoLiteral(text string) string {
	start := strings.TrimPrefix(text, "[]byte(")
	data, _ := strconv.Unquote(strings.TrimSuffix(start, ")"))
	return data
}

func indexedByte(sequence, index term) (term, string, error) {
	if !isByteSequence(sequence.sort) || index.sort != integer {
		return term{}, "", fmt.Errorf("byte indexing requires a byte sequence or string and integer index")
	}
	safe := conjunction(app(">=", index.code, "0"), app("<", index.code, app("str.len", sequence.code)))
	value := app("-", app("str.to_code", app("str.at", sequence.code, index.code)), "256")
	return term{code: value, sort: integer}, safe, nil
}

func (l *lowering) byteIndex(f frame, input, key ssa.Value, path string, pos token.Pos, address bool) (term, error) {
	args, err := f.arguments([]ssa.Value{input, key})
	if err != nil {
		return term{}, err
	}
	value, safe, err := indexedByte(args[0], args[1])
	if err != nil {
		return term{}, err
	}
	l.require(path, safe, pos, "byte index must be within bounds")
	if address {
		value.sort = bytePointer
	}
	return l.define(value), nil
}

func concreteByteIndex(data, index concreteValue) (concreteValue, error) {
	var text string
	switch value := data.data.(type) {
	case []byte:
		text = string(value)
	case string:
		text = value
	default:
		return concreteValue{}, fmt.Errorf("byte indexing requires a byte sequence")
	}
	position, ok := concreteInt64(index)
	if !ok || position < 0 || position >= int64(len(text)) {
		return concreteValue{}, fmt.Errorf("byte index must be within bounds")
	}
	return concreteInt(int64(text[position]), 0), nil
}

type concreteBytePointer struct {
	value concreteValue
}

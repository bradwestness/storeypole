package storeypole

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type concreteValue struct {
	enum *enumDefinition
	data any
	bits int
}

type concreteError string

func concreteInt(n int64, bits int) concreteValue {
	return concreteValue{data: big.NewInt(n), bits: bits}
}

func concreteInt64(v concreteValue) (int64, bool) {
	n, ok := v.data.(*big.Int)
	if !ok || !n.IsInt64() {
		return 0, false
	}
	return n.Int64(), true
}

func concreteBool(v bool) concreteValue {
	return concreteValue{data: v}
}

func (v concreteValue) report() any {
	switch data := v.data.(type) {
	case *big.Int:
		if data.IsInt64() {
			if v.enum != nil && v.enum.nameOf(data.Int64()) != "" {
				return v.enum.nameOf(data.Int64())
			}
			return data.Int64()
		}
		return json.Number(data.String())
	case string:
		return reportString(data)
	case float64:
		return reportFloat(data)
	case concreteRecord:
		return data.report()
	case concreteRecordAddress:
		value, _ := data.read()
		return value.report()
	case concreteError:
		return "non_nil"
	case []concreteValue:
		values := make([]any, 0, len(data))
		for _, value := range data {
			values = append(values, value.report())
		}
		return values
	default:
		return data
	}
}

func concreteWidth(left, right concreteValue) int {
	return max(left.bits, right.bits)
}

func concreteInteger(v concreteValue, bits int, checked bool) (concreteValue, error) {
	n, ok := v.data.(*big.Int)
	if !ok {
		return concreteValue{}, fmt.Errorf("expected an integer")
	}
	if bits == 0 {
		return concreteValue{data: n}, nil
	}
	if checked && !fitsSigned(n, bits) {
		return concreteValue{}, fmt.Errorf("integer operation must fit in i%d", bits)
	}
	return concreteValue{data: wrapSigned(n, bits), bits: bits}, nil
}

func fitsSigned(n *big.Int, bits int) bool {
	if !n.IsInt64() {
		return false
	}
	if bits == 64 {
		return true
	}
	value := n.Int64()
	limit := int64(1) << (bits - 1)
	return -limit <= value && value < limit
}

func wrapSigned(n *big.Int, bits int) *big.Int {
	modulus := new(big.Int).Lsh(big.NewInt(1), uint(bits))
	value := new(big.Int).Mod(n, modulus)
	if value.Bit(bits-1) == 1 {
		value.Sub(value, modulus)
	}
	return value
}

func concreteEqual(a, b concreteValue) bool {
	if record, ok := a.data.(concreteRecord); ok {
		return record.equal(b)
	}
	if isConcreteFloat(a) || isConcreteFloat(b) {
		left, leftOK := concreteFloat(a)
		right, rightOK := concreteFloat(b)
		return leftOK && rightOK && left == right
	}
	if an, aok := a.data.(*big.Int); aok {
		bn, bok := b.data.(*big.Int)
		return bok && an.Cmp(bn) == 0
	}
	if left, ok := a.data.([]byte); ok {
		right, ok := b.data.([]byte)
		return ok && bytes.Equal(left, right)
	}
	return reflect.DeepEqual(a.data, b.data)
}

func concreteBinary(op string, x, y concreteValue, bits int, checked bool) (concreteValue, error) {
	if isConcreteFloat(x) || isConcreteFloat(y) {
		return concreteFloatOperation(op, x, y)
	}
	if op == "==" || op == "!=" {
		return concreteBool(concreteEqual(x, y) == (op == "==")), nil
	}
	if a, ok := x.data.(string); ok && syntax.IsOrdering(op) {
		if b, ok := y.data.(string); ok {
			return compareConcrete(op, strings.Compare(a, b)), nil
		}
	}
	a, aok := x.data.(*big.Int)
	b, bok := y.data.(*big.Int)
	if !aok || !bok {
		return concreteValue{}, fmt.Errorf("invalid operands for %s", op)
	}
	if syntax.IsOrdering(op) {
		return compareConcrete(op, a.Cmp(b)), nil
	}
	if bitwiseOperators[op] != "" {
		return concreteBitwise(op, x, y, checked)
	}
	return concreteArithmetic(op, a, b, bits, checked)
}

func compareConcrete(op string, order int) concreteValue {
	switch op {
	case "<":
		return concreteBool(order < 0)
	case "<=":
		return concreteBool(order <= 0)
	case ">":
		return concreteBool(order > 0)
	default:
		return concreteBool(order >= 0)
	}
}

func concreteArithmetic(op string, a, b *big.Int, bits int, checked bool) (concreteValue, error) {
	result := new(big.Int)
	switch op {
	case "+":
		result.Add(a, b)
	case "-":
		result.Sub(a, b)
	case "*":
		result.Mul(a, b)
	case "/", "%":
		if b.Sign() == 0 {
			return concreteValue{}, fmt.Errorf("divisor must be nonzero")
		}
		if checked && bits != 0 && !fitsSigned(new(big.Int).Quo(a, b), bits) {
			return concreteValue{}, fmt.Errorf("signed division or remainder must stay in range")
		}
		if op == "/" {
			result.Quo(a, b)
		} else {
			result.Rem(a, b)
		}
	default:
		return concreteValue{}, fmt.Errorf("unsupported arithmetic operator %s", op)
	}
	return concreteInteger(concreteValue{data: result}, bits, checked)
}

func concreteBitwise(op string, x, y concreteValue, checked bool) (concreteValue, error) {
	bits, err := bitwiseWidth(op, x.bits, y.bits)
	if err != nil {
		return concreteValue{}, err
	}
	left, err := concreteInteger(x, bits, checked)
	if err != nil {
		return concreteValue{}, err
	}
	a := left.data.(*big.Int)
	b := y.data.(*big.Int)
	result := new(big.Int)
	switch op {
	case "<<", ">>":
		return concreteShift(op, a, b, bits, checked)
	case "&", "|", "^", "&^":
		right, err := concreteInteger(y, bits, checked)
		if err != nil {
			return concreteValue{}, err
		}
		b = right.data.(*big.Int)
		switch op {
		case "&":
			result.And(a, b)
		case "|":
			result.Or(a, b)
		case "^":
			result.Xor(a, b)
		case "&^":
			result.AndNot(a, b)
		}
	}
	return concreteValue{data: result, bits: bits}, nil
}

func concreteShift(op string, a, b *big.Int, bits int, checked bool) (concreteValue, error) {
	if b.Sign() < 0 {
		return concreteValue{}, fmt.Errorf("negative shift count")
	}
	count := uint(bits)
	if b.IsUint64() && b.Uint64() < uint64(bits) {
		count = uint(b.Uint64())
	}
	result := new(big.Int)
	if op == ">>" {
		result.Rsh(a, count)
	} else {
		result.Lsh(a, count)
	}
	return concreteInteger(concreteValue{data: result}, bits, checked)
}

package storeypole

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
)

var coreDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:_[0-9]+)*(?:\.[0-9]+(?:_[0-9]+)*)?)(?:[eE][+-]?[0-9]+)?$`)

func parseFloatLiteral(text string) (float64, bool) {
	if !coreDecimal.MatchString(text) {
		return 0, false
	}
	value, err := strconv.ParseFloat(text, 64)
	return value, err == nil && !math.IsInf(value, 0) && !math.IsNaN(value)
}

func fpCode(value float64) string {
	return fmt.Sprintf("((_ to_fp 11 53) #x%016x)", math.Float64bits(value))
}

func fpFromInt(code string) string {
	return app("(_ to_fp 11 53)", "RNE", app("to_real", code))
}

func fpOperand(value term) (string, bool) {
	switch value.sort {
	case floating:
		return value.code, true
	case integer:
		return fpFromInt(value.code), true
	}
	return "", false
}

func floatOperation(op string, left, right term) (term, error) {
	x, xok := fpOperand(left)
	y, yok := fpOperand(right)
	if !xok || !yok {
		return term{}, fmt.Errorf("incompatible floating-point operands for %s", op)
	}
	return fpBinary(op, x, y)
}

func fpBinary(op, x, y string) (term, error) {
	if op == "!=" {
		return term{code: app("not", app("fp.eq", x, y)), sort: boolean}, nil
	}
	if operator := floatCompare[op]; operator != "" {
		return term{code: app(operator, x, y), sort: boolean}, nil
	}
	if operator := floatArithmetic[op]; operator != "" {
		return term{code: app(operator, "RNE", x, y), sort: floating}, nil
	}
	return term{}, fmt.Errorf("unsupported floating-point operator %s", op)
}

var floatCompare = map[string]string{"==": "fp.eq", "<": "fp.lt", "<=": "fp.leq", ">": "fp.gt", ">=": "fp.geq"}
var floatArithmetic = map[string]string{"+": "fp.add", "-": "fp.sub", "*": "fp.mul", "/": "fp.div"}

func concreteFloat(value concreteValue) (float64, bool) {
	if n, ok := value.data.(float64); ok {
		return n, true
	}
	if n, ok := concreteInt64(value); ok {
		return float64(n), true
	}
	return 0, false
}

func concreteFloatOperation(op string, left, right concreteValue) (concreteValue, error) {
	x, xok := concreteFloat(left)
	y, yok := concreteFloat(right)
	if !xok || !yok {
		return concreteValue{}, fmt.Errorf("incompatible floating-point operands for %s", op)
	}
	switch op {
	case "==":
		return concreteBool(x == y), nil
	case "!=":
		return concreteBool(x != y), nil
	case "<":
		return concreteBool(x < y), nil
	case "<=":
		return concreteBool(x <= y), nil
	case ">":
		return concreteBool(x > y), nil
	case ">=":
		return concreteBool(x >= y), nil
	case "+":
		return concreteValue{data: x + y}, nil
	case "-":
		return concreteValue{data: x - y}, nil
	case "*":
		return concreteValue{data: x * y}, nil
	case "/":
		return concreteValue{data: x / y}, nil
	}
	return concreteValue{}, fmt.Errorf("unsupported floating-point operator %s", op)
}

func isConcreteFloat(value concreteValue) bool {
	_, ok := value.data.(float64)
	return ok
}

func reportFloat(number float64) any {
	switch {
	case math.IsNaN(number):
		return "NaN"
	case math.IsInf(number, 1):
		return "+Inf"
	case math.IsInf(number, -1):
		return "-Inf"
	default:
		return number
	}
}

package storeypole

import (
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type concreteScope struct {
	records  map[string]*recordDefinition
	run      *concreteRun
	entries  map[string]entry
	names    map[string]concreteValue
	overflow overflowMode
}

func (s concreteScope) value(expr *syntax.Expr) (concreteValue, error) {
	switch expr.Op {
	case "literal", "name":
		return s.atom(expr.Text)
	case "if":
		return s.choose(expr.Args)
	case "and", "or", "implies":
		return s.logic(expr.Op, expr.Args)
	case "chain":
		return s.chain(expr.Args)
	case "between":
		return s.between(expr.Args)
	case "call":
		switch expr.Text {
		case "forall", "exists", "count":
			return s.quantify(expr.Text, expr.Args)
		case "permutation":
			return s.permutation(expr.Args)
		}
		if s.records[expr.Text] != nil {
			return s.recordLiteral(expr.Text, expr.Args)
		}
		args, err := s.arguments(expr.Args)
		if err != nil {
			return concreteValue{}, err
		}
		return s.call(expr.Text, args)
	case "list":
		args, err := s.arguments(expr.Args)
		return concreteValue{data: args}, err
	case "member":
		return s.member(expr)
	case "is", "is not":
		return s.variant(expr)
	case "record":
		return s.recordLiteral(expr.Text, expr.Args)
	default:
		return s.operation(expr)
	}
}

func (s concreteScope) variant(expr *syntax.Expr) (concreteValue, error) {
	v, err := s.value(expr.Args[0])
	if err != nil {
		return concreteValue{}, err
	}
	member, ok := v.enum.member(expr.Text)
	integer, valid := concreteInt64(v)
	if !ok || !valid {
		return concreteValue{}, fmt.Errorf("invalid enum variant %q", expr.Text)
	}
	return concreteBool((integer == member.value) == (expr.Op == "is")), nil
}

func (s concreteScope) member(expr *syntax.Expr) (concreteValue, error) {
	if expr.Args[0].Op == "name" {
		if value, known := s.names[expr.Args[0].Text+"."+expr.Text]; known {
			return value, nil
		}
	}
	base, err := s.value(expr.Args[0])
	if err != nil {
		return concreteValue{}, err
	}
	if record, ok := base.data.(concreteRecord); ok {
		return record.field(record.model.index(expr.Text))
	}
	return concreteValue{}, fmt.Errorf("unknown executable field %q", expr.Text)
}

func (s concreteScope) atom(text string) (concreteValue, error) {
	switch text {
	case "true", "false":
		return concreteBool(text == "true"), nil
	case "nil", "unit":
		return concreteValue{}, nil
	case "non_nil":
		return concreteValue{data: concreteError("")}, nil
	}
	if value, ok := s.names[text]; ok {
		return value, nil
	}
	if number, ok := syntax.ParseInteger(text); ok {
		return concreteValue{data: number}, nil
	}
	if value, ok := parseFloatLiteral(text); ok {
		return concreteValue{data: value}, nil
	}
	if value, ok := syntax.DecodeString(strings.TrimPrefix(text, "b")); ok {
		if strings.HasPrefix(text, "b") {
			return concreteValue{data: []byte(value)}, nil
		}
		return concreteValue{data: value}, nil
	}
	return concreteValue{}, fmt.Errorf("unknown executable identifier or literal %q", text)
}

func (s concreteScope) arguments(args []*syntax.Expr) ([]concreteValue, error) {
	values := make([]concreteValue, 0, len(args))
	for _, arg := range args {
		value, err := s.value(arg)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func (s concreteScope) boolean(expr *syntax.Expr) (bool, error) {
	value, err := s.value(expr)
	if err != nil {
		return false, err
	}
	result, ok := value.data.(bool)
	if !ok {
		return false, fmt.Errorf("expected a Boolean expression")
	}
	return result, nil
}

func (s concreteScope) choose(args []*syntax.Expr) (concreteValue, error) {
	state, err := s.boolean(args[0])
	if err != nil {
		return concreteValue{}, err
	}
	if state {
		return s.value(args[1])
	}
	return s.value(args[2])
}

func (s concreteScope) logic(op string, args []*syntax.Expr) (concreteValue, error) {
	left, err := s.boolean(args[0])
	if err != nil {
		return concreteValue{}, err
	}
	switch {
	case op == "and" && !left:
		return concreteBool(false), nil
	case op == "or" && left, op == "implies" && !left:
		return concreteBool(true), nil
	}
	right, err := s.boolean(args[1])
	return concreteBool(right), err
}

func (s concreteScope) chain(tests []*syntax.Expr) (concreteValue, error) {
	for _, test := range tests {
		passed, err := s.boolean(test)
		if err != nil || !passed {
			return concreteBool(false), err
		}
	}
	return concreteBool(true), nil
}

func (s concreteScope) between(args []*syntax.Expr) (concreteValue, error) {
	value, err := s.value(args[0])
	if err != nil {
		return concreteValue{}, err
	}
	low, err := s.value(args[1])
	if err != nil {
		return concreteValue{}, err
	}
	result, err := concreteBinary("<=", low, value, 0, false)
	if err != nil || result.data != true {
		return result, err
	}
	high, err := s.value(args[2])
	if err != nil {
		return concreteValue{}, err
	}
	return concreteBinary("<=", value, high, 0, false)
}

func (s concreteScope) operation(expr *syntax.Expr) (concreteValue, error) {
	args, err := s.arguments(expr.Args)
	if err != nil {
		return concreteValue{}, err
	}
	var width int
	if s.overflow == bitVectorOverflow {
		width = args[0].bits
		if len(args) == 2 {
			width = concreteWidth(args[0], args[1])
		}
	}
	if len(args) == 1 {
		return concreteUnary(expr.Op, args[0], width, false)
	}
	return concreteBinary(expr.Op, args[0], args[1], width, s.overflow != bitVectorOverflow)
}

func (s concreteScope) call(name string, args []concreteValue) (concreteValue, error) {
	if target, known := s.entries[name]; known {
		current, err := s.run.invoke(target, args)
		return invocationValue(current), err
	}
	if name == "tag" && len(args) == 1 && args[0].enum != nil {
		n, _ := concreteInt64(args[0])
		for i, member := range args[0].enum.members {
			if member.value == n {
				return concreteInt(int64(i), 64), nil
			}
		}
	}
	return concretePrimitive(name, args)
}

func invocationValue(current invocation) concreteValue {
	switch len(current.output) {
	case 0:
		return concreteValue{}
	case 1:
		return current.output[0]
	default:
		return concreteValue{data: current.output}
	}
}

func concreteArgument(e entry, value concreteValue, ty string) (concreteValue, error) {
	if name, mut := strings.CutPrefix(ty, "*"); mut {
		if ptr, ok := value.data.(concreteRecordAddress); ok {
			return value, ptr.record.invariants()
		}
		record, ok := value.data.(concreteRecord)
		if !ok || e.records[name] != record.model {
			return concreteValue{}, fmt.Errorf("expected a mutable Go record %s", ty)
		}
		copy := concreteRecord{model: record.model, fields: slices.Clone(record.fields)}
		return concreteValue{data: concreteRecordAddress{record: &copy}}, copy.invariants()
	}
	if model := e.records[ty]; model != nil {
		record, ok := value.data.(concreteRecord)
		if !ok || record.model != model {
			return concreteValue{}, fmt.Errorf("expected a Go record %s", ty)
		}
		return value, record.invariants()
	}
	if enum := e.enums[ty]; enum != nil {
		n, ok := value.data.(*big.Int)
		if !ok || !n.IsInt64() || enum.nameOf(n.Int64()) == "" {
			return concreteValue{}, fmt.Errorf("expected an enumerated member of %s", ty)
		}
		value := concreteInt(n.Int64(), enum.bits)
		value.enum = enum
		return value, nil
	}
	return concreteAsType(value, ty)
}

func concreteAsType(value concreteValue, ty string) (concreteValue, error) {
	var valid bool
	switch ty {
	case "int32":
		return concreteInteger(value, 32, true)
	case "int64":
		return concreteInteger(value, 64, true)
	case "bool":
		_, valid = value.data.(bool)
	case "string":
		_, valid = value.data.(string)
	case "[]byte":
		_, valid = value.data.([]byte)
	case "float64":
		number, ok := concreteFloat(value)
		if ok {
			return concreteValue{data: number}, nil
		}
	case "error":
		_, valid = value.data.(concreteError)
		valid = valid || value.data == nil
	}
	if !valid {
		return concreteValue{}, fmt.Errorf("expected %s, got %T", ty, value.data)
	}
	return value, nil
}

func concretePrimitive(name string, args []concreteValue) (concreteValue, error) {
	if len(args) == 1 && name == "len" {
		if values, ok := args[0].data.([]concreteValue); ok {
			return concreteInt(int64(len(values)), 64), nil
		}
	}
	if len(args) == 2 && (name == "load" || name == "load_u8") {
		return loadConcrete(name, args[0], args[1])
	}
	text := make([]string, 0, len(args))
	for _, arg := range args {
		switch value := arg.data.(type) {
		case string:
			text = append(text, value)
		case []byte:
			text = append(text, string(value))
		default:
			return concreteValue{}, fmt.Errorf("%s expects string or bytes arguments", name)
		}
	}
	return concreteTextPrimitive(name, text)
}

func concreteTextPrimitive(name string, text []string) (concreteValue, error) {
	switch len(text) {
	case 1:
		v, ok := concreteStringPredicate(name, text[0])
		if ok {
			return v, nil
		}
	case 2:
		switch name {
		case "starts_with":
			return concreteBool(strings.HasPrefix(text[0], text[1])), nil
		case "ends_with":
			return concreteBool(strings.HasSuffix(text[0], text[1])), nil
		case "contains":
			return concreteBool(strings.Contains(text[0], text[1])), nil
		case "bytes_equal":
			return concreteBool(text[0] == text[1]), nil
		}
	}
	return concreteValue{}, fmt.Errorf("unknown executable function or wrong argument count for %s", name)
}

func loadConcrete(name string, data, index concreteValue) (concreteValue, error) {
	if values, ok := data.data.([]concreteValue); ok && name == "load" {
		i, valid := concreteInt64(index)
		if !valid || i < 0 || i >= int64(len(values)) {
			return concreteValue{}, fmt.Errorf("collection index must be within bounds")
		}
		return values[i], nil
	}
	return concreteByteIndex(data, index)
}

func concreteStringPredicate(name, text string) (concreteValue, bool) {
	switch name {
	case "len":
		return concreteInt(int64(len(text)), 64), true
	case "is_empty":
		return concreteBool(len(text) == 0), true
	case "is_ascii":
		return concreteBool(everyByte(text, func(b byte) bool { return b <= 127 })), true
	case "is_ascii_printable":
		return concreteBool(everyByte(text, func(b byte) bool { return 32 <= b && b <= 126 })), true
	case "has_control_chars":
		return concreteBool(!everyByte(text, func(b byte) bool { return b >= 32 && b != 127 })), true
	case "is_ascii_alphanumeric":
		return concreteBool(everyByte(text, func(b byte) bool {
			return 'A' <= b && b <= 'Z' || 'a' <= b && b <= 'z' || '0' <= b && b <= '9'
		})), true
	}
	return concreteValue{}, false
}

func everyByte(text string, predicate func(byte) bool) bool {
	for i := range len(text) {
		if !predicate(text[i]) {
			return false
		}
	}
	return true
}

func executableNames(e entry) (map[string]concreteValue, error) {
	names := make(map[string]concreteValue, len(e.constants))
	for _, enum := range e.enums {
		for _, member := range enum.members {
			value := concreteInt(member.value, enum.bits)
			value.enum = enum
			names[member.name], names[enum.name+"."+member.name] = value, value
		}
	}
	for name, value := range e.constants {
		literal, err := (concreteScope{}).atom(value.raw)
		if err != nil {
			// Integer constants may contain grouping separators.
			literal, err = (concreteScope{}).atom(value.normalized)
		}
		if err != nil {
			return nil, fmt.Errorf("constant %s: %w", name, err)
		}
		names[name] = literal
	}
	return names, nil
}

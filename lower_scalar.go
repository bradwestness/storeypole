package storeypole

import (
	"fmt"
	"go/token"
	"strconv"

	"golang.org/x/tools/go/ssa"
)

func (l *lowering) scalar(f frame, inst ssa.Instruction, path string) (term, error) {
	switch node := inst.(type) {
	case *ssa.BinOp:
		return l.operation(f, node, path)
	case *ssa.Alloc:
		return l.recordAllocation(f, node)
	case *ssa.Field:
		return f.field(node.X, node.Field)
	case *ssa.FieldAddr:
		if hostField(node.X, node.Field) != "" {
			return l.httpFieldAddress(f, node.X, node.Field, path, node.Pos())
		}
		return f.fieldAddress(node.X, node.Field)
	case *ssa.Index:
		return l.byteIndex(f, node.X, node.Index, path, node.Pos(), false)
	case *ssa.IndexAddr:
		return l.byteIndex(f, node.X, node.Index, path, node.Pos(), true)
	case *ssa.UnOp:
		return l.unary(f, node, path)
	case *ssa.Convert:
		return l.conversion(f, node, path)
	case *ssa.MakeInterface:
		return f.boxInterface(node)
	case *ssa.ChangeInterface:
		return f.readerInterface(node.X)
	case *ssa.ChangeType:
		value, err := f.value(node.X)
		target, _ := scalarType(node.Type())
		if err == nil && target == value.sort {
			return value, nil
		}
	}
	return term{}, fmt.Errorf("unsupported scalar SSA operation %T: %s", inst, inst)
}

func (l *lowering) unary(f frame, node *ssa.UnOp, path string) (term, error) {
	if node.Op == token.MUL && isStdout(node.X) {
		return term{code: "true", sort: stdoutHandle}, nil
	}
	value, err := f.value(node.X)
	if err != nil {
		return term{}, err
	}
	if node.Op == token.MUL && value.address != nil {
		return f.dereference(value.address)
	}
	if node.Op == token.MUL {
		switch value.sort {
		case bytePointer:
			return term{code: value.code, sort: integer}, nil
		case readerPointer:
			return term{code: value.code, sort: readerHandle}, nil
		case errorValuePointer:
			return term{code: "true", sort: errorValue}, nil
		}
	}
	if node.Op == token.SUB && value.sort == floating {
		return l.define(term{code: app("fp.neg", value.code), sort: floating}), nil
	}
	if node.Op == token.NOT && value.sort == boolean {
		return l.define(term{code: app("not", value.code), sort: boolean}), nil
	}
	_, bits := scalarType(node.Type())
	return l.signedUnary(node, value, bits, path)
}

func (l *lowering) signedUnary(node *ssa.UnOp, value term, bits int, path string) (term, error) {
	if value.sort == integer && bits > 0 {
		switch node.Op {
		case token.SUB:
			return l.integerResult(app("-", value.code), bits, path, node.Pos()), nil
		case token.XOR:
			return l.define(term{code: app("-", app("-", value.code), "1"), sort: integer, bits: bits}), nil
		}
	}
	return term{}, fmt.Errorf("unsupported Go unary operation %s", node)
}

func (l *lowering) conversion(f frame, node *ssa.Convert, path string) (term, error) {
	value, err := f.value(node.X)
	if err != nil {
		return term{}, err
	}
	target, bits := scalarType(node.Type())
	if target == floating && value.sort == integer {
		return l.define(term{code: fpFromInt(value.code), sort: floating}), nil
	}
	if target == integer && value.sort == integer && bits != 0 {
		return l.integerResult(value.code, bits, path, node.Pos()), nil
	}
	if isByteSequence(target) && isByteSequence(value.sort) {
		return term{code: value.code, sort: target}, nil
	}
	return term{}, fmt.Errorf("unsupported Go conversion %s", node)
}

func (l *lowering) operation(f frame, node *ssa.BinOp, path string) (term, error) {
	args, err := f.arguments([]ssa.Value{node.X, node.Y})
	if err != nil {
		return term{}, err
	}
	left, right := args[0], args[1]
	if op := node.Op.String(); bitwiseOperators[op] != "" {
		return l.bitwise(node, path, left, right)
	}

	if left.sort == floating || right.sort == floating {
		value, err := floatOperation(node.Op.String(), left, right)
		if err != nil {
			return term{}, err
		}
		return l.define(value), nil
	}
	if left.sort == bytesSort || right.sort == bytesSort {
		return term{}, fmt.Errorf("byte slice identity in Go is unsupported; use bytes.Equal for byte equality")
	}
	return l.integerOperation(node, path, left, right)
}

func (l *lowering) integerOperation(node *ssa.BinOp, path string, left, right term) (term, error) {
	switch node.Op {
	case token.ADD, token.SUB, token.MUL, token.LSS, token.LEQ, token.GTR, token.GEQ, token.EQL, token.NEQ:
		value, err := binaryTerm(node.Op.String(), left, right)
		if err != nil {
			return term{}, err
		}
		if value.sort == integer {
			if _, bits := scalarType(node.Type()); bits > 0 {
				return l.integerResult(value.code, bits, path, node.Pos()), nil
			}
			return term{}, fmt.Errorf("integer operation %s needs a fixed-width signed result", node.Op)
		}
		return l.define(value), nil
	case token.QUO, token.REM:
		if _, bits := scalarType(node.Type()); bits > 0 && left.sort == integer && right.sort == integer {
			return l.division(node, left.code, right.code, bits, path), nil
		}
	}
	return term{}, fmt.Errorf("unsupported Go operator %s or operand types", node.Op)
}

func (l *lowering) bitwise(node *ssa.BinOp, path string, left, right term) (term, error) {
	if l.overflow == unboundedOverflow {
		return term{}, fmt.Errorf("bitwise operators in Go require checked or bv mode")
	}
	value, safe, err := bitwiseTerm(node.Op.String(), left, right, l.overflow)
	if err != nil {
		return term{}, err
	}
	l.require(path, safe, node.Pos(), "bitwise operation must use a non-negative shift count and stay in range")
	return l.define(value), nil
}

func (l *lowering) division(node *ssa.BinOp, left, right string, bits int, path string) term {
	lower, _ := signedBounds(bits)
	l.require(path, app("distinct", right, "0"), node.Pos(), "divisor must be nonzero")
	code := integerDivision(node.Op.String(), left, right)
	if l.overflow != checkedOverflow {
		return l.integerResult(code, bits, path, node.Pos())
	}
	l.require(path, app("not", conjunction(app("=", left, lower), app("=", right, "(- 1)"))), node.Pos(), "signed division or remainder must stay in range")
	return l.define(term{code: code, sort: integer, bits: bits})
}

func integerDivision(op, left, right string) string {
	quotient := app("div", abs(left), abs(right))
	truncated := app("ite", app("=", app("<", left, "0"), app("<", right, "0")), quotient, app("-", quotient))
	if op == "%" {
		return app("-", left, app("*", right, truncated))
	}
	return truncated
}

func abs(value string) string { return app("ite", app("<", value, "0"), app("-", value), value) }

func (l *lowering) integerResult(code string, bits int, path string, pos token.Pos) term {
	if l.overflow == bitVectorOverflow {
		return l.define(term{code: signedBits(asBits(code, bits), bits), sort: integer, bits: bits})
	}
	value := l.define(term{code: code, sort: integer, bits: bits})
	if l.overflow == checkedOverflow {
		l.require(path, bounded(value.code, bits), pos, fmt.Sprintf("integer operation must fit in i%d", bits))
	}
	return value
}

func bounded(code string, bits int) string {
	lower, upper := signedBounds(bits)
	return conjunction(app("<=", lower, code), app("<=", code, upper))
}

func signedBounds(bits int) (string, string) {
	magnitude := uint64(1) << (bits - 1)
	return app("-", strconv.FormatUint(magnitude, 10)), strconv.FormatUint(magnitude-1, 10)
}

func (f frame) boxInterface(node *ssa.MakeInterface) (term, error) {
	if boxesError(node) {
		if _, err := f.value(node.X); err != nil {
			return term{}, err
		}
		return term{code: "true", sort: failure}, nil
	}
	if isModeledPanicInterface(node) {
		return f.value(node.X)
	}
	return f.readerInterface(node.X)
}

func (f frame) readerInterface(input ssa.Value) (term, error) {
	value, err := f.value(input)
	if err != nil {
		return term{}, err
	}
	if value.sort != readerHandle && value.sort != netConnHandle {
		return term{}, fmt.Errorf("unsupported Go interface value")
	}
	return value, nil
}

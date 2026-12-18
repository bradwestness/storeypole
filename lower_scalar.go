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
	case *ssa.UnOp:
		value, err := f.value(node.X)
		if err != nil {
			return term{}, err
		}
		if node.Op == token.NOT && value.sort == boolean {
			return l.define(term{code: app("not", value.code), sort: boolean}), nil
		}
		if _, bits := scalarType(node.Type()); node.Op == token.SUB && value.sort == integer && bits > 0 {
			return l.checked(app("-", value.code), bits, path, node.Pos()), nil
		}
	case *ssa.Convert:
		return l.conversion(f, node, path)
	case *ssa.ChangeType:
		value, err := f.value(node.X)
		target, _ := scalarType(node.Type())
		if err == nil && target == value.sort {
			return value, nil
		}
	}
	return term{}, fmt.Errorf("unsupported scalar SSA operation %T: %s", inst, inst)
}

func (l *lowering) conversion(f frame, node *ssa.Convert, path string) (term, error) {
	value, err := f.value(node.X)
	if err != nil {
		return term{}, err
	}
	if target, bits := scalarType(node.Type()); target == integer && value.sort == integer {
		return l.checked(value.code, bits, path, node.Pos()), nil
	}
	return term{}, fmt.Errorf("unsupported Go conversion %s", node)
}

func (l *lowering) operation(f frame, node *ssa.BinOp, path string) (term, error) {
	args, err := f.arguments([]ssa.Value{node.X, node.Y})
	if err != nil {
		return term{}, err
	}
	left, right := args[0], args[1]
	switch node.Op {
	case token.ADD, token.SUB, token.MUL, token.LSS, token.LEQ, token.GTR, token.GEQ, token.EQL, token.NEQ:
		value, err := binaryTerm(node.Op.String(), left, right)
		if err != nil {
			return term{}, err
		}
		if value.sort == integer {
			if _, bits := scalarType(node.Type()); bits > 0 {
				return l.checked(value.code, bits, path, node.Pos()), nil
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

func (l *lowering) division(node *ssa.BinOp, left, right string, bits int, path string) term {
	lower, _ := signedBounds(bits)
	l.require(path, app("distinct", right, "0"), node.Pos(), "divisor must be nonzero")
	l.require(path, app("not", conjunction(app("=", left, lower), app("=", right, "(- 1)"))), node.Pos(), "signed division or remainder must stay in range")
	quotient := app("div", abs(left), abs(right))
	truncated := app("ite", app("=", app("<", left, "0"), app("<", right, "0")), quotient, app("-", quotient))
	if node.Op == token.REM {
		truncated = app("-", left, app("*", right, truncated))
	}
	return l.define(term{code: truncated, sort: integer})
}

func abs(value string) string { return app("ite", app("<", value, "0"), app("-", value), value) }

func (l *lowering) checked(code string, bits int, path string, pos token.Pos) term {
	value := l.define(term{code: code, sort: integer})
	l.require(path, bounded(value.code, bits), pos, fmt.Sprintf("integer operation must fit in i%d", bits))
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

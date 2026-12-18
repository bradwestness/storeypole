package storeypole

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strconv"

	"golang.org/x/tools/go/ssa"
)

type definition struct {
	name string
	term term
}

type obligation struct {
	path string
	test string
	pos  token.Pos
	note string
}

type returned struct {
	path   string
	values []term
}

type lowering struct {
	definitions []definition
	safety      []obligation
	entries     map[*ssa.Function]entry
	stack       map[*ssa.Function]bool
	steps       int
}

type frame struct {
	values  map[ssa.Value][]term
	visited map[*ssa.BasicBlock]bool
}

func (l *lowering) function(fn *ssa.Function, args []term, path string) ([]returned, error) {
	if l.stack[fn] {
		return nil, fmt.Errorf("recursive call to %s is unsupported", fn)
	}
	if len(fn.Params) != len(args) || len(fn.Blocks) == 0 || len(fn.FreeVars) != 0 || fn.Signature.TypeParams().Len() > 0 {
		return nil, fmt.Errorf("cannot lower the signature of %s", fn)
	}
	l.stack[fn] = true
	defer delete(l.stack, fn)
	f := frame{values: make(map[ssa.Value][]term), visited: make(map[*ssa.BasicBlock]bool)}
	for i, param := range fn.Params {
		if expected, _ := scalarType(param.Type()); expected != args[i].sort {
			return nil, fmt.Errorf("unsupported type for parameter %s in %s", param.Name(), fn)
		}
		f.values[param] = []term{args[i]}
	}
	return l.block(f, fn.Blocks[0], nil, path)
}

func (l *lowering) block(f frame, block, previous *ssa.BasicBlock, path string) ([]returned, error) {
	if f.visited[block] {
		return nil, fmt.Errorf("loops are unsupported in %s", block.Parent())
	}
	f.visited[block] = true
	defer delete(f.visited, block)
	f.values = maps.Clone(f.values)
	for _, inst := range block.Instrs {
		l.steps++
		if l.steps > 2048 {
			return nil, fmt.Errorf("symbolic execution budget exceeded in %s", block.Parent())
		}
		switch node := inst.(type) {
		case *ssa.Return:
			values, err := f.arguments(node.Results)
			return []returned{{path: path, values: values}}, err
		case *ssa.Jump:
			return l.block(f, block.Succs[0], block, path)
		case *ssa.If:
			return l.branch(f, node, block, path)
		default:
			if err := l.assign(f, inst, block, previous, path); err != nil {
				return nil, err
			}
		}
	}
	return nil, fmt.Errorf("no supported terminator in %s", block.Parent())
}

func (l *lowering) branch(f frame, node *ssa.If, block *ssa.BasicBlock, path string) ([]returned, error) {
	condition, err := f.value(node.Cond)
	if err != nil {
		return nil, err
	}
	if condition.sort != boolean {
		return nil, fmt.Errorf("expected a Boolean branch condition")
	}
	yes, err := l.block(f, block.Succs[0], block, conjunction(path, condition.code))
	if err != nil {
		return nil, err
	}
	no, err := l.block(f, block.Succs[1], block, conjunction(path, app("not", condition.code)))
	return append(yes, no...), err
}

func (l *lowering) assign(f frame, inst ssa.Instruction, block, previous *ssa.BasicBlock, path string) error {
	var values []term
	var err error
	switch node := inst.(type) {
	case *ssa.Phi:
		for i, predecessor := range block.Preds {
			if previous == predecessor {
				values, err = f.arguments([]ssa.Value{node.Edges[i]})
				break
			}
		}
	case *ssa.Extract:
		tuple := f.values[node.Tuple]
		if node.Index < len(tuple) {
			values = []term{tuple[node.Index]}
		}
	case *ssa.Call:
		values, err = l.call(f, node, path)
	default:
		var value term
		value, err = l.scalar(f, inst, path)
		values = []term{value}
	}
	if err != nil {
		return err
	}
	value, ok := inst.(ssa.Value)
	if !ok || len(values) == 0 {
		return fmt.Errorf("unsupported SSA value %T", inst)
	}
	f.values[value] = values
	return nil
}

func (l *lowering) call(f frame, node *ssa.Call, path string) ([]term, error) {
	call := node.Common()
	if isErrorNew(call) {
		return []term{{code: "true", sort: failure}}, nil
	}
	callee := call.StaticCallee()
	if callee == nil {
		return nil, fmt.Errorf("cannot lower dynamic call")
	}
	args, err := f.arguments(call.Args)
	if err != nil {
		return nil, err
	}
	if spec, ok := l.entries[callee]; ok {
		givens, err := preconditions(spec, args)
		if err != nil {
			return nil, err
		}
		for _, given := range givens {
			l.require(path, given, node.Pos(), "call must satisfy the preconditions of "+spec.name)
		}
	}
	returns, err := l.function(callee, args, path)
	if err != nil {
		return nil, err
	}
	return l.mergeReturns(returns, path, node.Pos())
}

func (l *lowering) mergeReturns(returns []returned, path string, pos token.Pos) ([]term, error) {
	if len(returns) == 0 {
		return nil, fmt.Errorf("callee has no supported return path")
	}
	paths := make([]string, 0, len(returns))
	for _, result := range returns {
		paths = append(paths, result.path)
	}
	l.require(path, disjunction(paths...), pos, "call must return on every reachable path")
	values := slices.Clone(returns[len(returns)-1].values)
	for i := len(returns) - 2; i >= 0; i-- {
		for j, value := range returns[i].values {
			values[j] = l.define(term{code: app("ite", returns[i].path, value.code, values[j].code), sort: value.sort})
		}
	}
	return values, nil
}

func (f frame) arguments(values []ssa.Value) ([]term, error) {
	args := make([]term, 0, len(values))
	for _, value := range values {
		item, err := f.value(value)
		if err != nil {
			return nil, err
		}
		args = append(args, item)
	}
	return args, nil
}

func (f frame) value(value ssa.Value) (term, error) {
	if known := f.values[value]; len(known) == 1 {
		return known[0], nil
	}
	if literal, ok := value.(*ssa.Const); ok {
		return ssaConstant(literal)
	}
	return term{}, fmt.Errorf("unsupported or undefined SSA operand %s (%T)", value.Name(), value)
}

func ssaConstant(value *ssa.Const) (term, error) {
	ty, _ := scalarType(value.Type())
	if value.IsNil() && ty == failure {
		return term{code: "false", sort: failure, nil: true}, nil
	}
	if value.Value != nil && ((ty == boolean && value.Value.Kind() == constant.Bool) || (ty == integer && value.Value.Kind() == constant.Int)) {
		return term{code: integerCode(value.Value.ExactString()), sort: ty}, nil
	}
	return term{}, fmt.Errorf("unsupported SSA constant %s", value)
}

func scalarType(ty types.Type) (sort, int) {
	if matches(ty, "error") {
		return failure, 0
	}
	if basic, ok := ty.Underlying().(*types.Basic); ok {
		switch basic.Kind() {
		case types.Bool, types.UntypedBool:
			return boolean, 0
		case types.Int32:
			return integer, 32
		case types.Int64, types.UntypedInt:
			return integer, 64
		}
	}
	return 0, 0
}

func (l *lowering) define(value term) term {
	name := "v" + strconv.Itoa(len(l.definitions))
	l.definitions = append(l.definitions, definition{name: name, term: value})
	value.code = name
	return value
}

func (l *lowering) require(path, test string, pos token.Pos, note string) {
	l.safety = append(l.safety, obligation{path: path, test: test, pos: pos, note: note})
}

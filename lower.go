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
	memory map[ssa.Value]term
	path   string
	values []term
}

type lowering struct {
	currentBudget int
	definitions   []definition
	external      []term
	environment   []string
	safety        []obligation
	entries       map[*ssa.Function]entry
	links         goLinks
	source        string
	stack         map[*ssa.Function]bool
	steps         int
	overflow      overflowMode
	panics        []modeledPanic
	smtAux        smtAux
}

type frame struct {
	entries map[*ssa.Function]entry
	memory  map[ssa.Value]term
	values  map[ssa.Value][]term
	visited map[*ssa.BasicBlock]bool
}

func (l *lowering) function(fn *ssa.Function, args []term, path string, memory map[ssa.Value]term) ([]returned, error) {
	if l.stack[fn] {
		return nil, fmt.Errorf("recursive call to %s is unsupported", fn)
	}
	if len(fn.Params) != len(args) || len(fn.Blocks) == 0 || len(fn.FreeVars) != 0 || fn.Signature.TypeParams().Len() > 0 {
		return nil, fmt.Errorf("cannot lower the signature of %s", fn)
	}
	source, budget := l.source, l.currentBudget
	if e, ok := l.entries[fn]; ok {
		l.source, l.currentBudget = e.spec, e.maxInstructions
	}
	defer func() { l.source, l.currentBudget = source, budget }()
	l.stack[fn] = true
	defer delete(l.stack, fn)
	f := frame{memory: memory, entries: l.entries, values: make(map[ssa.Value][]term), visited: make(map[*ssa.BasicBlock]bool)}
	for i, param := range fn.Params {
		expected, _ := scalarType(param.Type())
		if pointer, ok := param.Type().Underlying().(*types.Pointer); ok && recordForType(l.entries, pointer.Elem()) != nil {
			expected = localPointer
		}
		if expected != args[i].sort {
			return nil, fmt.Errorf("unsupported type for parameter %s in %s", param.Name(), fn)
		}
		f.values[param] = []term{args[i]}
	}
	returns, err := l.block(f, fn.Blocks[0], nil, path)
	if err != nil {
		return nil, err
	}
	if e, declared := l.entries[fn]; declared {
		l.checkEnumReturn(e, returns)
	}
	if err := l.checkRecordReturns(fn, returns); err != nil {
		return nil, err
	}
	if err := l.checkMutableRecords(fn, args, returns); err != nil {
		return nil, err
	}
	return returns, nil
}

func (l *lowering) block(f frame, block, previous *ssa.BasicBlock, path string) ([]returned, error) {
	if f.visited[block] {
		return nil, fmt.Errorf("loops are unsupported in %s", block.Parent())
	}
	f.visited[block] = true
	defer delete(f.visited, block)
	f.values = maps.Clone(f.values)
	f.memory = maps.Clone(f.memory)
	for _, inst := range block.Instrs {
		l.steps++
		if l.steps > 2048 {
			return nil, fmt.Errorf("symbolic execution budget exceeded in %s", block.Parent())
		}
		switch node := inst.(type) {
		case *ssa.Return:
			values, err := f.arguments(node.Results)
			return []returned{{path: path, values: values, memory: f.memory}}, err
		case *ssa.Jump:
			return l.block(f, block.Succs[0], block, path)
		case *ssa.If:
			return l.branch(f, node, block, path)
		case *ssa.Panic:
			if !isModeledPanic(node) {
				return nil, fmt.Errorf("unsupported panic payload in %s", block.Parent())
			}
			fault, isConst := panicLiteral(node)
			l.panics = append(l.panics, modeledPanic{path: path, fault: fault, isConst: isConst, pos: node.Pos()})
			return nil, nil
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
	if store, ok := inst.(*ssa.Store); ok {
		return f.store(store)
	}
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
		if err == nil && len(values) == 0 {
			return nil
		}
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
	host := goHostPrimitive(call)
	if host.kind == "async_wg_go" {
		return l.symbolicWaitGroupGo(f, node, path)
	}
	inputs := call.Args
	if call.IsInvoke() || isCancelFuncCall(call) {
		inputs = append([]ssa.Value{call.Value}, inputs...)
	}
	args, err := f.arguments(inputs)
	if err != nil {
		return nil, err
	}
	if primitive := goStringPrimitive(call); primitive != "" {
		value, err := stringPrimitive(primitive, args)
		if err != nil {
			return nil, err
		}
		return []term{l.define(value)}, nil
	}
	if host.kind != "" {
		return l.hostCall(f, node, host, args, path, node.Pos())
	}
	return l.staticCall(f, call, args, path, node.Pos())
}

func (l *lowering) staticCall(f frame, call *ssa.CallCommon, args []term, path string, pos token.Pos) ([]term, error) {
	callee := call.StaticCallee()
	if callee == nil {
		return nil, fmt.Errorf("cannot lower dynamic call")
	}
	values, err := dereferenceArguments(f, args)
	if err != nil {
		return nil, err
	}
	if wasmTarget, ok := l.links.resolveWasm(callee); ok {
		return l.contractCall(f, wasmTarget.entry, args, values, path, pos)
	}
	if linked, ok := l.links.resolve(l.source, callee); ok {
		return l.contractCall(f, linked, args, values, path, pos)
	}
	if err := l.callConditions(callee, values, path, pos); err != nil {
		return nil, err
	}
	returns, err := l.function(callee, args, path, f.memory)
	if err != nil {
		return nil, err
	}
	if len(returns) > 0 {
		l.mergeMemory(f.memory, returns)
	}
	return l.mergeReturns(returns, path, pos)
}

func (l *lowering) callConditions(callee *ssa.Function, values []term, path string, position token.Pos) error {
	if spec, ok := l.entries[callee]; ok {
		if err := l.specCallConditions(spec, values, path, position); err != nil {
			return err
		}
	}
	for _, arg := range values {
		conditions, err := recordConditions(arg)
		if err != nil {
			return err
		}
		for _, claim := range conditions {
			l.require(path, claim, position, "call must establish the argument invariant")
		}
	}
	return nil
}

func (l *lowering) specCallConditions(spec entry, values []term, path string, position token.Pos) error {
	if spec.overflow != l.overflow {
		return fmt.Errorf("call to %s crosses incompatible overflow modes (%s and %s)", spec.name, l.overflow, spec.overflow)
	}
	if spec.spec != l.source && !narrowerInstructions(spec.maxInstructions, l.currentBudget) {
		return fmt.Errorf("call to %s widens the caller's instruction budget", spec.name)
	}
	for i, parameter := range spec.params {
		if enum := spec.enums[parameter.goType]; enum != nil {
			l.require(path, enum.domain(values[i].code), position, "call must receive a declared member of "+enum.name)
		}
	}
	givens, err := preconditionsWithAux(spec, values, &l.smtAux)
	if err != nil {
		return err
	}
	for _, given := range givens {
		l.require(path, conjunction(given.safe, given.claim), position, "call must satisfy the preconditions of "+spec.name)
	}
	return nil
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
			values[j] = l.mergeValue(returns[i].path, value, values[j])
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
		if literal.Value == nil && !literal.IsNil() {
			if record := recordForType(f.entries, literal.Type()); record != nil {
				return zeroSymbolicRecord(record), nil
			}
			if implementsError(literal.Type()) {
				return term{code: "true", sort: errorValue}, nil
			}
		}
		return ssaConstant(literal)
	}
	return term{}, fmt.Errorf("unsupported or undefined SSA operand %s (%T)", value.Name(), value)
}

func ssaConstant(value *ssa.Const) (term, error) {
	ty, bits := scalarType(value.Type())
	if value.IsNil() {
		if result, ok := nilOperand(ty); ok {
			return result, nil
		}
		return term{}, fmt.Errorf("unsupported nil SSA constant %s", value)
	}
	return scalarOperand(value, ty, bits)
}

func nilOperand(ty sort) (term, bool) {
	if ty == bytesSort {
		return term{code: smtBytes(""), sort: bytesSort}, true
	}
	if isHostHandle(ty) || ty == failure || ty == errorPointer {
		return term{code: "false", sort: ty, nil: true}, true
	}
	return term{}, false
}

func scalarOperand(value *ssa.Const, ty sort, bits int) (term, error) {
	if ty == floating && value.Value != nil && (value.Value.Kind() == constant.Float || value.Value.Kind() == constant.Int) {
		number, _ := constant.Float64Val(value.Value)
		return term{code: fpCode(number), sort: floating}, nil
	}
	if ty == textSort && value.Value != nil && value.Value.Kind() == constant.String {
		return term{code: smtBytes(constant.StringVal(value.Value)), sort: textSort}, nil
	}
	if value.Value != nil && ((ty == boolean && value.Value.Kind() == constant.Bool) || (ty == integer && value.Value.Kind() == constant.Int)) {
		return term{code: integerCode(value.Value.ExactString()), sort: ty, bits: bits}, nil
	}
	return term{}, fmt.Errorf("unsupported SSA constant %s", value)
}

func scalarType(ty types.Type) (sort, int) {
	if kind := hostHandleSort(ty); kind != 0 {
		return kind, 0
	}
	if isByteSlice(ty) {
		return bytesSort, 0
	}
	if matches(ty, "error") {
		return failure, 0
	}
	if isPointerError(ty) {
		return errorPointer, 0
	}
	if named, ok := types.Unalias(ty).(*types.Named); ok {
		object := named.Obj()
		if object.Pkg() != nil && object.Pkg().Path() == "time" && object.Name() == "Time" {
			return clockInstant, 0
		}
	}
	if isZeroSizedStruct(ty) && implementsError(ty) {
		return errorValue, 0
	}
	if _, ok := ty.Underlying().(*types.Struct); ok {
		return recordSort, 0
	}
	return basicScalarType(ty.Underlying())
}

func basicScalarType(ty types.Type) (sort, int) {
	if basic, ok := ty.Underlying().(*types.Basic); ok {
		switch basic.Kind() {
		case types.Bool, types.UntypedBool:
			return boolean, 0
		case types.String, types.UntypedString:
			return textSort, 0
		case types.Uint8, types.Uint32, types.Int:
			return integer, 0
		case types.Float64, types.UntypedFloat:
			return floating, 0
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

func (l *lowering) checkEnumReturn(e entry, paths []returned) {
	if enum := e.enums[e.result]; enum != nil {
		for _, path := range paths {
			if len(path.values) != 0 {
				l.require(path.path, enum.domain(path.values[0].code), e.impl.Pos(), "result must be a declared member of "+enum.name)
			}
		}
	}
}

func (l *lowering) checkRecordReturns(fn *ssa.Function, returns []returned) error {
	for _, out := range returns {
		for _, value := range out.values {
			claims, err := recordConditions(value)
			if err != nil {
				return err
			}
			for _, claim := range claims {
				l.require(recordReturnPath(out), claim, fn.Pos(), "result must satisfy the structural invariant of "+value.record.name)
			}
		}
	}
	return nil
}

func recordReturnPath(out returned) string {
	if len(out.values) == 2 && out.values[1].sort == failure {
		return conjunction(out.path, app("not", out.values[1].code))
	}
	return out.path
}

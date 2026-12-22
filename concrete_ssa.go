package storeypole

import (
	"context"
	"errors"
	"fmt"
	"go/constant"
	"go/token"
	"math/big"

	"github.com/bradwestness/storeypole/internal/syntax"
	"golang.org/x/tools/go/ssa"
)

type concreteRun struct {
	entries     map[*ssa.Function]entry
	links       goLinks
	source      string
	ctx         context.Context
	steps       int
	active      map[*ssa.Function]bool
	calls       []invocation
	environment *virtualHost
	stubFn      *ssa.Function
	stubVal     *concreteValue
}

type concreteFrame struct {
	values  map[ssa.Value][]concreteValue
	entries map[*ssa.Function]entry
}

type invocation struct {
	target       string
	inputs       map[string]any
	output       []concreteValue
	stdout       string
	stderr       string
	httpCounts   map[httpKey]int
	fault        string
	faultSettled bool
}

func newConcreteRun(ctx context.Context, environment *virtualHost) *concreteRun {
	return &concreteRun{ctx: ctx, active: make(map[*ssa.Function]bool), environment: environment}
}

func (r *concreteRun) invoke(e entry, args []concreteValue) (invocation, error) {
	current := invocation{target: e.name, inputs: make(map[string]any, len(args))}
	if len(args) != len(e.params) {
		return current, fmt.Errorf("%s expects %d arguments, got %d", e.name, len(e.params), len(args))
	}
	for i, p := range e.params {
		value, err := concreteArgument(e, args[i], p.goType)
		if err != nil {
			return current, fmt.Errorf("argument %s of %s: %w", p.name, e.name, err)
		}
		current.inputs[p.name], args[i] = value.report(), value
	}
	start := r.environment.stdout.Len()
	stderrStart := r.environment.stderr.Len()
	beforeHTTP := r.environment.httpCounts()
	values, err := r.function(e.impl, args, e.overflow)
	if len(values) != 0 {
		values[0].enum = e.enums[e.result]
	}
	current.output = values
	current.stdout = r.environment.stdout.String()[start:]
	current.stderr = r.environment.stderr.String()[stderrStart:]
	current.httpCounts = r.environment.httpDelta(beforeHTTP)
	var faultErr modeledFaultError
	if errors.As(err, &faultErr) {
		current.fault = faultErr.fault
	}
	r.calls = append(r.calls, current)
	return current, err
}

func (r *concreteRun) function(fn *ssa.Function, args []concreteValue, overflow overflowMode) ([]concreteValue, error) {
	if r.stubFn != nil && fn == r.stubFn {
		return []concreteValue{*r.stubVal}, nil
	}
	if r.active[fn] {
		return nil, fmt.Errorf("recursive execution of %s", fn)
	}
	if len(fn.Params) != len(args) || len(fn.Blocks) == 0 || len(fn.FreeVars) != 0 {
		return nil, fmt.Errorf("unsupported execution signature for %s", fn)
	}
	source := r.source
	if e, ok := r.entries[fn]; ok {
		r.source = e.spec
	}
	defer func() { r.source = source }()
	r.active[fn] = true
	defer delete(r.active, fn)

	frame := concreteFrame{values: make(map[ssa.Value][]concreteValue, len(args)), entries: r.entries}
	for i, param := range fn.Params {
		frame.values[param] = []concreteValue{args[i]}
	}
	current := fn.Blocks[0]
	var previous *ssa.BasicBlock
	for {
		next, result, err := r.block(frame, current, previous, overflow)
		if next == nil || err != nil {
			if err != nil {
				return result, err
			}
			return result, checkConcreteInvariants(args, result)
		}
		previous, current = current, next
	}
}

func (r *concreteRun) block(frame concreteFrame, block, previous *ssa.BasicBlock, overflow overflowMode) (*ssa.BasicBlock, []concreteValue, error) {
	start, err := frame.phis(block, previous)
	if err != nil {
		return nil, nil, err
	}
	for _, inst := range block.Instrs[start:] {
		r.steps++
		if r.steps > 100000 {
			return nil, nil, fmt.Errorf("concrete instruction budget exceeded in %s", block.Parent())
		}
		if err := r.ctx.Err(); err != nil {
			return nil, nil, err
		}
		switch node := inst.(type) {
		case *ssa.Return:
			values, err := frame.arguments(node.Results)
			return nil, values, err
		case *ssa.Jump:
			return block.Succs[0], nil, nil
		case *ssa.If:
			value, err := frame.boolean(node.Cond)
			if err != nil {
				return nil, nil, err
			}
			if value {
				return block.Succs[0], nil, nil
			}
			return block.Succs[1], nil, nil
		case *ssa.Panic:
			return nil, nil, concretePanic(frame, block.Parent(), node)
		default:
			if err := r.assign(frame, inst, overflow); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", block.Parent(), err)
			}
		}
	}
	return nil, nil, fmt.Errorf("no supported terminator in %s", block.Parent())
}

func (f concreteFrame) phis(block, previous *ssa.BasicBlock) (int, error) {
	values := make(map[ssa.Value][]concreteValue)
	for i, inst := range block.Instrs {
		phi, ok := inst.(*ssa.Phi)
		if !ok {
			for node, value := range values {
				f.values[node] = value
			}
			return i, nil
		}
		for j, predecessor := range block.Preds {
			if previous == predecessor {
				value, err := f.value(phi.Edges[j])
				if err != nil {
					return 0, err
				}
				values[phi] = []concreteValue{value}
				break
			}
		}
	}
	return len(block.Instrs), nil
}

func (r *concreteRun) assign(frame concreteFrame, inst ssa.Instruction, overflow overflowMode) error {
	if store, ok := inst.(*ssa.Store); ok {
		return frame.storeRecord(store)
	}
	if alloc, ok := inst.(*ssa.Alloc); ok {
		value, err := r.allocRecord(alloc)
		frame.values[alloc] = []concreteValue{value}
		return err
	}
	value, ok := inst.(ssa.Value)
	if !ok {
		return fmt.Errorf("unsupported SSA instruction %T", inst)
	}
	if call, ok := inst.(*ssa.Call); ok {
		values, err := r.call(frame, call.Common(), overflow)
		frame.values[value] = values
		return err
	}
	result, err := frame.scalar(inst, overflow == checkedOverflow)
	if err == nil {
		frame.values[value] = []concreteValue{result}
	}
	return err
}

func (f concreteFrame) scalar(inst ssa.Instruction, checked bool) (concreteValue, error) {
	switch node := inst.(type) {
	case *ssa.Field:
		return f.recordField(node.X, node.Field, false)
	case *ssa.FieldAddr:
		return f.recordField(node.X, node.Field, true)
	case *ssa.BinOp:
		args, err := f.arguments([]ssa.Value{node.X, node.Y})
		if err != nil {
			return concreteValue{}, err
		}
		_, bits := scalarType(node.Type())
		return concreteBinary(node.Op.String(), args[0], args[1], bits, checked)
	case *ssa.Index:
		return f.byteIndex(node.X, node.Index, false)
	case *ssa.IndexAddr:
		return f.byteIndex(node.X, node.Index, true)
	case *ssa.UnOp:
		return f.unarySSA(node, checked)
	case *ssa.Convert:
		return f.convertSSA(node, checked)
	case *ssa.MakeInterface:
		return f.boxInterface(node)
	case *ssa.ChangeInterface:
		return f.value(node.X)
	case *ssa.ChangeType:
		return f.value(node.X)
	case *ssa.Extract:
		if tuple := f.values[node.Tuple]; node.Index < len(tuple) {
			return tuple[node.Index], nil
		}
	}
	return concreteValue{}, fmt.Errorf("unsupported SSA operation %T", inst)
}

func (f concreteFrame) boxInterface(node *ssa.MakeInterface) (concreteValue, error) {
	if boxesError(node) {
		if _, err := f.value(node.X); err != nil {
			return concreteValue{}, err
		}
		return concreteValue{data: concreteError("")}, nil
	}
	return f.value(node.X)
}

func (f concreteFrame) unarySSA(node *ssa.UnOp, checked bool) (concreteValue, error) {
	if node.Op == token.MUL && isStdout(node.X) {
		return concreteValue{data: concreteStdout{}}, nil
	}
	value, err := f.value(node.X)
	if err != nil {
		return concreteValue{}, err
	}
	if pointer, ok := value.data.(concreteRecordAddress); ok && node.Op == token.MUL {
		return pointer.read()
	}
	if pointer, ok := value.data.(concreteBytePointer); ok && node.Op == token.MUL {
		return pointer.value, nil
	}
	if _, ok := value.data.(concreteErrorValue); ok && node.Op == token.MUL {
		return value, nil
	}
	_, bits := scalarType(node.Type())
	return concreteUnary(node.Op.String(), value, bits, checked)
}

func (f concreteFrame) convertSSA(node *ssa.Convert, checked bool) (concreteValue, error) {
	value, err := f.value(node.X)
	if err != nil {
		return concreteValue{}, err
	}
	target, bits := scalarType(node.Type())
	if target == floating {
		number, ok := concreteFloat(value)
		if ok {
			return concreteValue{data: number}, nil
		}
	}
	if target == textSort {
		if data, ok := value.data.([]byte); ok {
			return concreteValue{data: string(data)}, nil
		}
	}
	if target == bytesSort {
		if data, ok := value.data.(string); ok {
			return concreteValue{data: []byte(data)}, nil
		}
	}
	return concreteInteger(value, bits, checked)
}

func concreteUnary(op string, value concreteValue, bits int, checked bool) (concreteValue, error) {
	switch op {
	case "not", token.NOT.String():
		if b, ok := value.data.(bool); ok {
			return concreteBool(!b), nil
		}
	case "-", "^":
		if n, ok := value.data.(float64); ok && op == "-" {
			return concreteValue{data: -n}, nil
		}
		if n, ok := value.data.(*big.Int); ok {
			result := new(big.Int)
			if op == "-" {
				result.Neg(n)
			} else {
				result.Not(n)
			}
			return concreteInteger(concreteValue{data: result}, bits, checked)
		}
	}
	return concreteValue{}, fmt.Errorf("invalid operand for %s", op)
}

func (r *concreteRun) call(frame concreteFrame, call *ssa.CallCommon, overflow overflowMode) ([]concreteValue, error) {
	host := goHostPrimitive(call)
	if host.kind == "async_wg_go" {
		return r.concreteWaitGroupGo(frame, call, overflow)
	}
	inputs := call.Args
	if call.IsInvoke() || isCancelFuncCall(call) {
		inputs = append([]ssa.Value{call.Value}, inputs...)
	}
	args, err := frame.arguments(inputs)
	if err != nil {
		return nil, err
	}
	if isErrorNew(call) {
		text, _ := args[0].data.(string)
		return []concreteValue{{data: concreteError(text)}}, nil
	}
	if primitive := goStringPrimitive(call); primitive != "" {
		value, err := concretePrimitive(primitive, args)
		return []concreteValue{value}, err
	}
	if host.kind != "" {
		return r.environment.call(host, args)
	}
	target := call.StaticCallee()
	if target == nil {
		return nil, fmt.Errorf("unsupported dynamic Go call")
	}
	if wasmTarget, ok := r.links.resolveWasm(target); ok {
		if err := r.requirePreconditions(wasmTarget.entry, args); err != nil {
			return nil, err
		}
		return callWasmConcrete(wasmTarget, args)
	}
	if linked, ok := r.links.resolve(r.source, target); ok {
		target = linked.impl
		if err := derefLinkedReceiver(linked, args); err != nil {
			return nil, err
		}
	}
	if e, specified := r.entries[target]; specified {
		if err := r.requirePreconditions(e, args); err != nil {
			return nil, err
		}
	}
	return r.function(target, args, overflow)
}

func derefLinkedReceiver(linked entry, args []concreteValue) error {
	if linked.receiver == "" || len(args) == 0 || linked.params[0].mut {
		return nil
	}
	if addr, ok := args[0].data.(concreteRecordAddress); ok {
		value, err := addr.read()
		if err != nil {
			return err
		}
		args[0] = value
	}
	return nil
}

func (f concreteFrame) arguments(values []ssa.Value) ([]concreteValue, error) {
	result := make([]concreteValue, 0, len(values))
	for _, item := range values {
		value, err := f.value(item)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, nil
}

func (f concreteFrame) boolean(key ssa.Value) (bool, error) {
	value, err := f.value(key)
	if err != nil {
		return false, err
	}
	result, ok := value.data.(bool)
	if !ok {
		return false, fmt.Errorf("expected a Boolean branch condition")
	}
	return result, nil
}

func (f concreteFrame) value(key ssa.Value) (concreteValue, error) {
	if value, found := f.values[key]; found && len(value) == 1 {
		return value[0], nil
	}
	if c, ok := key.(*ssa.Const); ok {
		if c.Value == nil && !c.IsNil() {
			if record := recordForType(f.entries, c.Type()); record != nil {
				return concreteValue{data: initialRecord(record)}, nil
			}
			if implementsError(c.Type()) {
				return concreteValue{data: concreteErrorValue{}}, nil
			}
		}
		return concreteConstant(c)
	}
	return concreteValue{}, fmt.Errorf("unsupported or undefined SSA operand %s (%T)", key.Name(), key)
}

func concreteConstant(c *ssa.Const) (concreteValue, error) {
	if c.IsNil() {
		if isByteSlice(c.Type()) {
			return concreteValue{data: []byte(nil)}, nil
		}
		if isPointerError(c.Type()) {
			return concreteValue{data: concreteErrorPointer{}}, nil
		}
		return concreteValue{}, nil
	}
	switch c.Value.Kind() {
	case constant.Bool:
		return concreteBool(constant.BoolVal(c.Value)), nil
	case constant.String:
		return concreteValue{data: constant.StringVal(c.Value)}, nil
	case constant.Float:
		number, _ := constant.Float64Val(c.Value)
		return concreteValue{data: number}, nil
	case constant.Int:
		n, ok := syntax.ParseInteger(c.Value.ExactString())
		if ok {
			_, bits := scalarType(c.Type())
			return concreteValue{data: n, bits: bits}, nil
		}
	}
	return concreteValue{}, fmt.Errorf("unsupported SSA constant %s", c)
}

func (f concreteFrame) byteIndex(sequence, index ssa.Value, address bool) (concreteValue, error) {
	args, err := f.arguments([]ssa.Value{sequence, index})
	if err != nil {
		return concreteValue{}, err
	}
	value, err := concreteByteIndex(args[0], args[1])
	if err != nil || !address {
		return value, err
	}
	return concreteValue{data: concreteBytePointer{value: value}}, nil
}

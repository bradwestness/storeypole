package wasmexec

import "fmt"

const (
	// DefaultMaxSteps bounds instruction execution per Call when maxSteps <= 0.
	DefaultMaxSteps = 100000
	maxCallDepth    = 64
)

// Value represents a typed WebAssembly scalar operand or return value.
type Value struct {
	Type ValType
	I32  int32
	I64  int64
}

// I32 constructs an i32 WebAssembly value.
func I32(v int32) Value { return Value{Type: ValI32, I32: v} }

// I64 constructs an i64 WebAssembly value.
func I64(v int64) Value { return Value{Type: ValI64, I64: v} }

type label struct {
	isLoop    bool
	arity     int
	stackBase int
	startPC   int
	endPC     int
}

type vm struct {
	mod      *Module
	steps    int
	maxSteps int
	depth    int
}

// Call invokes an exported function with bounded step and recursion limits.
func (m *Module) Call(name string, args []Value, maxSteps int) ([]Value, error) {
	if m == nil {
		return nil, fmt.Errorf("nil wasm module")
	}
	idx, ok := m.exports[name]
	if !ok {
		return nil, fmt.Errorf("wasm export %q not found", name)
	}
	if maxSteps <= 0 {
		maxSteps = DefaultMaxSteps
	}
	machine := &vm{mod: m, maxSteps: maxSteps}
	return machine.execFunc(idx, args)
}

func (v *vm) execFunc(funcIdx uint32, args []Value) ([]Value, error) {
	if v.depth >= maxCallDepth {
		return nil, fmt.Errorf("wasm call depth exceeded")
	}
	if int(funcIdx) >= len(v.mod.funcs) {
		return nil, fmt.Errorf("invalid wasm function index %d", funcIdx)
	}
	fn := v.mod.funcs[funcIdx]
	sig := v.mod.types[fn.typeIdx]
	if len(args) != len(sig.Params) {
		return nil, fmt.Errorf("wasm function expects %d arguments, got %d", len(sig.Params), len(args))
	}
	locals := make([]Value, len(sig.Params)+len(fn.locals))
	for i, pt := range sig.Params {
		if args[i].Type != pt {
			return nil, fmt.Errorf("wasm argument %d type mismatch", i)
		}
		locals[i] = args[i]
	}
	for i, lt := range fn.locals {
		locals[len(sig.Params)+i] = Value{Type: lt}
	}

	v.depth++
	defer func() { v.depth-- }()

	st := &frameState{
		vm:     v,
		fn:     fn,
		sig:    sig,
		locals: locals,
		labels: []label{{arity: len(sig.Results), stackBase: 0, startPC: 0, endPC: len(fn.code) - 1}},
	}
	return st.run()
}

type frameState struct {
	vm     *vm
	fn     funcBody
	sig    FuncType
	locals []Value
	stack  []Value
	labels []label
	pc     int
}

func (s *frameState) run() ([]Value, error) {
	for s.pc < len(s.fn.code) {
		s.vm.steps++
		if s.vm.steps > s.vm.maxSteps {
			return nil, fmt.Errorf("wasm execution step budget exceeded")
		}
		ins := s.fn.code[s.pc]
		s.pc++
		done, err := s.step(ins)
		if err != nil {
			return nil, err
		}
		if done {
			return s.finish()
		}
	}
	return s.finish()
}

func (s *frameState) finish() ([]Value, error) {
	want := len(s.sig.Results)
	if len(s.stack) < want {
		return nil, fmt.Errorf("wasm stack underflow on return")
	}
	results := append([]Value(nil), s.stack[len(s.stack)-want:]...)
	for i, rt := range s.sig.Results {
		if results[i].Type != rt {
			return nil, fmt.Errorf("wasm return value %d type mismatch", i)
		}
	}
	return results, nil
}

func (s *frameState) step(ins instr) (bool, error) {
	if handled, done, err := s.stepControl(ins); handled {
		return done, err
	}
	if handled, err := s.stepData(ins); handled {
		return false, err
	}
	return false, s.stepNumeric(ins.op)
}

func (s *frameState) stepControl(ins instr) (bool, bool, error) {
	switch ins.op {
	case opUnreachable:
		return true, false, fmt.Errorf("wasm unreachable trap")
	case opNop:
		return true, false, nil
	case opBlock, opLoop:
		s.pushLabel(ins.op == opLoop, ins.blockType, s.pc, ins.endIdx)
		return true, false, nil
	case opIf:
		return true, false, s.execIf(ins)
	case opElse:
		s.pc = ins.endIdx
		return true, false, nil
	case opEnd:
		if len(s.labels) <= 1 {
			return true, true, nil
		}
		s.labels = s.labels[:len(s.labels)-1]
		return true, false, nil
	case opBr, opBrIf, opBrTable:
		return s.execBranch(ins)
	case opReturn:
		return true, true, nil
	case opCall:
		return true, false, s.execCall(uint32(ins.imm))
	default:
		return false, false, nil
	}
}

func (s *frameState) execBranch(ins instr) (bool, bool, error) {
	switch ins.op {
	case opBr:
		err := s.branch(uint32(ins.imm))
		return true, err == nil && len(s.labels) == 0, err
	case opBrIf:
		cond, err := s.popI32()
		if err != nil || cond == 0 {
			return true, false, err
		}
		err = s.branch(uint32(ins.imm))
		return true, err == nil && len(s.labels) == 0, err
	default:
		return s.execBrTable(ins)
	}
}

func (s *frameState) execIf(ins instr) error {
	cond, err := s.popI32()
	if err != nil {
		return err
	}
	if cond != 0 {
		s.pushLabel(false, ins.blockType, s.pc, ins.endIdx)
		return nil
	}
	if ins.elseIdx >= 0 {
		s.pushLabel(false, ins.blockType, ins.elseIdx+1, ins.endIdx)
		s.pc = ins.elseIdx + 1
		return nil
	}
	s.pc = ins.endIdx + 1
	return nil
}

func (s *frameState) execBrTable(ins instr) (bool, bool, error) {
	idx, err := s.popI32()
	if err != nil {
		return true, false, err
	}
	target := ins.defaultTarget
	if uint32(idx) < uint32(len(ins.targets)) {
		target = ins.targets[idx]
	}
	if err := s.branch(target); err != nil {
		return true, false, err
	}
	return true, len(s.labels) == 0, nil
}

func (s *frameState) execCall(funcIdx uint32) error {
	if int(funcIdx) >= len(s.vm.mod.funcs) {
		return fmt.Errorf("invalid wasm callee %d", funcIdx)
	}
	sig := s.vm.mod.types[s.vm.mod.funcs[funcIdx].typeIdx]
	n := len(sig.Params)
	if len(s.stack) < n {
		return fmt.Errorf("wasm stack underflow on call")
	}
	args := append([]Value(nil), s.stack[len(s.stack)-n:]...)
	s.stack = s.stack[:len(s.stack)-n]
	results, err := s.vm.execFunc(funcIdx, args)
	if err != nil {
		return err
	}
	s.stack = append(s.stack, results...)
	return nil
}

func (s *frameState) pushLabel(isLoop bool, blockType byte, startPC, endPC int) {
	arity := 0
	if !isLoop && blockType != 0x40 {
		arity = 1
	}
	s.labels = append(s.labels, label{
		isLoop:    isLoop,
		arity:     arity,
		stackBase: len(s.stack),
		startPC:   startPC,
		endPC:     endPC,
	})
}

func (s *frameState) branch(depth uint32) error {
	if int(depth) >= len(s.labels) {
		return fmt.Errorf("wasm branch depth %d out of range", depth)
	}
	targetIdx := len(s.labels) - 1 - int(depth)
	target := s.labels[targetIdx]
	if len(s.stack) < target.stackBase+target.arity {
		return fmt.Errorf("wasm stack underflow on branch")
	}
	vals := append([]Value(nil), s.stack[len(s.stack)-target.arity:]...)
	s.stack = append(s.stack[:target.stackBase], vals...)
	if target.isLoop {
		s.labels = s.labels[:targetIdx+1]
		s.pc = target.startPC
		return nil
	}
	s.labels = s.labels[:targetIdx]
	s.pc = target.endPC + 1
	return nil
}

func (s *frameState) stepData(ins instr) (bool, error) {
	switch ins.op {
	case opDrop:
		_, err := s.pop()
		return true, err
	case opSelect:
		return true, s.execSelect()
	case opLocalGet, opLocalSet, opLocalTee:
		return true, s.execLocal(ins)
	case opI32Const:
		s.stack = append(s.stack, I32(int32(ins.imm)))
		return true, nil
	case opI64Const:
		s.stack = append(s.stack, I64(ins.imm))
		return true, nil
	default:
		return false, nil
	}
}

func (s *frameState) execSelect() error {
	cond, err := s.popI32()
	if err != nil {
		return err
	}
	v2, err := s.pop()
	if err != nil {
		return err
	}
	v1, err := s.pop()
	if err != nil {
		return err
	}
	if cond != 0 {
		s.stack = append(s.stack, v1)
	} else {
		s.stack = append(s.stack, v2)
	}
	return nil
}

func (s *frameState) execLocal(ins instr) error {
	idx := int(ins.imm)
	if idx >= len(s.locals) {
		return fmt.Errorf("wasm local index out of range")
	}
	switch ins.op {
	case opLocalGet:
		s.stack = append(s.stack, s.locals[idx])
		return nil
	case opLocalSet:
		v, err := s.pop()
		if err != nil {
			return err
		}
		if s.locals[idx].Type != v.Type {
			return fmt.Errorf("wasm local.set type mismatch")
		}
		s.locals[idx] = v
		return nil
	default:
		if len(s.stack) == 0 {
			return fmt.Errorf("wasm local.tee stack underflow")
		}
		v := s.stack[len(s.stack)-1]
		if s.locals[idx].Type != v.Type {
			return fmt.Errorf("wasm local.tee type mismatch")
		}
		s.locals[idx] = v
		return nil
	}
}

func (s *frameState) pop() (Value, error) {
	if len(s.stack) == 0 {
		return Value{}, fmt.Errorf("wasm stack underflow")
	}
	v := s.stack[len(s.stack)-1]
	s.stack = s.stack[:len(s.stack)-1]
	return v, nil
}

func (s *frameState) popI32() (int32, error) {
	v, err := s.pop()
	if err != nil {
		return 0, err
	}
	if v.Type != ValI32 {
		return 0, fmt.Errorf("expected i32 on wasm stack")
	}
	return v.I32, nil
}

func (s *frameState) popI64() (int64, error) {
	v, err := s.pop()
	if err != nil {
		return 0, err
	}
	if v.Type != ValI64 {
		return 0, fmt.Errorf("expected i64 on wasm stack")
	}
	return v.I64, nil
}

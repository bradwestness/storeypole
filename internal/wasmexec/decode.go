// Package wasmexec decodes and executes import-free WebAssembly 1.0 scalar modules.
package wasmexec

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"unicode/utf8"
)

// ValType identifies a WebAssembly scalar value type supported at the VerifiedMark ABI.
type ValType byte

const (
	ValI32 ValType = 0x7f
	ValI64 ValType = 0x7e
)

// FuncType describes a WebAssembly function's parameter and result value types.
type FuncType struct {
	Params  []ValType
	Results []ValType
}

// Module is a decoded, import-free WebAssembly 1.0 module ready for bounded execution.
type Module struct {
	types   []FuncType
	funcs   []funcBody
	exports map[string]uint32
}

type funcBody struct {
	typeIdx uint32
	locals  []ValType
	code    []instr
}

type instr struct {
	op            byte
	imm           int64
	blockType     byte
	elseIdx       int
	endIdx        int
	targets       []uint32
	defaultTarget uint32
}

// Export returns the function signature exported under name, if present.
func (m *Module) Export(name string) (FuncType, bool) {
	if m == nil {
		return FuncType{}, false
	}
	idx, ok := m.exports[name]
	if !ok || int(idx) >= len(m.funcs) {
		return FuncType{}, false
	}
	return m.types[m.funcs[idx].typeIdx], true
}

// Decode parses a WebAssembly 1.0 binary module without imports.
func Decode(data []byte) (*Module, error) {
	if len(data) < 8 || !bytes.Equal(data[:4], []byte{0x00, 'a', 's', 'm'}) {
		return nil, fmt.Errorf("invalid wasm binary header")
	}
	if binary.LittleEndian.Uint32(data[4:8]) != 1 {
		return nil, fmt.Errorf("unsupported wasm binary version")
	}
	r := &reader{buf: data[8:]}
	mod := &Module{exports: make(map[string]uint32)}
	var funcTypeIdxs []uint32
	for r.pos < len(r.buf) {
		secID, err := r.readByte()
		if err != nil {
			return nil, err
		}
		secLen, err := r.readU32()
		if err != nil {
			return nil, err
		}
		payload, err := r.readBytes(int(secLen))
		if err != nil {
			return nil, fmt.Errorf("truncated wasm section %d: %w", secID, err)
		}
		if err := mod.decodeSection(secID, payload, &funcTypeIdxs); err != nil {
			return nil, err
		}
	}
	if len(mod.funcs) != len(funcTypeIdxs) {
		return nil, fmt.Errorf("wasm function and code section counts disagree")
	}
	for name, idx := range mod.exports {
		if int(idx) >= len(mod.funcs) {
			return nil, fmt.Errorf("wasm export %q references invalid function %d", name, idx)
		}
	}
	return mod, nil
}

func (m *Module) decodeSection(secID byte, payload []byte, funcTypeIdxs *[]uint32) error {
	sr := &reader{buf: payload}
	switch secID {
	case 0, 5, 11, 12:
		return nil
	case 1:
		return m.decodeTypeSection(sr)
	case 2:
		count, err := sr.readU32()
		if err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("wasm module imports are unsupported")
		}
		return nil
	case 3:
		return m.decodeFuncSection(sr, funcTypeIdxs)
	case 7:
		return m.decodeExportSection(sr)
	case 10:
		return m.decodeCodeSection(sr, *funcTypeIdxs)
	default:
		return fmt.Errorf("unsupported wasm section %d", secID)
	}
}

func (m *Module) decodeTypeSection(r *reader) error {
	count, err := r.readU32()
	if err != nil {
		return err
	}
	for range count {
		tag, err := r.readByte()
		if err != nil || tag != 0x60 {
			return fmt.Errorf("invalid wasm function type")
		}
		params, err := r.readValTypes()
		if err != nil {
			return err
		}
		results, err := r.readValTypes()
		if err != nil {
			return err
		}
		m.types = append(m.types, FuncType{Params: params, Results: results})
	}
	return r.expectEOF()
}

func (m *Module) decodeFuncSection(r *reader, idxs *[]uint32) error {
	count, err := r.readU32()
	if err != nil {
		return err
	}
	for range count {
		idx, err := r.readU32()
		if err != nil {
			return err
		}
		if int(idx) >= len(m.types) {
			return fmt.Errorf("wasm function references invalid type %d", idx)
		}
		*idxs = append(*idxs, idx)
	}
	return r.expectEOF()
}

func (m *Module) decodeExportSection(r *reader) error {
	count, err := r.readU32()
	if err != nil {
		return err
	}
	for range count {
		name, err := r.readName()
		if err != nil {
			return err
		}
		kind, err := r.readByte()
		if err != nil {
			return err
		}
		idx, err := r.readU32()
		if err != nil {
			return err
		}
		if kind == 0x00 {
			if _, exists := m.exports[name]; exists {
				return fmt.Errorf("duplicate wasm export %q", name)
			}
			m.exports[name] = idx
		}
	}
	return r.expectEOF()
}

func (m *Module) decodeCodeSection(r *reader, funcTypeIdxs []uint32) error {
	count, err := r.readU32()
	if err != nil {
		return err
	}
	if int(count) != len(funcTypeIdxs) {
		return fmt.Errorf("wasm code count %d does not match function count %d", count, len(funcTypeIdxs))
	}
	for i := range count {
		bodyLen, err := r.readU32()
		if err != nil {
			return err
		}
		raw, err := r.readBytes(int(bodyLen))
		if err != nil {
			return err
		}
		body, err := decodeFuncBody(funcTypeIdxs[i], raw)
		if err != nil {
			return fmt.Errorf("wasm function %d: %w", i, err)
		}
		m.funcs = append(m.funcs, body)
	}
	return r.expectEOF()
}

func decodeFuncBody(typeIdx uint32, raw []byte) (funcBody, error) {
	r := &reader{buf: raw}
	groupCount, err := r.readU32()
	if err != nil {
		return funcBody{}, err
	}
	var locals []ValType
	for range groupCount {
		n, err := r.readU32()
		if err != nil {
			return funcBody{}, err
		}
		vt, err := r.readValType()
		if err != nil {
			return funcBody{}, err
		}
		if len(locals)+int(n) > 4096 {
			return funcBody{}, fmt.Errorf("wasm local count limit exceeded")
		}
		for range n {
			locals = append(locals, vt)
		}
	}
	code, err := decodeInstructions(r)
	if err != nil {
		return funcBody{}, err
	}
	return funcBody{typeIdx: typeIdx, locals: locals, code: code}, nil
}

func decodeInstructions(r *reader) ([]instr, error) {
	var code []instr
	var blocks []int
	for r.pos < len(r.buf) {
		op, err := r.readByte()
		if err != nil {
			return nil, err
		}
		ins, err := decodeInstruction(r, op)
		if err != nil {
			return nil, err
		}
		idx := len(code)
		code = append(code, ins)
		if err := linkControl(code, &blocks, op, idx); err != nil {
			return nil, err
		}
	}
	if len(blocks) != 0 || len(code) == 0 || code[len(code)-1].op != opEnd {
		return nil, fmt.Errorf("unterminated wasm function body")
	}
	return code, nil
}

func linkControl(code []instr, blocks *[]int, op byte, idx int) error {
	switch op {
	case opBlock, opLoop, opIf:
		*blocks = append(*blocks, idx)
	case opElse:
		if len(*blocks) == 0 {
			return fmt.Errorf("unexpected else opcode")
		}
		top := (*blocks)[len(*blocks)-1]
		if code[top].op != opIf || code[top].elseIdx >= 0 {
			return fmt.Errorf("misplaced else opcode")
		}
		code[top].elseIdx = idx
	case opEnd:
		if len(*blocks) > 0 {
			top := (*blocks)[len(*blocks)-1]
			*blocks = (*blocks)[:len(*blocks)-1]
			code[top].endIdx = idx
			if code[top].elseIdx >= 0 {
				code[code[top].elseIdx].endIdx = idx
			}
		}
	}
	return nil
}

func decodeInstruction(r *reader, op byte) (instr, error) {
	ins := instr{op: op, elseIdx: -1, endIdx: -1}
	switch op {
	case opBlock, opLoop, opIf:
		bt, err := r.readByte()
		if err != nil || (bt != 0x40 && bt != byte(ValI32) && bt != byte(ValI64)) {
			return ins, fmt.Errorf("unsupported wasm block type 0x%02x", bt)
		}
		ins.blockType = bt
		return ins, nil
	case opBr, opBrIf, opCall, opLocalGet, opLocalSet, opLocalTee:
		u, err := r.readU32()
		ins.imm = int64(u)
		return ins, err
	case opBrTable:
		n, err := r.readU32()
		if err != nil {
			return ins, err
		}
		ins.targets = make([]uint32, n)
		for i := range n {
			t, err := r.readU32()
			if err != nil {
				return ins, err
			}
			ins.targets[i] = t
		}
		def, err := r.readU32()
		ins.defaultTarget = def
		return ins, err
	case opI32Const:
		v, err := r.readI32()
		ins.imm = int64(v)
		return ins, err
	case opI64Const:
		v, err := r.readI64()
		ins.imm = v
		return ins, err
	default:
		if !isSupportedSimpleOp(op) {
			return ins, fmt.Errorf("unsupported wasm opcode 0x%02x", op)
		}
		return ins, nil
	}
}

type reader struct {
	buf []byte
	pos int
}

func (r *reader) expectEOF() error {
	if r.pos != len(r.buf) {
		return fmt.Errorf("trailing bytes in wasm section")
	}
	return nil
}

func (r *reader) readByte() (byte, error) {
	if r.pos >= len(r.buf) {
		return 0, fmt.Errorf("unexpected EOF in wasm binary")
	}
	b := r.buf[r.pos]
	r.pos++
	return b, nil
}

func (r *reader) readBytes(n int) ([]byte, error) {
	if n < 0 || r.pos+n > len(r.buf) {
		return nil, fmt.Errorf("unexpected EOF in wasm binary")
	}
	out := r.buf[r.pos : r.pos+n]
	r.pos += n
	return out, nil
}

func (r *reader) readValType() (ValType, error) {
	b, err := r.readByte()
	if err != nil {
		return 0, err
	}
	vt := ValType(b)
	if vt != ValI32 && vt != ValI64 {
		return 0, fmt.Errorf("unsupported wasm value type 0x%02x", b)
	}
	return vt, nil
}

func (r *reader) readValTypes() ([]ValType, error) {
	n, err := r.readU32()
	if err != nil {
		return nil, err
	}
	types := make([]ValType, n)
	for i := range n {
		vt, err := r.readValType()
		if err != nil {
			return nil, err
		}
		types[i] = vt
	}
	return types, nil
}

func (r *reader) readName() (string, error) {
	n, err := r.readU32()
	if err != nil {
		return "", err
	}
	raw, err := r.readBytes(int(n))
	if err != nil {
		return "", err
	}
	if !utf8.Valid(raw) {
		return "", fmt.Errorf("invalid UTF-8 wasm name")
	}
	return string(raw), nil
}

func (r *reader) readU32() (uint32, error) {
	var result uint32
	for shift := uint(0); shift < 35; shift += 7 {
		b, err := r.readByte()
		if err != nil {
			return 0, err
		}
		result |= uint32(b&0x7f) << shift
		if b&0x80 == 0 {
			if shift == 28 && b > 0x0f {
				return 0, fmt.Errorf("wasm u32 LEB128 overflow")
			}
			return result, nil
		}
	}
	return 0, fmt.Errorf("wasm u32 LEB128 too long")
}

func (r *reader) readI32() (int32, error) {
	v, err := r.readSignedLEB(32)
	if err != nil {
		return 0, err
	}
	if v < math.MinInt32 || v > math.MaxInt32 {
		return 0, fmt.Errorf("wasm i32 LEB128 overflow")
	}
	return int32(v), nil
}

func (r *reader) readI64() (int64, error) {
	return r.readSignedLEB(64)
}

func (r *reader) readSignedLEB(bits uint) (int64, error) {
	var result uint64
	var shift uint
	for {
		b, err := r.readByte()
		if err != nil {
			return 0, err
		}
		result |= uint64(b&0x7f) << shift
		shift += 7
		if b&0x80 == 0 {
			if shift < 64 && b&0x40 != 0 {
				result |= ^uint64(0) << shift
			}
			return int64(result), nil
		}
		if shift >= bits+7 {
			return 0, fmt.Errorf("wasm signed LEB128 too long")
		}
	}
}

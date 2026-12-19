package wasmexec

import (
	"strings"
	"testing"
)

func wasmSection(id byte, payload []byte) []byte {
	out := []byte{id}
	out = append(out, uleb(uint32(len(payload)))...)
	return append(out, payload...)
}

func uleb(v uint32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			return out
		}
	}
}

func buildSingleFuncWasm(name string, params, results []ValType, locals []ValType, body []byte) []byte {
	out := []byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00}
	// Type section: 1 func type
	tp := []byte{0x01, 0x60}
	tp = append(tp, uleb(uint32(len(params)))...)
	for _, p := range params {
		tp = append(tp, byte(p))
	}
	tp = append(tp, uleb(uint32(len(results)))...)
	for _, r := range results {
		tp = append(tp, byte(r))
	}
	out = append(out, wasmSection(1, tp)...)
	// Function section: 1 func -> type 0
	out = append(out, wasmSection(3, []byte{0x01, 0x00})...)
	// Export section: 1 func export
	exp := []byte{0x01}
	exp = append(exp, uleb(uint32(len(name)))...)
	exp = append(exp, []byte(name)...)
	exp = append(exp, 0x00, 0x00)
	out = append(out, wasmSection(7, exp)...)
	// Code section: 1 body
	fn := []byte{}
	if len(locals) == 0 {
		fn = append(fn, 0x00)
	} else {
		fn = append(fn, uleb(uint32(len(locals)))...)
		for _, lt := range locals {
			fn = append(fn, 0x01, byte(lt))
		}
	}
	fn = append(fn, body...)
	fn = append(fn, opEnd)
	code := []byte{0x01}
	code = append(code, uleb(uint32(len(fn)))...)
	code = append(code, fn...)
	return append(out, wasmSection(10, code)...)
}

func TestWasmExecScalarOperationsAndControlFlow(t *testing.T) {
	// inc(value: i64) -> i64: local.get 0; i64.const 1; i64.add
	incBin := buildSingleFuncWasm("inc", []ValType{ValI64}, []ValType{ValI64}, nil, []byte{
		opLocalGet, 0,
		opI64Const, 1,
		0x7c, // i64.add
	})
	mod, err := Decode(incBin)
	if err != nil {
		t.Fatalf("Decode inc: %v", err)
	}
	got, err := mod.Call("inc", []Value{I64(9007199254740993)}, 0)
	if err != nil || len(got) != 1 || got[0].I64 != 9007199254740994 {
		t.Fatalf("inc(2^53+1) = %+v, err=%v", got, err)
	}

	// within_limit(value: i64) -> bool (i32): local.get 0; i64.const 7; i64.le_s
	limitBin := buildSingleFuncWasm("within_limit", []ValType{ValI64}, []ValType{ValI32}, nil, []byte{
		opLocalGet, 0,
		opI64Const, 7,
		0x57, // i64.le_s
	})
	limitMod, err := Decode(limitBin)
	if err != nil {
		t.Fatalf("Decode within_limit: %v", err)
	}
	resTrue, err := limitMod.Call("within_limit", []Value{I64(7)}, 0)
	if err != nil || resTrue[0].I32 != 1 {
		t.Fatalf("within_limit(7) = %+v, err=%v", resTrue, err)
	}
	resFalse, err := limitMod.Call("within_limit", []Value{I64(8)}, 0)
	if err != nil || resFalse[0].I32 != 0 {
		t.Fatalf("within_limit(8) = %+v, err=%v", resFalse, err)
	}

	// if/else: max32(a: i32, b: i32) -> i32
	maxBin := buildSingleFuncWasm("max32", []ValType{ValI32, ValI32}, []ValType{ValI32}, nil, []byte{
		opLocalGet, 0, opLocalGet, 1, 0x4a, // i32.gt_s
		opIf, byte(ValI32),
		opLocalGet, 0,
		opElse,
		opLocalGet, 1,
		opEnd,
	})
	maxMod, err := Decode(maxBin)
	if err != nil {
		t.Fatalf("Decode max32: %v", err)
	}
	resMax, err := maxMod.Call("max32", []Value{I32(-4), I32(9)}, 0)
	if err != nil || resMax[0].I32 != 9 {
		t.Fatalf("max32(-4, 9) = %+v, err=%v", resMax, err)
	}
}

func TestWasmExecRejectsImportsAndBoundsSteps(t *testing.T) {
	// Module with an import section (1 import)
	withImport := []byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00}
	withImport = append(withImport, wasmSection(2, []byte{0x01, 0x01, 'e', 0x01, 'f', 0x00, 0x00})...)
	if _, err := Decode(withImport); err == nil || !strings.Contains(err.Error(), "imports") {
		t.Fatalf("expected import rejection, got %v", err)
	}

	// Infinite loop: loop (empty) br 0 end
	loopBin := buildSingleFuncWasm("spin", nil, nil, nil, []byte{
		opLoop, 0x40,
		opBr, 0,
		opEnd,
	})
	mod, err := Decode(loopBin)
	if err != nil {
		t.Fatalf("Decode spin: %v", err)
	}
	if _, err := mod.Call("spin", nil, 50); err == nil || !strings.Contains(err.Error(), "step budget") {
		t.Fatalf("expected step budget trap, got %v", err)
	}

	// Division by zero traps cleanly
	divBin := buildSingleFuncWasm("div", []ValType{ValI64, ValI64}, []ValType{ValI64}, nil, []byte{
		opLocalGet, 0, opLocalGet, 1, 0x7f, // i64.div_s
	})
	divMod, err := Decode(divBin)
	if err != nil {
		t.Fatalf("Decode div: %v", err)
	}
	if _, err := divMod.Call("div", []Value{I64(10), I64(0)}, 0); err == nil || !strings.Contains(err.Error(), "divide by zero") {
		t.Fatalf("expected divide by zero trap, got %v", err)
	}
}

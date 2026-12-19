package wasmexec

import (
	"fmt"
	"math"
	"math/bits"
)

const (
	opUnreachable = 0x00
	opNop         = 0x01
	opBlock       = 0x02
	opLoop        = 0x03
	opIf          = 0x04
	opElse        = 0x05
	opEnd         = 0x0b
	opBr          = 0x0c
	opBrIf        = 0x0d
	opBrTable     = 0x0e
	opReturn      = 0x0f
	opCall        = 0x10
	opDrop        = 0x1a
	opSelect      = 0x1b
	opLocalGet    = 0x20
	opLocalSet    = 0x21
	opLocalTee    = 0x22
	opI32Const    = 0x41
	opI64Const    = 0x42
	opI32Eqz      = 0x45
	opI64Eqz      = 0x50
	opI32WrapI64  = 0xa7
	opI64ExtI32S  = 0xac
	opI64ExtI32U  = 0xad
)

var simpleOps = map[byte]bool{
	opUnreachable: true,
	opNop:         true,
	opElse:        true,
	opEnd:         true,
	opReturn:      true,
	opDrop:        true,
	opSelect:      true,
	opI32Eqz:      true,
	opI64Eqz:      true,
	opI32WrapI64:  true,
	opI64ExtI32S:  true,
	opI64ExtI32U:  true,
}

func isSupportedSimpleOp(op byte) bool {
	if simpleOps[op] {
		return true
	}
	return hasI32Op(op) || hasI64Op(op)
}

func hasI32Op(op byte) bool {
	_, u := i32UnOps[op]
	_, b := i32BinOps[op]
	_, c := i32CmpOps[op]
	return u || b || c
}

func hasI64Op(op byte) bool {
	_, u := i64UnOps[op]
	_, b := i64BinOps[op]
	_, c := i64CmpOps[op]
	return u || b || c
}

var i32UnOps = map[byte]func(uint32) uint32{
	0x67: func(v uint32) uint32 { return uint32(bits.LeadingZeros32(v)) },
	0x68: func(v uint32) uint32 { return uint32(bits.TrailingZeros32(v)) },
	0x69: func(v uint32) uint32 { return uint32(bits.OnesCount32(v)) },
	0xc0: func(v uint32) uint32 { return uint32(int32(int8(v))) },
	0xc1: func(v uint32) uint32 { return uint32(int32(int16(v))) },
}

var i32BinOps = map[byte]func(uint32, uint32) (uint32, error){
	0x6a: func(a, b uint32) (uint32, error) { return a + b, nil },
	0x6b: func(a, b uint32) (uint32, error) { return a - b, nil },
	0x6c: func(a, b uint32) (uint32, error) { return a * b, nil },
	0x6d: func(a, b uint32) (uint32, error) {
		sa, sb := int32(a), int32(b)
		if sb == 0 {
			return 0, fmt.Errorf("wasm integer divide by zero")
		}
		if sa == math.MinInt32 && sb == -1 {
			return 0, fmt.Errorf("wasm integer overflow")
		}
		return uint32(sa / sb), nil
	},
	0x6e: func(a, b uint32) (uint32, error) {
		if b == 0 {
			return 0, fmt.Errorf("wasm integer divide by zero")
		}
		return a / b, nil
	},
	0x6f: func(a, b uint32) (uint32, error) {
		sa, sb := int32(a), int32(b)
		if sb == 0 {
			return 0, fmt.Errorf("wasm integer divide by zero")
		}
		if sa == math.MinInt32 && sb == -1 {
			return 0, nil
		}
		return uint32(sa % sb), nil
	},
	0x70: func(a, b uint32) (uint32, error) {
		if b == 0 {
			return 0, fmt.Errorf("wasm integer divide by zero")
		}
		return a % b, nil
	},
	0x71: func(a, b uint32) (uint32, error) { return a & b, nil },
	0x72: func(a, b uint32) (uint32, error) { return a | b, nil },
	0x73: func(a, b uint32) (uint32, error) { return a ^ b, nil },
	0x74: func(a, b uint32) (uint32, error) { return a << (b & 31), nil },
	0x75: func(a, b uint32) (uint32, error) { return uint32(int32(a) >> (b & 31)), nil },
	0x76: func(a, b uint32) (uint32, error) { return a >> (b & 31), nil },
	0x77: func(a, b uint32) (uint32, error) { return bits.RotateLeft32(a, int(b&31)), nil },
	0x78: func(a, b uint32) (uint32, error) { return bits.RotateLeft32(a, -int(b&31)), nil },
}

var i32CmpOps = map[byte]func(uint32, uint32) bool{
	0x46: func(a, b uint32) bool { return a == b },
	0x47: func(a, b uint32) bool { return a != b },
	0x48: func(a, b uint32) bool { return int32(a) < int32(b) },
	0x49: func(a, b uint32) bool { return a < b },
	0x4a: func(a, b uint32) bool { return int32(a) > int32(b) },
	0x4b: func(a, b uint32) bool { return a > b },
	0x4c: func(a, b uint32) bool { return int32(a) <= int32(b) },
	0x4d: func(a, b uint32) bool { return a <= b },
	0x4e: func(a, b uint32) bool { return int32(a) >= int32(b) },
	0x4f: func(a, b uint32) bool { return a >= b },
}

var i64UnOps = map[byte]func(uint64) uint64{
	0x79: func(v uint64) uint64 { return uint64(bits.LeadingZeros64(v)) },
	0x7a: func(v uint64) uint64 { return uint64(bits.TrailingZeros64(v)) },
	0x7b: func(v uint64) uint64 { return uint64(bits.OnesCount64(v)) },
	0xc2: func(v uint64) uint64 { return uint64(int64(int8(v))) },
	0xc3: func(v uint64) uint64 { return uint64(int64(int16(v))) },
	0xc4: func(v uint64) uint64 { return uint64(int64(int32(v))) },
}

var i64BinOps = map[byte]func(uint64, uint64) (uint64, error){
	0x7c: func(a, b uint64) (uint64, error) { return a + b, nil },
	0x7d: func(a, b uint64) (uint64, error) { return a - b, nil },
	0x7e: func(a, b uint64) (uint64, error) { return a * b, nil },
	0x7f: func(a, b uint64) (uint64, error) {
		sa, sb := int64(a), int64(b)
		if sb == 0 {
			return 0, fmt.Errorf("wasm integer divide by zero")
		}
		if sa == math.MinInt64 && sb == -1 {
			return 0, fmt.Errorf("wasm integer overflow")
		}
		return uint64(sa / sb), nil
	},
	0x80: func(a, b uint64) (uint64, error) {
		if b == 0 {
			return 0, fmt.Errorf("wasm integer divide by zero")
		}
		return a / b, nil
	},
	0x81: func(a, b uint64) (uint64, error) {
		sa, sb := int64(a), int64(b)
		if sb == 0 {
			return 0, fmt.Errorf("wasm integer divide by zero")
		}
		if sa == math.MinInt64 && sb == -1 {
			return 0, nil
		}
		return uint64(sa % sb), nil
	},
	0x82: func(a, b uint64) (uint64, error) {
		if b == 0 {
			return 0, fmt.Errorf("wasm integer divide by zero")
		}
		return a % b, nil
	},
	0x83: func(a, b uint64) (uint64, error) { return a & b, nil },
	0x84: func(a, b uint64) (uint64, error) { return a | b, nil },
	0x85: func(a, b uint64) (uint64, error) { return a ^ b, nil },
	0x86: func(a, b uint64) (uint64, error) { return a << (b & 63), nil },
	0x87: func(a, b uint64) (uint64, error) { return uint64(int64(a) >> (b & 63)), nil },
	0x88: func(a, b uint64) (uint64, error) { return a >> (b & 63), nil },
	0x89: func(a, b uint64) (uint64, error) { return bits.RotateLeft64(a, int(b&63)), nil },
	0x8a: func(a, b uint64) (uint64, error) { return bits.RotateLeft64(a, -int(b&63)), nil },
}

var i64CmpOps = map[byte]func(uint64, uint64) bool{
	0x51: func(a, b uint64) bool { return a == b },
	0x52: func(a, b uint64) bool { return a != b },
	0x53: func(a, b uint64) bool { return int64(a) < int64(b) },
	0x54: func(a, b uint64) bool { return a < b },
	0x55: func(a, b uint64) bool { return int64(a) > int64(b) },
	0x56: func(a, b uint64) bool { return a > b },
	0x57: func(a, b uint64) bool { return int64(a) <= int64(b) },
	0x58: func(a, b uint64) bool { return a <= b },
	0x59: func(a, b uint64) bool { return int64(a) >= int64(b) },
	0x5a: func(a, b uint64) bool { return a >= b },
}

func boolI32(v bool) Value {
	if v {
		return I32(1)
	}
	return I32(0)
}

func (s *frameState) stepNumeric(op byte) error {
	if op == opI32Eqz {
		a, err := s.popI32()
		if err != nil {
			return err
		}
		s.stack = append(s.stack, boolI32(a == 0))
		return nil
	}
	if op == opI64Eqz {
		a, err := s.popI64()
		if err != nil {
			return err
		}
		s.stack = append(s.stack, boolI32(a == 0))
		return nil
	}
	if op == opI32WrapI64 || op == opI64ExtI32S || op == opI64ExtI32U {
		return s.stepConvert(op)
	}
	if handled, err := s.stepI32(op); handled {
		return err
	}
	return s.stepI64(op)
}

func (s *frameState) stepConvert(op byte) error {
	if op == opI32WrapI64 {
		a, err := s.popI64()
		if err != nil {
			return err
		}
		s.stack = append(s.stack, I32(int32(a)))
		return nil
	}
	a, err := s.popI32()
	if err != nil {
		return err
	}
	if op == opI64ExtI32S {
		s.stack = append(s.stack, I64(int64(a)))
		return nil
	}
	s.stack = append(s.stack, I64(int64(uint32(a))))
	return nil
}

func (s *frameState) stepI32(op byte) (bool, error) {
	if fn, ok := i32UnOps[op]; ok {
		a, err := s.popI32()
		if err != nil {
			return true, err
		}
		s.stack = append(s.stack, I32(int32(fn(uint32(a)))))
		return true, nil
	}
	if fn, ok := i32BinOps[op]; ok {
		b, err := s.popI32()
		if err != nil {
			return true, err
		}
		a, err := s.popI32()
		if err != nil {
			return true, err
		}
		res, err := fn(uint32(a), uint32(b))
		if err != nil {
			return true, err
		}
		s.stack = append(s.stack, I32(int32(res)))
		return true, nil
	}
	if fn, ok := i32CmpOps[op]; ok {
		b, err := s.popI32()
		if err != nil {
			return true, err
		}
		a, err := s.popI32()
		if err != nil {
			return true, err
		}
		s.stack = append(s.stack, boolI32(fn(uint32(a), uint32(b))))
		return true, nil
	}
	return false, nil
}

func (s *frameState) stepI64(op byte) error {
	if fn, ok := i64UnOps[op]; ok {
		a, err := s.popI64()
		if err != nil {
			return err
		}
		s.stack = append(s.stack, I64(int64(fn(uint64(a)))))
		return nil
	}
	if fn, ok := i64BinOps[op]; ok {
		b, err := s.popI64()
		if err != nil {
			return err
		}
		a, err := s.popI64()
		if err != nil {
			return err
		}
		res, err := fn(uint64(a), uint64(b))
		if err != nil {
			return err
		}
		s.stack = append(s.stack, I64(int64(res)))
		return nil
	}
	if fn, ok := i64CmpOps[op]; ok {
		b, err := s.popI64()
		if err != nil {
			return err
		}
		a, err := s.popI64()
		if err != nil {
			return err
		}
		s.stack = append(s.stack, boolI32(fn(uint64(a), uint64(b))))
		return nil
	}
	return fmt.Errorf("unsupported wasm opcode 0x%02x", op)
}

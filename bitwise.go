package storeypole

import (
	"fmt"
	"strconv"
)

var bitwiseOperators = map[string]string{
	"&": "bvand", "|": "bvor", "^": "bvxor", "&^": "bvand", "<<": "bvshl", ">>": "bvashr",
}

// Integer terms remain in the signed Int theory outside bit operations.
// Clamp the shift count before converting it so large counts cannot wrap.
func bitwiseTerm(op string, left, right term, overflow overflowMode) (term, string, error) {
	if left.sort != integer || right.sort != integer {
		return term{}, "", fmt.Errorf("invalid operands for %s", op)
	}
	bits, err := bitwiseWidth(op, left.bits, right.bits)
	if err != nil {
		return term{}, "", err
	}
	x, y := asBits(left.code, bits), asBits(right.code, bits)
	safe := "true"
	if overflow != bitVectorOverflow {
		safe = conjunction(bounded(left.code, bits), bounded(right.code, bits))
	}
	switch op {
	case "&^":
		y = app("bvnot", y)
	case "<<", ">>":
		width := strconv.Itoa(bits)
		y = asBits(app("ite", app("<", right.code, width), right.code, width), bits)
		safe = app(">=", right.code, "0")
		if overflow != bitVectorOverflow {
			safe = conjunction(bounded(left.code, bits), safe)
		}
	}
	result := app(bitwiseOperators[op], x, y)
	if op == "<<" && overflow != bitVectorOverflow {
		safe = conjunction(safe, app("=", app("bvashr", result, y), x))
	}
	return term{code: signedBits(result, bits), sort: integer, bits: bits}, safe, nil
}

func bitwiseWidth(op string, left, right int) (int, error) {
	if op == "<<" || op == ">>" {
		if left == 0 {
			return 64, nil
		}
		return left, nil
	}
	if left == 0 {
		left = right
	}
	if left == 0 {
		return 64, nil
	}
	if right != 0 && left != right {
		return 0, fmt.Errorf("%s requires operands of the same integer width", op)
	}
	return left, nil
}

func asBits(value string, bits int) string {
	return app("(_ int2bv "+strconv.Itoa(bits)+")", value)
}

func signedBits(value string, bits int) string {
	sign := strconv.Itoa(bits - 1)
	negative := app("=", app("(_ extract "+sign+" "+sign+")", "vector"), "#b1")
	unsigned := app("bv2int", "vector")
	modulus := strconv.FormatUint(uint64(1)<<(bits-1), 10)
	signed := app("ite", negative, app("-", unsigned, app("*", "2", modulus)), unsigned)
	return app("let", "((vector "+value+"))", signed)
}

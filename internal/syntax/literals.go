package syntax

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

func DecodeString(text string) (string, bool) {
	if len(text) < 2 || (text[0] != '"' && text[0] != '\'') || text[0] != text[len(text)-1] {
		return "", false
	}
	return decodeCoreStringBody(text[1:len(text)-1], text[0])
}

func decodeCoreStringBody(text string, quote byte) (string, bool) {
	var value strings.Builder
	for text != "" {
		first := text[0]
		switch {
		case first == quote || first == '\n' || first == '\r':
			return "", false
		case first != '\\':
			value.WriteByte(first)
			text = text[1:]
		case len(text) < 2:
			return "", false
		case text[1] == '|' || text[1] == '0':
			b := text[1]
			if b == '0' {
				b = 0
			}
			value.WriteByte(b)
			text = text[2:]
		default:
			r, wide, rest, ok := coreEscape(text)
			if !ok {
				return "", false
			}
			if wide {
				value.WriteRune(r)
			} else {
				value.WriteByte(byte(r))
			}
			text = rest
		}
	}
	return value.String(), true
}

func coreEscape(text string) (rune, bool, string, bool) {
	switch text[1] {
	case '"', '\'':
		return rune(text[1]), false, text[2:], true
	case 'n', 'r', 't', '\\', 'x', 'u':
		r, wide, rest, err := strconv.UnquoteChar(text, 0)
		return r, wide, rest, err == nil
	default:
		return 0, false, "", false
	}
}

var signedLiteral = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:[_,][0-9]+)*|0[xX][0-9a-fA-F]+(?:[_,][0-9a-fA-F]+)*)$`)

func ParseSigned(cell string, bits int) (int64, error) {
	if !signedLiteral.MatchString(cell) {
		return 0, fmt.Errorf("expected a signed integer literal")
	}
	clean := strings.NewReplacer("_", "", ",", "").Replace(cell)
	if strings.ContainsAny(clean, "xX") {
		return strconv.ParseInt(clean, 0, bits)
	}
	return strconv.ParseInt(clean, 10, bits)
}

func ParseInteger(word string) (*big.Int, bool) {
	word = strings.ReplaceAll(word, "_", "")
	if strings.HasPrefix(word, "0x") || strings.HasPrefix(word, "0X") {
		return new(big.Int).SetString(word[2:], 16)
	}
	return new(big.Int).SetString(word, 10)
}

package storeypole

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/tools/go/ssa"
)

// Model each Go byte as one SMT character from U+0100 to U+01FF.
// This preserves byte length and ordinal matching, even for non-UTF-8 strings.
func smtBytes(value string) string {
	var text strings.Builder
	text.WriteByte('"')
	for i := range len(value) {
		fmt.Fprintf(&text, "\\u{%x}", 0x100+int(value[i]))
	}
	text.WriteByte('"')
	return text.String()
}

func byteRange(minimum, maximum byte) string {
	return app("re.range", smtBytes(string([]byte{minimum})), smtBytes(string([]byte{maximum})))
}

func stringDomain(code string) string {
	_, maxLength := signedBounds(64)
	return conjunction(app("str.in_re", code, app("re.*", byteRange(0, 255))), app("<=", app("str.len", code), maxLength))
}

func decodeSMTString(literal string) (any, error) {
	if len(literal) < 2 || literal[0] != '"' || literal[len(literal)-1] != '"' {
		return nil, fmt.Errorf("invalid SMT string %q", literal)
	}
	var result strings.Builder
	text := literal[1 : len(literal)-1]
	for text != "" {
		code, rest, err := encodedByte(text)
		if err != nil {
			return nil, err
		}
		result.WriteByte(code)
		text = rest
	}
	return reportString(result.String()), nil
}

func reportString(raw string) any {
	if !utf8.ValidString(raw) {
		return map[string]string{"base64": base64.StdEncoding.EncodeToString([]byte(raw))}
	}
	return raw
}

func encodedByte(text string) (byte, string, error) {
	code, size := utf8.DecodeRuneInString(text)
	rest := text[size:]
	if escaped, ok := strings.CutPrefix(text, "\\u{"); ok {
		hex, after, closed := strings.Cut(escaped, "}")
		value, err := strconv.ParseUint(hex, 16, 32)
		if !closed || err != nil || value < 0x100 || value > 0x1ff {
			return 0, "", fmt.Errorf("invalid byte model escape %q", text)
		}
		code, rest = rune(value), after
	}
	if code < 0x100 || code > 0x1ff {
		return 0, "", fmt.Errorf("invalid byte model character U+%04X", code)
	}
	return byte(code - 0x100), rest, nil
}

var textPrimitives = map[string]string{
	"starts_with": "str.prefixof", "ends_with": "str.suffixof", "contains": "str.contains",
}

var characterClasses = map[string]string{
	"is_ascii":              byteRange(0, 127),
	"is_ascii_printable":    byteRange(32, 126),
	"is_ascii_alphanumeric": app("re.union", byteRange('A', 'Z'), byteRange('a', 'z'), byteRange('0', '9')),
}

func stringPrimitive(name string, args []term) (term, error) {
	for _, arg := range args {
		if !isByteSequence(arg.sort) {
			return term{}, fmt.Errorf("%s requires string arguments", name)
		}
	}
	if op := textPrimitives[name]; op != "" && len(args) == 2 {
		if name == "contains" {
			return term{code: app(op, args[0].code, args[1].code), sort: boolean}, nil
		}
		return term{code: app(op, args[1].code, args[0].code), sort: boolean}, nil
	}
	if name == "bytes_equal" && len(args) == 2 && args[0].sort == bytesSort && args[1].sort == bytesSort {
		return term{code: app("=", args[0].code, args[1].code), sort: boolean}, nil
	}
	if len(args) == 1 {
		return stringPredicate(name, args[0].code)
	}
	return term{}, fmt.Errorf("unsupported string primitive or wrong argument count for %s", name)
}

func stringPredicate(name, code string) (term, error) {
	if class := characterClasses[name]; class != "" {
		return term{code: app("str.in_re", code, app("re.*", class)), sort: boolean}, nil
	}
	switch name {
	case "len":
		return term{code: app("str.len", code), sort: integer, bits: 64}, nil
	case "is_empty":
		return term{code: app("=", code, `""`), sort: boolean}, nil
	case "has_control_chars":
		control := app("re.union", byteRange(0, 31), byteRange(127, 127))
		all := app("re.*", byteRange(0, 255))
		return term{code: app("str.in_re", code, app("re.++", all, control, all)), sort: boolean}, nil
	}
	return term{}, fmt.Errorf("unsupported Go contract primitive %q", name)
}

func goStringPrimitive(call *ssa.CallCommon) string {
	if builtin, ok := call.Value.(*ssa.Builtin); ok && builtin.Name() == "len" && len(call.Args) == 1 {
		if ty, _ := scalarType(call.Args[0].Type()); isByteSequence(ty) {
			return "len"
		}
	}
	callee := call.StaticCallee()
	if callee != nil && callee.Pkg != nil && callee.Pkg.Pkg.Path() == "strings" {
		return map[string]string{"HasPrefix": "starts_with", "HasSuffix": "ends_with", "Contains": "contains"}[callee.Name()]
	}
	if callee != nil && callee.Pkg != nil && callee.Pkg.Pkg.Path() == "bytes" {
		return map[string]string{"Equal": "bytes_equal", "HasPrefix": "starts_with", "HasSuffix": "ends_with", "Contains": "contains"}[callee.Name()]
	}
	return ""
}

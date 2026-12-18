package storeypole_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

const spec = "# example\n\n## Behavior\n\n" +
	"### `Accept(value: i32, ready: bool) -> bool`\n\n" +
	"| value | ready | returns |\n" +
	"| --- | --- | --- |\n" +
	"| +0008 | true | true |\n" +
	"| -2147483648 | false | false |\n\n" +
	"### `Floor() -> i64`\n\n" +
	"| returns |\n" +
	"| --- |\n" +
	"| -9223372036854775808 |\n"

func TestGenerate(t *testing.T) {
	var want, got bytes.Buffer
	if err := storeypole.Generate(&want, "example", strings.NewReader(spec)); err != nil {
		t.Fatal(err)
	}
	crlf := "\ufeff" + strings.ReplaceAll(spec, "\n", "\r\n")
	if err := storeypole.Generate(&got, "example", strings.NewReader(crlf)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatal("BOM or CRLF changed the generated source")
	}
	for _, snippet := range []string{
		"package example",
		"var call func(int32, bool) bool = Accept",
		"call(8, true)",
		"call(-2147483648, false)",
		"var call func() int64 = Floor",
		`"spec line 16: Floor() = %v, want -9223372036854775808"`,
	} {
		if !strings.Contains(got.String(), snippet) {
			t.Errorf("missing %q in generated source:\n%s", snippet, &got)
		}
	}
}

func TestGenerateRejectsUnsupportedAndMalformedSpecs(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"capabilities", strings.Replace(spec, "## Behavior", "## Permissions\n- Only: `telepathy`\n\n## Behavior", 1), "line 4: unrecognized permission directive"},
		{"contract", strings.Replace(spec, "| value", "- Given `result == false`\n| value", 1), "line 7: unknown name or invalid operand"},
		{"unknown column", strings.Replace(spec, "| value | ready", "| extra | value", 1), "line 7: expected example columns"},
		{"bad separator", strings.Replace(spec, "| --- | --- | --- |", "| --- | foo | --- |", 1), "line 8: invalid example table separator"},
		{"bad width", strings.Replace(spec, "| +0008 | true | true |", "| +0008 | true |", 1), "line 9: expected an example with 3 cells"},
		{"overflow", strings.Replace(spec, "+0008", "2147483648", 1), "line 9: invalid int32 example value"},
		{"nonliteral", strings.Replace(spec, "+0008", "1+2", 1), "line 9: invalid int32 example value"},
		{"bad bool", strings.Replace(spec, "| true |", "| 1 |", 1), "line 9: invalid bool example value"},
		{"duplicate function", strings.Replace(spec, "Floor()", "Accept()", 1), "line 12: duplicate function Accept"},
		{"empty example table", strings.Replace(spec, "| -9223372036854775808 |\n", "", 1), "line 16: expected at least one example row"},
		{"bad encoding", spec + "\xff", "line 17: expected UTF-8 text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			err := storeypole.Generate(&output, "example", strings.NewReader(tt.input))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
			if output.Len() != 0 {
				t.Errorf("wrote %d bytes for an invalid spec", output.Len())
			}
		})
	}
}

type brokenWriter struct{ err error }

func (w brokenWriter) Write([]byte) (int, error) { return 0, w.err }

func TestGenerateReturnsWriteError(t *testing.T) {
	want := errors.New("write failed")
	err := storeypole.Generate(brokenWriter{want}, "example", strings.NewReader(spec))
	if !errors.Is(err, want) {
		t.Errorf("error = %v, want %v", err, want)
	}
}

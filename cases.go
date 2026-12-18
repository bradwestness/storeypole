package storeypole

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

var caseBinding = regexp.MustCompile("^- `([A-Za-z_][A-Za-z0-9_]*)`:(?: `([^`]+)`)?$")

func (d *document) scalarCase(fn function, names, types []string) (example, error) {
	label := strings.TrimSpace(strings.TrimPrefix(d.peek(), "#### Case:"))
	if label == "" {
		return example{}, d.errorf("expected a case label")
	}
	row := example{line: d.next + 1, label: label, values: make([]string, len(names)), raw: make([]string, len(names))}
	d.next++
	d.skipBlank()
	columns := make(map[string]int, len(names))
	for i, name := range names {
		columns[name] = i
	}
	for strings.HasPrefix(d.peek(), "-") {
		binding := caseBinding.FindStringSubmatch(d.peek())
		if binding == nil {
			return example{}, d.errorf("expected a scalar case binding, got %q", d.peek())
		}
		i, known := columns[binding[1]]
		if !known || row.values[i] != "" {
			return example{}, d.errorf("unknown or duplicate case binding %q", binding[1])
		}
		value, raw, err := d.caseValue(fn, types[i], binding[2], i < len(fn.params))
		if err != nil {
			return example{}, err
		}
		row.values[i], row.raw[i] = value, raw
		d.skipBlank()
	}
	for i, cell := range row.values {
		if cell == "" {
			return example{}, d.errorf("case %q is missing %s", label, names[i])
		}
	}
	return row, nil
}

func (d *document) caseValue(fn function, typ, cell string, input bool) (string, string, error) {
	if cell == "" {
		if typ != "string" && typ != "[]byte" {
			return "", "", d.errorf("fenced case fixture requires a string or bytes binding")
		}
		d.next++
		d.skipBlank()
		marker, _ := syntax.OpenFence(strings.TrimSpace(d.peek()))
		if marker == "" {
			return "", "", d.errorf("expected a fenced case fixture")
		}
		end := syntax.FenceEnd(d.lines, d.next+1, marker)
		if end < 0 {
			return "", "", d.errorf("unclosed fenced case fixture")
		}
		raw := strings.Join(d.lines[d.next+1:end], "\n")
		d.next = end + 1
		if typ == "[]byte" {
			return bytesGoLiteral(raw), raw, nil
		}
		return strconv.Quote(raw), raw, nil
	}
	raw := cell
	cell = exampleConstant(cell, typ, fn.constants)
	if input && cell == "non_nil" {
		return "", "", d.errorf("invalid %s example value %q", typ, cell)
	}
	value, err := d.exampleLiteral(cell, typ)
	d.next++
	return value, raw, err
}

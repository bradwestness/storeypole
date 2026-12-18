package storeypole

import (
	"regexp"
	"strings"
)

var caseBinding = regexp.MustCompile("^- `([A-Za-z_][A-Za-z0-9_]*)`: `([^`]+)`$")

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
			return example{}, d.errorf("expected an inline scalar case binding, got %q", d.peek())
		}
		i, known := columns[binding[1]]
		if !known || row.values[i] != "" {
			return example{}, d.errorf("unknown or duplicate case binding %q", binding[1])
		}
		cell := binding[2]
		row.raw[i] = cell
		if value, ok := fn.constants[cell]; ok {
			cell = value.normalized
		}
		value, ok := goLiteral(cell, types[i])
		if !ok || (i < len(fn.params) && cell == "non_nil") {
			return example{}, d.errorf("invalid %s example value %q for %s", types[i], cell, binding[1])
		}
		row.values[i] = value
		d.next++
		d.skipBlank()
	}
	for i, cell := range row.values {
		if cell == "" {
			return example{}, d.errorf("case %q is missing %s", label, names[i])
		}
	}
	return row, nil
}

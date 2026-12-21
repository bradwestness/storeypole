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
		if err := d.caseEntry(&row, fn, columns, types); err != nil {
			return example{}, err
		}
		d.skipBlank()
	}
	for i, cell := range row.values {
		if cell == "" {
			return example{}, d.errorf("case %q is missing %s", label, names[i])
		}
	}
	return row, nil
}

func (d *document) caseEntry(row *example, fn function, columns map[string]int, types []string) error {
	binding := caseBinding.FindStringSubmatch(d.peek())
	if binding == nil {
		return d.errorf("expected a scalar case binding, got %q", d.peek())
	}
	key, cell := binding[1], binding[2]
	if key == "seed" || key == "stdin" || key == "stdout" || key == "stderr" {
		return d.caseMetadata(row, fn, key, cell)
	}
	i, known := columns[key]
	if !known || row.values[i] != "" {
		return d.errorf("unknown or duplicate case binding %q", key)
	}
	value, raw, err := d.caseValue(fn, types[i], cell, i < len(fn.params))
	if err != nil {
		return err
	}
	row.values[i], row.raw[i] = value, raw
	return nil
}

func (d *document) caseMetadata(row *example, fn function, key, cell string) error {
	if key == "seed" {
		if row.seed != nil || cell == "" {
			return d.errorf("duplicate or invalid case seed binding")
		}
		text := exampleConstant(cell, "int64", fn.constants)
		n, err := syntax.ParseSigned(text, 64)
		if err != nil || n < 0 {
			return d.errorf("example seed must be a non-negative signed 64-bit integer")
		}
		seed := uint64(n)
		row.seed = &seed
		d.next++
		return nil
	}
	var dest **string
	switch key {
	case "stdin":
		dest = &row.stdin
	case "stdout":
		dest = &row.stdout
	case "stderr":
		dest = &row.stderr
	}
	if *dest != nil {
		return d.errorf("duplicate case binding %q", key)
	}
	literal, _, err := d.caseValue(fn, "string", cell, false)
	if err != nil {
		return err
	}
	text, err := strconv.Unquote(literal)
	if err != nil {
		return err
	}
	*dest = &text
	return nil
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

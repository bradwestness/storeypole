package storeypole

import (
	"slices"
	"strconv"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type exampleTable struct {
	headers []string
	index   map[string]int
	names   []string
	types   []string
}

func (d *document) table(fn function, names, types []string) ([]example, error) {
	headers := syntax.Cells(d.peek())
	index, valid := exampleIndices(headers, names)
	if !valid {
		return nil, d.errorf("expected example columns %s, got %q", strings.Join(names, ", "), d.peek())
	}
	d.next++
	if err := d.separator(len(headers)); err != nil {
		return nil, err
	}
	table := exampleTable{headers: headers, index: index, names: names, types: types}
	var rows []example
	for strings.HasPrefix(d.peek(), "|") {
		row, err := d.exampleRow(fn, table)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
		d.next++
	}
	if len(rows) == 0 {
		return nil, d.errorf("expected at least one example row")
	}
	return rows, nil
}

func exampleIndices(headers, names []string) (map[string]int, bool) {
	index := make(map[string]int, len(headers))
	for i, header := range headers {
		name := syntax.UnwrapCode(header)
		if _, duplicate := index[name]; duplicate || (!slices.Contains(names, name) && name != "seed" && name != "stdin" && name != "stdout" && name != "stderr") {
			return nil, false
		}
		headers[i], index[name] = name, i
	}
	for _, name := range names {
		if _, present := index[name]; !present {
			return nil, false
		}
	}
	return index, len(headers) != 0
}

func (d *document) separator(width int) error {
	columns := syntax.Cells(d.peek())
	if len(columns) != width {
		return d.errorf("expected a separator with %d columns", width)
	}
	for _, cell := range columns {
		if !syntax.IsTableSeparator(cell) {
			return d.errorf("invalid example table separator %q", cell)
		}
	}
	d.next++
	return nil
}

func (d *document) exampleRow(fn function, table exampleTable) (example, error) {
	source := syntax.Cells(d.peek())
	if len(source) != len(table.headers) {
		return example{}, d.errorf("expected an example with %d cells and a closing pipe", len(table.headers))
	}
	row := example{line: d.next + 1, headers: table.headers, source: source}
	for i, name := range table.names {
		raw := source[table.index[name]]
		cell := exampleConstant(raw, table.types[i], fn.constants)
		literal, err := d.exampleLiteral(cell, table.types[i])
		if err != nil {
			return example{}, err
		}
		if i < len(fn.params) && cell == "non_nil" {
			return example{}, d.errorf("invalid %s example value %q in column %d", table.types[i], cell, i+1)
		}
		row.values, row.raw = append(row.values, literal), append(row.raw, raw)
	}
	err := d.exampleMetadata(&row, table.index, source, fn.constants)
	return row, err
}

func (d *document) exampleMetadata(row *example, index map[string]int, source []string, constants map[string]specConstant) error {
	if i, has := index["seed"]; has {
		text := exampleConstant(source[i], "int64", constants)
		n, err := syntax.ParseSigned(text, 64)
		if err != nil || n < 0 {
			return d.errorf("example seed must be a non-negative signed 64-bit integer")
		}
		seed := uint64(n)
		row.seed = &seed
	}
	for _, field := range []struct {
		key  string
		dest **string
	}{{"stdin", &row.stdin}, {"stdout", &row.stdout}, {"stderr", &row.stderr}} {
		if i, has := index[field.key]; has {
			text := exampleConstant(source[i], "string", constants)
			literal, err := d.exampleLiteral(text, "string")
			if err != nil {
				return err
			}
			value, err := strconv.Unquote(literal)
			if err != nil {
				return err
			}
			*field.dest = &value
		}
	}
	return nil
}

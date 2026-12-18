package storeypole

import (
	"bufio"
	"fmt"
	"go/token"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	titlePattern     = regexp.MustCompile(`^# [A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)*$`)
	signaturePattern = regexp.MustCompile("^### `([A-Za-z_][A-Za-z0-9_]*)\\(([^()]*)\\) -> (bool|i32|i64|int|error|\\((?:bool|i32|i64|int), error\\))`$")
	separatorPattern = regexp.MustCompile(`^:?-{3,}:?$`)
)

type parameter struct {
	name    string
	goType  string
	surface string
}

type example struct {
	line   int
	label  string
	values []string
	raw    []string
}

type function struct {
	name      string
	line      int
	params    []parameter
	result    string
	surface   string
	withError bool
	constants map[string]specConstant
	contracts []contract
	rows      []example
}

type specification struct {
	name       string
	capability string
	constants  map[string]specConstant
	functions  []function
}

type document struct {
	lines []string
	next  int
}

func readDocument(r io.Reader) (*document, error) {
	doc := &document{}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		if len(doc.lines) == 0 {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		if !utf8.ValidString(line) || strings.ContainsRune(line, '\x00') {
			return nil, fmt.Errorf("line %d: expected UTF-8 text without NUL bytes", len(doc.lines)+1)
		}
		doc.lines = append(doc.lines, strings.TrimRight(line, " \t"))
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read specification at line %d: %w", len(doc.lines)+1, err)
	}
	return doc, nil
}

func parse(r io.Reader) (specification, error) {
	doc, err := readDocument(r)
	if err != nil {
		return specification{}, err
	}
	doc.skipBlank()
	if !titlePattern.MatchString(doc.peek()) {
		return specification{}, doc.errorf("expected a module title (# name)")
	}
	name := strings.TrimPrefix(doc.peek(), "# ")
	doc.next++
	doc.skipProse()
	capability, constants, err := doc.policy()
	if err != nil {
		return specification{}, err
	}
	if doc.peek() != "## Behavior" {
		return specification{}, doc.errorf("expected ## Behavior, got %q", doc.peek())
	}
	doc.next++
	functions, err := doc.functions(constants)
	return specification{name: name, capability: capability, constants: constants, functions: functions}, err
}

func (d *document) functions(constants map[string]specConstant) ([]function, error) {
	var functions []function
	seen := make(map[string]bool)
	d.skipBlank()
	for d.next < len(d.lines) {
		fn, err := d.signature()
		if err != nil {
			return nil, err
		}
		if seen[fn.name] {
			return nil, d.errorf("duplicate function %s", fn.name)
		}
		seen[fn.name] = true
		fn.constants = constants
		d.next++
		d.skipProse()
		fn.contracts, err = d.contracts(fn)
		if err != nil {
			return nil, err
		}
		if err := validateContracts(fn); err != nil {
			return nil, err
		}
		if err := d.functionExamples(&fn); err != nil {
			return nil, err
		}
		functions = append(functions, fn)
		d.skipBlank()
	}
	if len(functions) == 0 {
		return nil, d.errorf("expected at least one function")
	}
	return functions, nil
}

func (d *document) signature() (function, error) {
	parts := signaturePattern.FindStringSubmatch(d.peek())
	if parts == nil || !token.IsIdentifier(parts[1]) || parts[1] == "_" {
		return function{}, d.errorf("expected a supported function heading, got %q", d.peek())
	}
	result, withError := strings.CutSuffix(strings.TrimPrefix(parts[3], "("), ", error)")
	fn := function{name: parts[1], line: d.next + 1, result: goType(result), surface: parts[3], withError: withError}
	if params := strings.TrimSpace(parts[2]); params != "" {
		var err error
		fn.params, err = parseParameters(params)
		if err != nil {
			return function{}, d.errorf("%v", err)
		}
	}
	return fn, nil
}

func parseParameters(text string) ([]parameter, error) {
	var params []parameter
	seen := make(map[string]bool)
	for _, field := range strings.Split(text, ",") {
		name, kind, _ := strings.Cut(field, ":")
		name, kind = strings.TrimSpace(name), strings.TrimSpace(kind)
		if !token.IsIdentifier(name) || reservedSpecName(name) || seen[name] {
			return nil, fmt.Errorf("invalid or duplicate parameter %q", name)
		}
		if typ := goType(kind); typ != "" {
			params = append(params, parameter{name: name, goType: typ, surface: kind})
		} else {
			return nil, fmt.Errorf("unsupported parameter type %q for %s", kind, name)
		}
		seen[name] = true
	}
	return params, nil
}

func goType(name string) string {
	switch name {
	case "bool":
		return "bool"
	case "i32":
		return "int32"
	case "i64", "int":
		return "int64"
	case "error":
		return "error"
	default:
		return ""
	}
}

func tableColumns(fn function) ([]string, []string) {
	names := make([]string, 0, len(fn.params)+1)
	types := make([]string, 0, len(fn.params)+1)
	for _, param := range fn.params {
		names = append(names, param.name)
		types = append(types, param.goType)
	}
	names = append(names, "returns")
	types = append(types, fn.result)
	if fn.withError {
		names = append(names, "error")
		types = append(types, "error")
	}
	return names, types
}

func (d *document) functionExamples(fn *function) error {
	names, types := tableColumns(*fn)
	if strings.HasPrefix(d.peek(), "|") {
		rows, err := d.table(*fn, names, types)
		if err != nil {
			return err
		}
		fn.rows = rows
	}
	d.skipBlank()
	for strings.HasPrefix(d.peek(), "#### Case:") {
		row, err := d.scalarCase(*fn, names, types)
		if err != nil {
			return err
		}
		fn.rows = append(fn.rows, row)
		d.skipBlank()
	}
	if len(fn.rows) == 0 && len(fn.contracts) == 0 {
		return d.errorf("expected a contract or an example for %s, got %q", fn.name, d.peek())
	}
	return nil
}

func (d *document) table(fn function, names, types []string) ([]example, error) {
	if !slices.Equal(cells(d.peek()), names) {
		return nil, d.errorf("expected example columns %s, got %q", strings.Join(names, ", "), d.peek())
	}
	d.next++
	if err := d.separator(len(names)); err != nil {
		return nil, err
	}
	return d.examples(types, len(fn.params), fn.constants)
}

func (d *document) separator(width int) error {
	columns := cells(d.peek())
	if len(columns) != width {
		return d.errorf("expected a separator with %d columns", width)
	}
	for _, cell := range columns {
		if !separatorPattern.MatchString(cell) {
			return d.errorf("invalid example table separator %q", cell)
		}
	}
	d.next++
	return nil
}

func (d *document) examples(types []string, arity int, constants map[string]specConstant) ([]example, error) {
	var rows []example
	for strings.HasPrefix(d.peek(), "|") {
		values := cells(d.peek())
		if len(values) != len(types) {
			return nil, d.errorf("expected an example with %d cells and a closing pipe", len(types))
		}
		raw := slices.Clone(values)
		for i, cell := range values {
			if value, ok := constants[cell]; ok {
				cell = value.normalized
			}
			literal, ok := goLiteral(cell, types[i])
			if !ok || (i < arity && cell == "non_nil") {
				return nil, d.errorf("invalid %s example value %q in column %d", types[i], cell, i+1)
			}
			values[i] = literal
		}
		rows = append(rows, example{line: d.next + 1, values: values, raw: raw})
		d.next++
	}
	if len(rows) == 0 {
		return nil, d.errorf("expected at least one example row")
	}
	return rows, nil
}

func goLiteral(cell, typ string) (string, bool) {
	if typ == "bool" {
		return cell, cell == "true" || cell == "false"
	}
	if typ == "error" {
		return cell, cell == "nil" || cell == "non_nil"
	}
	bits := 64
	if typ == "int32" {
		bits = 32
	}
	value, err := parseSigned(cell, bits)
	return strconv.FormatInt(value, 10), err == nil
}

var signedLiteral = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:[_,][0-9]+)*|0[xX][0-9a-fA-F]+(?:[_,][0-9a-fA-F]+)*)$`)

func parseSigned(cell string, bits int) (int64, error) {
	if !signedLiteral.MatchString(cell) {
		return 0, fmt.Errorf("expected a signed integer literal")
	}
	clean := strings.NewReplacer("_", "", ",", "").Replace(cell)
	if strings.ContainsAny(clean, "xX") {
		return strconv.ParseInt(clean, 0, bits)
	}
	return strconv.ParseInt(clean, 10, bits)
}

func cells(line string) []string {
	if len(line) < 3 || line[0] != '|' || line[len(line)-1] != '|' {
		return nil
	}
	columns := strings.Split(line[1:len(line)-1], "|")
	for i, value := range columns {
		columns[i] = strings.TrimSpace(value)
	}
	return columns
}

func (d *document) peek() string {
	if d.next < len(d.lines) {
		return d.lines[d.next]
	}
	return ""
}

func (d *document) skipBlank() {
	for d.next < len(d.lines) && d.peek() == "" {
		d.next++
	}
}

func (d *document) skipProse() {
	d.skipBlank()
	for line := d.peek(); line != "" && !strings.ContainsRune("#|->*+`~< \t", rune(line[0])); line = d.peek() {
		d.next++
		d.skipBlank()
	}
}

func (d *document) errorf(format string, args ...any) error {
	return fmt.Errorf("line %d: %s", d.next+1, fmt.Sprintf(format, args...))
}

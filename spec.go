package storeypole

import (
	"bufio"
	"fmt"
	"go/token"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/bradwestness/storeypole/internal/syntax"
)

var (
	titlePattern     = regexp.MustCompile(`^# [A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)*$`)
	signaturePattern = regexp.MustCompile("^### `((?:[A-Z][A-Za-z0-9_]*::)?[A-Za-z_][A-Za-z0-9_]*)\\(([^()]*)\\) -> (bool|i32|i64|int|string|bytes|f64|unit|error|[A-Z][A-Za-z0-9_]*|\\((?:bool|i32|i64|int|string|bytes|f64|[A-Z][A-Za-z0-9_]*), error\\))`$")
)

type parameter struct {
	mut     bool
	name    string
	goType  string
	surface string
}

type example struct {
	seed    *uint64
	stdin   *string
	stdout  *string
	stderr  *string
	headers []string
	source  []string
	line    int
	label   string
	values  []string
	raw     []string
}

type function struct {
	description     string
	parameterDocs   map[string]string
	receiver        string
	method          string
	name            string
	line            int
	uncheckedReason string
	params          []parameter
	result          string
	surface         string
	withError       bool
	constants       map[string]specConstant
	overflow        overflowMode
	contracts       []contract
	rows            []example
	workloads       workloads
	enums           map[string]*enumDefinition
	records         map[string]*recordDefinition
}

type specification struct {
	description   string
	invariants    []recordInvariant
	expectFailure *failureExpectation
	kind          string
	dependencies  dependencySpec
	name          string
	policy        goPolicy
	constants     map[string]specConstant
	functions     []function
	sequences     []sequenceSuite
	machines      []machineSuite
}

type document struct {
	lines    []string
	next     int
	fixtures fixtureReader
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
		doc.lines = append(doc.lines, line)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read specification at line %d: %w", len(doc.lines)+1, err)
	}
	return doc, nil
}

func parse(r io.Reader) (specification, error) {
	return parseGoSpec(r, nil)
}

func (doc *document) behavior() (specification, error) {
	spec, err := doc.preamble()
	if err != nil {
		return specification{}, err
	}
	seen := make(map[string]bool)
	for doc.peek() != "" {
		if parsed, err := doc.dependencySection(&spec.dependencies, seen); parsed || err != nil {
			if err != nil {
				return spec, err
			}
			continue
		}
		switch doc.peek() {
		case "## Invariants":
			err = doc.recordInvariants(&spec)
		case "## Expect Failure":
			err = doc.expectFailure(&spec)
		case "## Behavior", "## Interface", "## Tests":
			if spec.kind != "" {
				return spec, doc.errorf("a document can declare only one of Behavior, Interface, or Tests")
			}
			spec.kind = strings.ToLower(strings.TrimPrefix(doc.peek(), "## "))
			doc.next++
			spec.functions, err = doc.functions(spec.constants, spec.policy.arithmetic(), spec.kind)
		default:
			err = doc.moduleWorkload(&spec)
		}
		if err != nil {
			return spec, err
		}
	}
	return spec, doc.checkStructure(spec)
}

func (doc *document) checkStructure(spec specification) error {
	if spec.kind == "" {
		return doc.errorf("expected ## Behavior, ## Interface, or ## Tests")
	}
	if spec.expectFailure != nil && spec.kind != "tests" && spec.kind != "behavior" {
		return (syntax.Line{Number: spec.expectFailure.line}).Errorf("## Expect Failure requires a ## Behavior or ## Tests document")
	}
	if spec.kind != "behavior" && len(spec.dependencies.implements) != 0 {
		item := spec.dependencies.implements[0]
		return (syntax.Line{Number: item.line}).Errorf("## Implements requires a ## Behavior document")
	}
	if spec.kind == "interface" && len(spec.sequences) != 0 {
		return (syntax.Line{Number: spec.sequences[0].line}).Errorf("interface sequences require an implementation")
	}
	if err := checkSpecSingleRunFuzz(spec); err != nil {
		return err
	}
	return checkSpecBehaviorStrength(spec)
}

func checkSpecBehaviorStrength(spec specification) error {
	if spec.kind != "behavior" {
		return nil
	}
	hasDiagram := len(spec.machines) > 0 || len(spec.sequences) > 0
	for _, fn := range spec.functions {
		if len(fn.workloads.machines) > 0 || len(fn.workloads.sequences) > 0 {
			hasDiagram = true
			break
		}
	}
	for _, fn := range spec.functions {
		if err := checkGoFunctionStrength(fn, hasDiagram); err != nil {
			return err
		}
	}
	return nil
}

func checkGoFunctionStrength(fn function, hasDiagram bool) error {
	if fn.uncheckedReason != "" {
		return nil
	}
	hasPost := hasPostconditions(fn.contracts)
	hasConcrete := len(fn.rows) > 0 || !fn.workloads.empty()
	if !hasPost && !hasConcrete && !hasDiagram {
		return (syntax.Line{Number: fn.line}).Errorf("Behavior export %q has no postcondition, executable check, or '- Unchecked: `<reason>`' justification", fn.name)
	}
	if fn.result == "bool" && !fn.withError && !hasPost && fn.workloads.empty() && !hasDiagram && len(fn.rows) > 0 {
		return checkGoBalancedBool(fn)
	}
	return nil
}

func checkGoBalancedBool(fn function) error {
	var seenTrue, seenFalse bool
	for _, row := range fn.rows {
		switch row.values[len(fn.params)] {
		case "true":
			seenTrue = true
		case "false":
			seenFalse = true
		}
	}
	if seenTrue && seenFalse {
		return nil
	}
	missing := "false"
	if !seenTrue {
		missing = "true"
	}
	return (syntax.Line{Number: fn.line}).Errorf("bool export %q verified by concrete examples only must cover both 'true' and 'false' outcomes (missing %q)", fn.name, missing)
}

func checkSpecSingleRunFuzz(spec specification) error {
	constants := make(map[string]string, len(spec.constants))
	for name, item := range spec.constants {
		constants[name] = item.raw
	}
	for _, fn := range spec.functions {
		for _, suite := range fn.workloads.fuzz {
			if err := syntax.CheckSingleRunFuzz(suite, constants); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *document) preamble() (specification, error) {
	d.skipBlank()
	if !titlePattern.MatchString(d.peek()) {
		return specification{}, d.errorf("expected a module title (# name)")
	}
	name := strings.TrimPrefix(d.peek(), "# ")
	d.next++
	description := d.readProse()
	policy, constants, err := d.policy()
	return specification{name: name, description: description, policy: policy, constants: constants}, err
}

func (d *document) functions(constants map[string]specConstant, overflow overflowMode, kind string) ([]function, error) {
	var functions []function
	seen := make(map[string]bool)
	d.skipBlank()
	for d.next < len(d.lines) && !strings.HasPrefix(d.peek(), "## ") {
		fn, err := d.signature()
		if err != nil {
			return nil, err
		}
		if seen[fn.name] {
			return nil, d.errorf("duplicate function %s", fn.name)
		}
		seen[fn.name] = true
		fn.constants, fn.overflow = constants, overflow
		if err := d.functionBody(&fn, kind); err != nil {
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

func (d *document) functionBody(fn *function, kind string) error {
	if kind == "tests" && (len(fn.params) != 0 || (fn.result != "bool" && fn.surface != "unit") || fn.withError) {
		return d.errorf("test function must take no arguments and return bool or unit")
	}
	d.next++
	fn.description = d.readProse()
	fn.parameterDocs = make(map[string]string)
	clauses, err := d.contracts(fn, kind)
	if err != nil {
		return err
	}
	fn.contracts = clauses
	if err := validateDraftContracts(*fn); err != nil {
		return err
	}
	if kind == "interface" {
		if strings.HasPrefix(d.peek(), "|") || strings.HasPrefix(d.peek(), "#### ") {
			return d.errorf("interface functions cannot declare executable examples")
		}
	} else if err := d.functionExamples(fn, kind == "tests"); err != nil {
		return err
	}
	return nil
}

func (d *document) signature() (function, error) {
	parts := signaturePattern.FindStringSubmatch(d.peek())
	if parts == nil || !validFunctionName(parts[1]) {
		return function{}, d.errorf("expected a supported function heading, got %q", d.peek())
	}
	result, withError := strings.CutSuffix(strings.TrimPrefix(parts[3], "("), ", error)")
	receiver, name := splitGoMethod(parts[1])
	fn := function{name: parts[1], receiver: receiver, method: name, line: d.next + 1, result: goType(result), surface: parts[3], withError: withError}
	if params := strings.TrimSpace(parts[2]); params != "" {
		var err error
		fn.params, err = parseParameters(params)
		if err != nil {
			return function{}, d.errorf("%v", err)
		}
	}
	if receiver != "" && (len(fn.params) == 0 || strings.TrimPrefix(fn.params[0].goType, "*") != receiver) {
		return function{}, d.errorf("method %s requires an explicit %s receiver as its first parameter", fn.name, receiver)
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
		mut := strings.HasPrefix(kind, "mut ")
		spelling := strings.TrimSpace(strings.TrimPrefix(kind, "mut "))
		if typ := goType(spelling); typ != "" && (!mut || namedGoType(typ)) {
			if mut {
				typ = "*" + typ
			}
			params = append(params, parameter{name: name, goType: typ, surface: kind, mut: mut})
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
	case "error", "string":
		return name
	case "bytes":
		return "[]byte"
	case "f64":
		return "float64"
	default:
		if namedGoType(name) {
			return name
		}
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
	if fn.surface != "unit" {
		names = append(names, "returns")
		types = append(types, fn.result)
	}
	if fn.withError {
		names = append(names, "error")
		types = append(types, "error")
	}
	return names, types
}

func (d *document) functionExamples(fn *function, test bool) error {
	names, types := tableColumns(*fn)
	if strings.HasPrefix(d.peek(), "|") {
		rows, err := d.table(*fn, names, types)
		if err != nil {
			return err
		}
		fn.rows = rows
	}
	d.skipBlank()
	for strings.HasPrefix(d.peek(), "#### ") {
		if strings.HasPrefix(d.peek(), "#### Case:") {
			row, err := d.scalarCase(*fn, names, types)
			if err != nil {
				return err
			}
			fn.rows = append(fn.rows, row)
		} else {
			body, err := d.subsection()
			if err != nil {
				return err
			}
			if err := fn.workloads.add(body, fn.name); err != nil {
				return err
			}
		}
		d.skipBlank()
	}
	if !test && fn.uncheckedReason == "" && len(fn.rows) == 0 && len(fn.contracts) == 0 && fn.workloads.empty() && strings.HasPrefix(d.peek(), "- ") {
		return d.errorf("expected a contract or an example for %s, got %q", fn.name, d.peek())
	}
	return nil
}

func exampleConstant(cell, ty string, constants map[string]specConstant) string {
	if value, ok := constants[cell]; ok {
		if ty == "string" || ty == "[]byte" {
			return value.raw
		}
		return value.normalized
	}
	return cell
}

func goLiteral(cell, typ string) (string, bool) {
	if name, mut := strings.CutPrefix(typ, "*"); mut {
		code, ok := recordLiteralCode(name, cell)
		return "&" + code, ok
	}
	if namedGoType(typ) {
		if syntax.IsIdentifier(cell) {
			return cell, true
		}
		return recordLiteralCode(typ, cell)
	}
	if typ == "float64" {
		value, ok := parseFloatLiteral(cell)
		return strconv.FormatFloat(value, 'g', -1, 64), ok
	}
	if typ == "[]byte" {
		value, ok := bytesValue(cell)
		return bytesGoLiteral(value), ok
	}
	if typ == "string" {
		value, ok := syntax.DecodeString(cell)
		return strconv.Quote(value), ok
	}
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
	value, err := syntax.ParseSigned(cell, bits)
	return strconv.FormatInt(value, 10), err == nil
}

func (d *document) peek() string {
	if d.next < len(d.lines) {
		return strings.TrimRight(d.lines[d.next], " \t")
	}
	return ""
}

func (d *document) skipBlank() {
	for d.next < len(d.lines) && d.peek() == "" {
		d.next++
	}
}

func (d *document) readProse() string {
	var prose []string
	d.skipBlank()
	for line := d.peek(); line != "" && !strings.ContainsRune("#|->*+`~< \t", rune(line[0])); line = d.peek() {
		prose = append(prose, line)
		d.next++
		d.skipBlank()
	}
	return strings.Join(prose, "\n")
}

func (d *document) errorf(format string, args ...any) error {
	return fmt.Errorf("line %d: %s", d.next+1, fmt.Sprintf(format, args...))
}

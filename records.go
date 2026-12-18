package storeypole

import (
	"fmt"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type recordField struct {
	nested *recordDefinition
	name   string
	kind   sort
	bits   int
	goType string
}

type recordDefinition struct {
	goType     *types.Named
	name       string
	fields     []recordField
	invariants []recordInvariant
}

type recordInvariant struct {
	name      string
	expr      string
	line      int
	path      string
	constants map[string]specConstant
}

func (r *recordDefinition) index(name string) int {
	if r == nil {
		return -1
	}
	return slices.IndexFunc(r.fields, func(f recordField) bool { return f.name == name })
}

func packageRecords(pkg *types.Package) map[string]*recordDefinition {
	records := make(map[string]*recordDefinition)
	cache := make(map[*types.Named]*recordDefinition)
	for _, name := range pkg.Scope().Names() {
		object, ok := pkg.Scope().Lookup(name).(*types.TypeName)
		if !ok {
			continue
		}
		if named, ok := types.Unalias(object.Type()).(*types.Named); ok {
			if model := describeRecord(named, cache); model != nil {
				records[name] = model
			}
		}
	}
	return records
}

func describeRecord(named *types.Named, cache map[*types.Named]*recordDefinition) *recordDefinition {
	if record, known := cache[named]; known {
		return record
	}
	cache[named] = nil
	data, ok := named.Underlying().(*types.Struct)
	if !ok || data.NumFields() == 0 || named.Obj().Pkg() == nil {
		return nil
	}
	record := &recordDefinition{goType: named, name: named.Obj().Name()}
	for field := range data.Fields() {
		model, valid := describeRecordField(field, cache)
		if !valid {
			return nil
		}
		record.fields = append(record.fields, model)
	}
	cache[named] = record
	return record
}

func describeRecordField(field *types.Var, cache map[*types.Named]*recordDefinition) (recordField, bool) {
	kind, bits := scalarType(field.Type())
	model := recordField{name: field.Name(), kind: kind, bits: bits, goType: recordFieldType(kind, bits)}
	if kind == recordSort {
		if named, ok := types.Unalias(field.Type()).(*types.Named); ok {
			model.nested = describeRecord(named, cache)
			if model.nested != nil {
				model.goType = model.nested.name
			}
		}
	}
	return model, model.goType != "" && field.Name() != "_"
}

func recordFieldType(kind sort, bits int) string {
	switch kind {
	case integer:
		if bits == 32 {
			return "int32"
		}
		if bits == 64 {
			return "int64"
		}
	case boolean:
		return "bool"
	case floating:
		return "float64"
	case textSort:
		return "string"
	}
	return ""
}

func (d *document) recordInvariants(spec *specification) error {
	if len(spec.invariants) != 0 {
		return d.errorf("duplicate Invariants section")
	}
	body, err := d.subsection()
	if err != nil {
		return err
	}
	var model syntax.DocumentAST
	if err := syntax.ReadDirectives(&model, body, "invariants"); err != nil {
		return err
	}
	if len(model.Invariants) == 0 {
		return body.Heading.Errorf("expected at least one structural invariant")
	}
	for _, raw := range model.Invariants {
		item := raw.(map[string]any)
		spec.invariants = append(spec.invariants, recordInvariant{name: item["type_name"].(string), expr: item["expression"].(string), line: item["line"].(int)})
	}
	return nil
}

func checkInvariants(records map[string]*recordDefinition, files []specFile) *Diagnostic {
	for _, file := range files {
		for _, annotation := range file.spec.invariants {
			record := records[annotation.name]
			if record == nil {
				return &Diagnostic{Stage: "check", Spec: display(file.path), Line: annotation.line,
					Message: fmt.Sprintf("invariant requires a declared nonempty supported struct, got %s", annotation.name)}
			}
			annotation.path, annotation.constants = file.path, file.spec.constants
			if _, err := annotation.compile(record.input("field")); err != nil {
				return &Diagnostic{Stage: "check", Spec: display(file.path), Line: annotation.line, Message: err.Error()}
			}
			record.invariants = append(record.invariants, annotation)
		}
	}
	return nil
}

func (invariant recordInvariant) compile(value term) (string, error) {
	names := contractNames(function{constants: invariant.constants}, nil)
	for i, field := range value.record.fields {
		names[field.name] = value.fields[i]
	}
	claim, err := (contractScope{names: names, overflow: checkedOverflow}).predicate(invariant.expr)
	if err != nil {
		return "", fmt.Errorf("invariant on %s: %w", invariant.name, err)
	}
	return conjunction(claim.safe, claim.claim), nil
}

func (record *recordDefinition) input(prefix string) term {
	value := term{sort: recordSort, record: record}
	for i, field := range record.fields {
		name := prefix + "f" + strconv.Itoa(i)
		item := term{code: name, sort: field.kind, bits: field.bits}
		if field.nested != nil {
			item = field.nested.input(name)
		}
		value.fields = append(value.fields, item)
	}
	return value
}

func recordConditions(value term) ([]string, error) {
	if value.record == nil {
		return nil, nil
	}
	conditions := make([]string, 0, len(value.record.invariants))
	for _, invariant := range value.record.invariants {
		claim, err := invariant.compile(value)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, claim)
	}
	for _, nested := range value.fields {
		inherited, err := recordConditions(nested)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, inherited...)
	}
	return conditions, nil
}

func recordLiteralCode(typ, text string) (string, bool) {
	node, err := syntax.ParseExpr(text)
	if err != nil || (node.Op != "record" && node.Op != "call") || (node.Text != "" && node.Text != typ) {
		return "", false
	}
	if node.Text == "" {
		node.Text = typ
	}
	return buildRecordLiteral(node)
}

func buildRecordLiteral(node *syntax.Expr) (string, bool) {
	var parts []string
	for _, arg := range node.Args {
		prefix := ""
		if arg.Op == "field" {
			prefix, arg = arg.Text+": ", arg.Args[0]
		}
		code, ok := scalarLiteralCode(arg)
		if !ok {
			return "", false
		}
		parts = append(parts, prefix+code)
	}
	return node.Text + "{" + strings.Join(parts, ", ") + "}", true
}

func scalarLiteralCode(node *syntax.Expr) (string, bool) {
	switch node.Op {
	case "name":
		return node.Text, tokenLiteralName(node.Text)
	case "literal":
		if text, ok := syntax.DecodeString(node.Text); ok {
			return strconv.Quote(text), true
		}
		if number, ok := syntax.ParseInteger(node.Text); ok {
			return number.String(), true
		}
		if number, ok := parseFloatLiteral(node.Text); ok {
			return strconv.FormatFloat(number, 'g', -1, 64), true
		}
	case "record", "call":
		return buildRecordLiteral(node)
	case "-":
		if len(node.Args) == 1 {
			value, ok := scalarLiteralCode(node.Args[0])
			return "-" + value, ok
		}
	}
	return "", false
}

func tokenLiteralName(name string) bool {
	return name == "true" || name == "false" || namedGoType(name)
}

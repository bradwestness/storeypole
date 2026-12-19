package storeypole

import (
	"fmt"
	"go/types"
	"slices"

	"github.com/bradwestness/storeypole/internal/syntax"
	"golang.org/x/tools/go/ssa"
)

type concreteRecord struct {
	model  *recordDefinition
	fields []concreteValue
}

type concreteRecordAddress struct {
	record  *concreteRecord
	indices []int
}

type concreteErrorPointer struct {
	nonNil bool
}

type concreteErrorValue struct{}

type concreteErrorField struct{}

func initialRecord(model *recordDefinition) concreteRecord {
	record := concreteRecord{model: model}
	for _, field := range model.fields {
		var value concreteValue
		switch field.kind {
		case recordSort:
			value = concreteValue{data: initialRecord(field.nested)}
		case boolean:
			value = concreteBool(false)
		case textSort:
			value = concreteValue{data: ""}
		case bytesSort:
			value = concreteValue{data: []byte(nil)}
		case floating:
			value = concreteValue{data: float64(0)}
		default:
			value = concreteInt(0, field.bits)
			value.enum = field.enum
		}
		record.fields = append(record.fields, value)
	}
	return record
}

func (r concreteRecord) field(index int) (concreteValue, error) {
	if index < 0 || index >= len(r.fields) {
		return concreteValue{}, fmt.Errorf("unknown Go record field")
	}
	return r.fields[index], nil
}

func (r concreteRecord) equal(other concreteValue) bool {
	record, ok := other.data.(concreteRecord)
	if !ok || record.model != r.model {
		return false
	}
	return callsMatch(r.fields, record.fields)
}

func (r concreteRecord) report() map[string]any {
	report := make(map[string]any, len(r.fields))
	for i, field := range r.model.fields {
		report[field.name] = r.fields[i].report()
	}
	return report
}

func (r concreteRecord) invariants() error {
	if err := r.checkEnumFields(); err != nil {
		return err
	}
	for _, invariant := range r.model.invariants {
		if err := r.checkInvariant(invariant); err != nil {
			return err
		}
	}
	for _, value := range r.fields {
		if nested, ok := value.data.(concreteRecord); ok {
			if err := nested.invariants(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r concreteRecord) checkEnumFields() error {
	for i, field := range r.model.fields {
		if field.enum == nil {
			continue
		}
		n, ok := concreteInt64(r.fields[i])
		if !ok || field.enum.nameOf(n) == "" {
			return fmt.Errorf("%s.%s must be a declared member of %s", r.model.name, field.name, field.enum.name)
		}
	}
	return nil
}

func (r concreteRecord) checkInvariant(invariant recordInvariant) error {
	names, err := executableNames(entry{function: function{constants: invariant.constants, enums: invariant.enums}})
	if err != nil {
		return err
	}
	for i, field := range r.model.fields {
		names[field.name] = r.fields[i]
	}
	node, err := syntax.ParseExpr(invariant.expr)
	if err != nil {
		return err
	}
	valid, err := (concreteScope{names: names, overflow: invariant.overflow}).boolean(node)
	if err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("%s violates invariant %q", r.model.name, invariant.expr)
	}
	return nil
}

func (s concreteScope) recordLiteral(name string, args []*syntax.Expr) (concreteValue, error) {
	model := s.records[name]
	if model == nil {
		return concreteValue{}, fmt.Errorf("unknown Go record %s", name)
	}
	record := initialRecord(model)
	assigned := make(map[int]bool)
	for i, source := range args {
		index := i
		if source.Op == "field" {
			index, source = model.index(source.Text), source.Args[0]
		}
		if index < 0 || index >= len(model.fields) || assigned[index] {
			return concreteValue{}, fmt.Errorf("unknown, duplicate or extra field in %s", name)
		}
		value, err := s.value(source)
		if err != nil {
			return concreteValue{}, err
		}
		value, err = concreteRecordFieldValue(value, model.fields[index])
		if err != nil {
			return concreteValue{}, err
		}
		record.fields[index], assigned[index] = value, true
	}
	return concreteValue{data: record}, nil
}

func concreteRecordFieldValue(value concreteValue, field recordField) (concreteValue, error) {
	if field.nested != nil {
		if record, ok := value.data.(concreteRecord); !ok || record.model != field.nested {
			return concreteValue{}, fmt.Errorf("expected nested Go record %s", field.nested.name)
		}
		return value, nil
	}
	if field.enum != nil {
		n, ok := concreteInt64(value)
		if !ok || field.enum.nameOf(n) == "" {
			return concreteValue{}, fmt.Errorf("expected an enumerated member of %s", field.enum.name)
		}
		typed := concreteInt(n, field.enum.bits)
		typed.enum = field.enum
		return typed, nil
	}
	return concreteAsType(value, field.goType)
}

func (r *concreteRun) allocRecord(node *ssa.Alloc) (concreteValue, error) {
	if isPointerError(node.Type()) {
		return concreteValue{data: concreteErrorPointer{nonNil: true}}, nil
	}
	if isWaitGroupPointer(node.Type()) {
		return concreteValue{data: &concreteWaitGroup{}}, nil
	}
	pointer, ok := node.Type().Underlying().(*types.Pointer)
	if !ok {
		return concreteValue{}, fmt.Errorf("unsupported Go record allocation")
	}
	record := recordForType(r.entries, pointer.Elem())
	if record == nil {
		if !node.Heap && implementsError(pointer.Elem()) {
			return concreteValue{data: concreteErrorValue{}}, nil
		}
		return concreteValue{}, fmt.Errorf("unsupported Go record type %s", pointer.Elem())
	}
	data := initialRecord(record)
	return concreteValue{data: concreteRecordAddress{record: &data}}, nil
}

func (f concreteFrame) storeRecord(node *ssa.Store) error {
	value, err := f.value(node.Val)
	if err != nil {
		return err
	}
	destination, err := f.value(node.Addr)
	if err != nil {
		return err
	}
	if _, ok := destination.data.(concreteErrorField); ok {
		return nil
	}
	pointer, ok := destination.data.(concreteRecordAddress)
	if !ok {
		return fmt.Errorf("unsupported Go memory write")
	}
	written, err := concreteRecordSet(concreteValue{data: *pointer.record}, pointer.indices, value)
	if err != nil {
		return err
	}
	record, ok := written.data.(concreteRecord)
	if !ok {
		return fmt.Errorf("expected a record for whole-record assignment")
	}
	*pointer.record = record
	return nil
}

func concreteRecordSet(base concreteValue, indices []int, value concreteValue) (concreteValue, error) {
	if len(indices) == 0 {
		if value.enum == nil {
			value.enum = base.enum
		}
		return value, nil
	}
	record, ok := base.data.(concreteRecord)
	if !ok || indices[0] >= len(record.fields) {
		return concreteValue{}, fmt.Errorf("unsupported nested record field write")
	}
	record.fields = slices.Clone(record.fields)
	index := indices[0]
	member, err := concreteRecordSet(record.fields[index], indices[1:], value)
	if err != nil {
		return concreteValue{}, err
	}
	record.fields[index] = member
	return concreteValue{data: record}, nil
}

func (f concreteFrame) recordField(value ssa.Value, index int, address bool) (concreteValue, error) {
	source, err := f.value(value)
	if err != nil {
		return concreteValue{}, err
	}
	if member := hostField(value, index); address && member != "" {
		if response, ok := source.data.(concreteHTTPResponse); ok {
			field := concreteValue{data: response.body}
			if member == "StatusCode" {
				field = concreteInt(response.status, 64)
			}
			return concreteValue{data: concreteBytePointer{value: field}}, nil
		}
		return concreteValue{}, fmt.Errorf("HTTP response is nil")
	}
	if address {
		switch pointer := source.data.(type) {
		case concreteErrorPointer, concreteErrorValue:
			return concreteValue{data: concreteErrorField{}}, nil
		case concreteRecordAddress:
			indices := append(slices.Clone(pointer.indices), index)
			return concreteValue{data: concreteRecordAddress{record: pointer.record, indices: indices}}, nil
		}
	} else if record, ok := source.data.(concreteRecord); ok {
		return record.field(index)
	}
	return concreteValue{}, fmt.Errorf("unsupported Go record access")
}

func (a concreteRecordAddress) read() (concreteValue, error) {
	value := concreteValue{data: *a.record}
	for _, index := range a.indices {
		record, ok := value.data.(concreteRecord)
		if !ok {
			return concreteValue{}, fmt.Errorf("unsupported nested record address")
		}
		var err error
		value, err = record.field(index)
		if err != nil {
			return concreteValue{}, err
		}
	}
	return value, nil
}

func checkConcreteInvariants(args, returns []concreteValue) error {
	for _, value := range args {
		pointer, ok := value.data.(concreteRecordAddress)
		if !ok {
			continue
		}
		value, err := pointer.read()
		if err != nil {
			return err
		}
		if err := value.checkRecordInvariant(); err != nil {
			return err
		}
	}
	if len(returns) == 2 {
		if _, failed := returns[1].data.(concreteError); failed {
			return nil
		}
	}
	for _, value := range returns {
		if err := value.checkRecordInvariant(); err != nil {
			return err
		}
	}
	return nil
}

func (value concreteValue) checkRecordInvariant() error {
	if record, ok := value.data.(concreteRecord); ok {
		return record.invariants()
	}
	return nil
}

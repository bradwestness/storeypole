package storeypole

import (
	"cmp"
	"fmt"
	"go/types"
	"maps"
	"slices"

	"golang.org/x/tools/go/ssa"
)

type localRecordAddress struct {
	allocation ssa.Value
	indices    []int
}

func recordForType(entries map[*ssa.Function]entry, ty types.Type) *recordDefinition {
	named, ok := types.Unalias(ty).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return nil
	}
	for _, e := range entries {
		record := e.records[named.Obj().Name()]
		if record != nil && sameNamedType(record.goType, named) {
			return record
		}
	}
	return nil
}

func (l *lowering) recordAllocation(f frame, node *ssa.Alloc) (term, error) {
	if isPointerError(node.Type()) {
		return term{code: "true", sort: errorPointer}, nil
	}
	if isWaitGroupPointer(node.Type()) {
		f.memory[node] = term{code: "0", sort: integer}
		return term{code: "true", sort: waitGroupHandle, address: &localRecordAddress{allocation: node}}, nil
	}
	pointer, ok := node.Type().Underlying().(*types.Pointer)
	if !ok {
		return term{}, fmt.Errorf("expected a Go record pointer")
	}
	record := recordForType(l.entries, pointer.Elem())
	if record == nil {
		if !node.Heap && implementsError(pointer.Elem()) {
			return term{code: "true", sort: errorValuePointer}, nil
		}
		return term{}, fmt.Errorf("unsupported local allocation of %s", pointer.Elem())
	}
	f.memory[node] = zeroSymbolicRecord(record)
	return term{sort: localPointer, address: &localRecordAddress{allocation: node}}, nil
}

func (f frame) fieldAddress(value ssa.Value, index int) (term, error) {
	pointer, err := f.value(value)
	if err == nil && (pointer.sort == errorPointer || pointer.sort == errorValuePointer) {
		return term{sort: errorFieldPointer}, nil
	}
	if err != nil || pointer.address == nil {
		return term{}, fmt.Errorf("unsupported record field address")
	}
	record, err := f.dereference(pointer.address)
	if err != nil || index >= len(record.fields) {
		return term{}, fmt.Errorf("unsupported record field address")
	}
	indices := append(slices.Clone(pointer.address.indices), index)
	return term{sort: localPointer, address: &localRecordAddress{allocation: pointer.address.allocation, indices: indices}}, nil
}

func (f frame) dereference(address *localRecordAddress) (term, error) {
	record, known := f.memory[address.allocation]
	if !known {
		return term{}, fmt.Errorf("record address is outside the current frame")
	}
	return symbolicFieldAt(record, address.indices)
}

func symbolicFieldAt(value term, indices []int) (term, error) {
	for _, index := range indices {
		if index >= len(value.fields) {
			return term{}, fmt.Errorf("unsupported nested record field address")
		}
		value = value.fields[index]
	}
	return value, nil
}

func (f frame) store(node *ssa.Store) error {
	target, err := f.value(node.Addr)
	if err == nil && target.sort == errorFieldPointer {
		_, err = f.value(node.Val)
		return err
	}
	if err != nil || target.address == nil {
		return fmt.Errorf("unsupported memory write")
	}
	address := target.address
	value, err := f.value(node.Val)
	if err != nil {
		return err
	}
	record := f.memory[address.allocation]
	f.memory[address.allocation] = symbolicFieldSet(record, address.indices, value)
	return nil
}

func symbolicFieldSet(record term, indices []int, value term) term {
	if len(indices) == 0 {
		if value.enum == nil {
			value.enum = record.enum
		}
		return value
	}
	record.fields = slices.Clone(record.fields)
	index := indices[0]
	record.fields[index] = symbolicFieldSet(record.fields[index], indices[1:], value)
	return record
}

func (f frame) field(value ssa.Value, index int) (term, error) {
	shape, err := f.value(value)
	if err != nil {
		return term{}, err
	}
	if shape.record == nil || index >= len(shape.fields) {
		return term{}, fmt.Errorf("unsupported Go record field access")
	}
	return shape.fields[index], nil
}

func (l *lowering) mergeValue(condition string, yes, no term) term {
	if yes.record == nil {
		return l.define(term{code: app("ite", condition, yes.code, no.code), sort: yes.sort, bits: yes.bits, enum: yes.enum})
	}
	value := term{sort: recordSort, record: yes.record}
	for i, field := range yes.fields {
		value.fields = append(value.fields, l.mergeValue(condition, field, no.fields[i]))
	}
	return value
}

func zeroSymbolicRecord(record *recordDefinition) term {
	fields := make([]term, 0, len(record.fields))
	for _, field := range record.fields {
		code := "0"
		switch field.kind {
		case boolean:
			code = "false"
		case textSort, bytesSort:
			code = smtBytes("")
		case floating:
			code = fpCode(0)
		}
		value := term{code: code, sort: field.kind, bits: field.bits, enum: field.enum}
		if field.nested != nil {
			value = zeroSymbolicRecord(field.nested)
		}
		fields = append(fields, value)
	}
	return term{sort: recordSort, record: record, fields: fields}
}

func currentParameterValues(e entry, memory map[ssa.Value]term) map[string]term {
	result := make(map[string]term)
	for i, param := range e.params {
		if param.mut {
			result[param.name] = memory[e.impl.Params[i]]
		}
	}
	return result
}

func dereferenceArguments(f frame, args []term) ([]term, error) {
	values := slices.Clone(args)
	for i, value := range args {
		if value.address != nil && value.sort == localPointer {
			record, err := f.dereference(value.address)
			if err != nil {
				return nil, err
			}
			values[i] = record
		}
	}
	return values, nil
}

func (l *lowering) checkMutableRecords(fn *ssa.Function, args []term, results []returned) error {
	for _, arg := range args {
		if arg.address == nil || arg.sort != localPointer {
			continue
		}
		for _, out := range results {
			value, err := symbolicFieldAt(out.memory[arg.address.allocation], arg.address.indices)
			if err != nil {
				return err
			}
			conditions, err := recordConditions(value)
			if err != nil {
				return err
			}
			for _, condition := range conditions {
				l.require(out.path, condition, fn.Pos(), "mutated record must satisfy the structural invariant of "+value.record.name)
			}
		}
	}
	return nil
}

func (l *lowering) mergeMemory(memory map[ssa.Value]term, results []returned) {
	keys := slices.SortedFunc(maps.Keys(memory), func(a, b ssa.Value) int {
		if order := cmp.Compare(a.Pos(), b.Pos()); order != 0 {
			return order
		}
		return cmp.Compare(a.Name(), b.Name())
	})
	for _, key := range keys {
		value := results[len(results)-1].memory[key]
		for i := len(results) - 2; i >= 0; i-- {
			other := results[i].memory[key]
			// A pointer the callee never wrote still has exactly the
			// same fields on all paths.
			if !sameRecordTerms(other, value) {
				value = l.mergeValue(results[i].path, other, value)
			}
		}
		memory[key] = value
	}
}

func sameRecordTerms(a, b term) bool {
	if a.record == nil && b.record == nil {
		return a.code == b.code && a.sort == b.sort
	}
	return a.record == b.record && slices.EqualFunc(a.fields, b.fields, sameRecordTerms)
}

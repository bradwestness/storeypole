package storeypole

import (
	"fmt"
	"go/token"
	"strings"
)

// contractCall models a cross-package verified call modularly using only the
// imported specification's preconditions, postconditions, and invariants.
func (l *lowering) contractCall(f frame, spec entry, args, values []term, path string, pos token.Pos) ([]term, error) {
	if spec.impl != nil {
		if err := l.callConditions(spec.impl, values, path, pos); err != nil {
			return nil, err
		}
	} else if err := l.specCallConditions(spec, values, path, pos); err != nil {
		return nil, err
	}
	if spec.maxInstructions > 0 {
		l.steps += spec.maxInstructions
	}
	guard, err := contractCallGuard(spec, values, path, &l.smtAux)
	if err != nil {
		return nil, err
	}
	postMut, err := l.freshMutParameters(f, spec, args, guard)
	if err != nil {
		return nil, err
	}
	results, err := l.freshCallResults(spec, guard)
	if err != nil {
		return nil, err
	}
	scope := contractScope{names: contractNames(spec.function, values), current: postMut, overflow: spec.overflow, aux: &l.smtAux}
	for _, clause := range spec.contracts {
		if clause.given {
			continue
		}
		claim, err := compileContract(clause, scope, results)
		if err != nil {
			return nil, err
		}
		l.environment = append(l.environment, implication(guard, claim))
	}
	return results, nil
}

func contractCallGuard(spec entry, values []term, path string, aux *smtAux) (string, error) {
	givens, err := preconditionsWithAux(spec, values, aux)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(givens)+1)
	parts = append(parts, path)
	for _, given := range givens {
		parts = append(parts, conjunction(given.safe, given.claim))
	}
	return conjunction(parts...), nil
}

func (l *lowering) freshMutParameters(f frame, spec entry, args []term, guard string) (map[string]term, error) {
	postMut := make(map[string]term)
	for i, param := range spec.params {
		if !param.mut {
			continue
		}
		addr := args[i].address
		if addr == nil {
			return nil, fmt.Errorf("expected mutable record address for %s", param.name)
		}
		record := spec.records[strings.TrimPrefix(param.goType, "*")]
		fresh := l.freeRecord(record)
		claims, err := recordConditions(fresh)
		if err != nil {
			return nil, err
		}
		for _, claim := range claims {
			l.environment = append(l.environment, implication(guard, claim))
		}
		f.memory[addr.allocation] = symbolicFieldSet(f.memory[addr.allocation], addr.indices, fresh)
		postMut[param.name] = fresh
	}
	return postMut, nil
}

func (l *lowering) freshCallResults(spec entry, guard string) ([]term, error) {
	types := spec.resultTypes()
	results := make([]term, 0, len(types))
	for _, ty := range types {
		results = append(results, l.freeSpecValue(spec, ty))
	}
	retPath := recordReturnPath(returned{path: guard, values: results})
	for _, value := range results {
		if value.enum != nil {
			l.environment = append(l.environment, implication(guard, value.enum.domain(value.code)))
		}
		claims, err := recordConditions(value)
		if err != nil {
			return nil, err
		}
		for _, claim := range claims {
			l.environment = append(l.environment, implication(retPath, claim))
		}
	}
	return results, nil
}

func (l *lowering) freeSpecValue(spec entry, ty string) term {
	if record := spec.records[ty]; record != nil {
		return l.freeRecord(record)
	}
	if enum := spec.enums[ty]; enum != nil {
		value := l.freeValue(integer, enum.bits)
		value.enum = enum
		return value
	}
	base := specTerm(ty, "")
	return l.freeScalar(base.sort, base.bits, nil)
}

func (l *lowering) freeRecord(record *recordDefinition) term {
	value := term{sort: recordSort, record: record}
	for _, field := range record.fields {
		if field.nested != nil {
			value.fields = append(value.fields, l.freeRecord(field.nested))
			continue
		}
		value.fields = append(value.fields, l.freeScalar(field.kind, field.bits, field.enum))
	}
	return value
}

func (l *lowering) freeScalar(kind sort, bits int, enum *enumDefinition) term {
	value := l.freeValue(kind, bits)
	value.enum = enum
	if enum != nil {
		l.environment = append(l.environment, enum.domain(value.code))
	} else if isByteSequence(kind) {
		l.environment = append(l.environment, stringDomain(value.code))
	} else if kind == integer && bits > 0 {
		l.environment = append(l.environment, bounded(value.code, bits))
	}
	return value
}

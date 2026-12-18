package storeypole

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"golang.org/x/tools/go/ssa"
)

type aliasPlan struct {
	selector string
	patterns [][]int
}

func mutableAliases(fn function) ([][]int, error) {
	variants := [][]int{{}}
	for i, param := range fn.params {
		var next [][]int
		for _, pattern := range variants {
			next = append(next, append(slices.Clone(pattern), i))
			if param.mut {
				for j, representative := range pattern {
					if representative == j && fn.params[j].mut && fn.params[j].goType == param.goType {
						next = append(next, append(slices.Clone(pattern), j))
					}
				}
			}
		}
		if len(next) > 128 {
			return nil, fmt.Errorf("mutable parameter alias space exceeds the symbolic execution budget")
		}
		variants = next
	}
	return variants, nil
}

func verificationPaths(e entry, input []term, l *lowering) ([]returned, aliasPlan, error) {
	patterns, err := mutableAliases(e.function)
	if err != nil {
		return nil, aliasPlan{}, err
	}
	plan := aliasPlan{patterns: patterns}
	if len(patterns) > 1 {
		plan.selector = l.freeValue(integer, 0).code
		valid := conjunction(app(">=", plan.selector, "0"), app("<", plan.selector, strconv.Itoa(len(patterns))))
		l.environment = append(l.environment, valid)
	}
	var paths []returned
	for i, pattern := range patterns {
		guard := "true"
		if plan.selector != "" {
			guard = app("=", plan.selector, strconv.Itoa(i))
		}
		args, memory := symbolicAliasArguments(e, input, pattern, guard, l)
		results, err := l.function(e.impl, args, guard, memory)
		if err != nil {
			return nil, plan, err
		}
		for _, item := range results {
			item.memory = exposedAliasMemory(e, item.memory, pattern)
			paths = append(paths, item)
		}
	}
	return paths, plan, nil
}

func symbolicAliasArguments(e entry, input []term, pattern []int, path string, l *lowering) ([]term, map[ssa.Value]term) {
	args := slices.Clone(input)
	memory := make(map[ssa.Value]term)
	for i, param := range e.params {
		if !param.mut {
			continue
		}
		leader := pattern[i]
		key := e.impl.Params[leader]
		if leader == i {
			memory[key] = input[i]
		} else {
			invariant := sameSymbolicRecord(input[leader], input[i])
			l.environment = append(l.environment, implication(path, invariant))
		}
		args[i] = term{sort: localPointer, address: &localRecordAddress{allocation: key}}
	}
	return args, memory
}

func exposedAliasMemory(e entry, memory map[ssa.Value]term, pattern []int) map[ssa.Value]term {
	state := maps.Clone(memory)
	for i, leader := range pattern {
		if i != leader {
			state[e.impl.Params[i]] = memory[e.impl.Params[leader]]
		}
	}
	return state
}

func sameSymbolicRecord(left, right term) string {
	if left.record == nil {
		return app("=", left.code, right.code)
	}
	fields := make([]string, 0, len(left.fields))
	for i, field := range left.fields {
		fields = append(fields, sameSymbolicRecord(field, right.fields[i]))
	}
	return conjunction(fields...)
}

func (plan aliasPlan) witness(names []symbol) []symbol {
	if plan.selector == "" {
		return names
	}
	return append(slices.Clone(names), symbol{name: plan.selector, sort: integer})
}

func (plan aliasPlan) aliases(values map[string]any, params []parameter) map[string]string {
	index, ok := values[plan.selector].(int64)
	if !ok || index < 0 || index >= int64(len(plan.patterns)) {
		return nil
	}
	aliases := make(map[string]string)
	for i, representative := range plan.patterns[index] {
		if i != representative {
			aliases[params[i].name] = params[representative].name
		}
	}
	return aliases
}

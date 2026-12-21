package storeypole

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

func (v executableVerifier) example(e entry, row example) *Diagnostic {
	seed := uint64(0)
	if row.seed != nil {
		seed = *row.seed
	}
	args, expected, err := concreteExample(e, row)
	if err != nil {
		return executableFailure(e, "scenario", "example", row.line, seed, nil, nil, nil, err.Error())
	}
	host := newVirtualHost(seed)
	if row.stdin != nil {
		host.stdin = *row.stdin
	}
	scope := v.scope(e, host, nil)
	call, runErr := scope.run.invoke(e, args)
	got, want := invocationValue(call).report(), resultValues(expected)
	outputOK := callsMatch(call.output, expected)
	stdoutOK := row.stdout == nil || call.stdout == *row.stdout
	stderrOK := row.stderr == nil || call.stderr == *row.stderr
	if runErr == nil && outputOK && stdoutOK && stderrOK {
		return nil
	}
	message := fmt.Sprintf("example cannot safely produce %v", want)
	if runErr != nil {
		message += ": " + runErr.Error()
	}
	if row.stdout != nil || row.stderr != nil {
		wantMap := map[string]any{"returns": want}
		gotMap := map[string]any{"returns": got}
		if row.stdout != nil {
			wantMap["stdout"], gotMap["stdout"] = reportString(*row.stdout), reportString(call.stdout)
		}
		if row.stderr != nil {
			wantMap["stderr"], gotMap["stderr"] = reportString(*row.stderr), reportString(call.stderr)
		}
		want, got = wantMap, gotMap
	}
	return executableFailure(e, "scenario", "example", row.line, seed, call.inputs, want, got, message)
}

func concreteExample(e entry, row example) ([]concreteValue, []concreteValue, error) {
	_, types := tableColumns(e.function)
	values := make([]concreteValue, 0, len(types))
	for i, ty := range types {
		value, err := e.exampleLiteral(ty, row.values[i], row.raw[i])
		if err != nil {
			return nil, nil, err
		}
		values = append(values, value)
	}
	return values[:len(e.params)], values[len(e.params):], nil
}

func resultValues(values []concreteValue) any {
	return invocationValue(invocation{output: values}).report()
}

func callsMatch(actual, expected []concreteValue) bool {
	if len(actual) != len(expected) {
		return false
	}
	for i, value := range actual {
		if _, nonNil := expected[i].data.(concreteError); nonNil {
			if _, present := value.data.(concreteError); !present {
				return false
			}
		} else if !concreteEqual(value, expected[i]) {
			return false
		}
	}
	return true
}

func (e entry) exampleLiteral(ty, text, raw string) (concreteValue, error) {
	if e.records[strings.TrimPrefix(ty, "*")] != nil {
		source := raw
		if source == "" {
			source = strings.TrimPrefix(text, "&")
		}
		expr, err := syntax.ParseExpr(source)
		if err != nil {
			return concreteValue{}, err
		}
		names, err := executableNames(e)
		if err != nil {
			return concreteValue{}, err
		}
		return (concreteScope{records: e.records, names: names}).value(expr)
	}
	switch ty {
	case "string":
		value, err := strconv.Unquote(text)
		return concreteValue{data: value}, err
	case "[]byte":
		return concreteValue{data: []byte(decodeBytesGoLiteral(text))}, nil
	case "float64":
		value, err := strconv.ParseFloat(text, 64)
		return concreteValue{data: value}, err
	default:
		if member, ok := e.enums[ty].member(text); ok {
			return concreteInt(member.value, e.enums[ty].bits), nil
		}
		return (concreteScope{}).atom(text)
	}
}

func (r *concreteRun) requirePreconditions(target entry, args []concreteValue) error {
	bindings, err := executableNames(target)
	if err != nil {
		return err
	}
	for i, param := range target.params {
		value, err := concreteArgument(target, args[i], param.goType)
		if err != nil {
			return err
		}
		if address, ok := value.data.(concreteRecordAddress); ok {
			value, err = address.read()
			if err != nil {
				return err
			}
		}
		bindings[param.name] = value
	}
	scope := concreteScope{run: r, names: bindings, records: target.records, overflow: target.overflow}
	for _, clause := range target.contracts {
		if !clause.given {
			continue
		}
		expr, err := syntax.ParseExpr(clause.expr)
		if err != nil {
			return err
		}
		result, err := scope.boolean(expr)
		if err != nil || !result {
			return fmt.Errorf("call must satisfy the preconditions of %s", target.name)
		}
	}
	return nil
}

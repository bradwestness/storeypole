package storeypole

import (
	"fmt"
	"maps"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type fuzzBounds struct {
	low  int64
	high int64
}

type fuzzGenerator struct {
	name   string
	kind   string
	length fuzzBounds
	values fuzzBounds
}

func fuzzGenerators(suite syntax.Fuzz, constants map[string]concreteValue) ([]fuzzGenerator, error) {
	result := make([]fuzzGenerator, 0, len(suite.Generators))
	for _, name := range slices.Sorted(maps.Keys(suite.Generators)) {
		kind, tail, _ := strings.Cut(suite.Generators[name], "(")
		kind = strings.TrimSpace(kind)
		ranges := syntax.CommaList(strings.TrimSuffix(tail, ")"))
		bounds, err := resolveFuzzBounds(ranges[0], constants)
		if err != nil {
			return nil, fmt.Errorf("generator %s: %w", name, err)
		}
		generator := fuzzGenerator{name: name, kind: kind, length: bounds}
		if kind == "buf" {
			generator.values, err = resolveFuzzBounds(ranges[1], constants)
			if err != nil {
				return nil, fmt.Errorf("generator %s: %w", name, err)
			}
		}
		if kind != "int" && (bounds.low < 0 || bounds.high > 65536) {
			return nil, fmt.Errorf("generator %s needs a length within the executable limit 0..=65536", name)
		}
		result = append(result, generator)
	}
	return result, nil
}

func resolveFuzzBounds(source string, names map[string]concreteValue) (fuzzBounds, error) {
	low, high, _ := strings.Cut(source, "..=")
	resolve := func(text string) (int64, error) {
		text = strings.TrimSpace(text)
		if value, known := names[text]; known {
			if n, ok := value.data.(*big.Int); ok && n.IsInt64() {
				return n.Int64(), nil
			}
			return 0, fmt.Errorf("bound %q must be a signed 64-bit integer", text)
		}
		return syntax.ParseSigned(text, 64)
	}
	a, err := resolve(low)
	if err != nil {
		return fuzzBounds{}, err
	}
	b, err := resolve(high)
	if err != nil {
		return fuzzBounds{}, err
	}
	if a > b {
		return fuzzBounds{}, fmt.Errorf("range %s has reversed bounds", source)
	}
	return fuzzBounds{low: a, high: b}, nil
}

func (b fuzzBounds) sample(rng *rand.Rand, endpoint int) int64 {
	switch endpoint {
	case -1:
		return b.low
	case 1:
		return b.high
	}
	width := uint64(b.high) - uint64(b.low) + 1
	if width == 0 {
		return int64(rng.Uint64())
	}
	return int64(uint64(b.low) + rng.Uint64N(width))
}

func (g fuzzGenerator) sample(rng *rand.Rand, endpoint int) concreteValue {
	n := g.length.sample(rng, endpoint)
	switch g.kind {
	case "int":
		return concreteInt(n, 64)
	case "buf":
		items := make([]concreteValue, int(n))
		for i := range items {
			items[i] = concreteInt(g.values.sample(rng, endpoint), 64)
		}
		return concreteValue{data: items}
	default:
		data := make([]byte, int(n))
		maximum := int64(255)
		if g.kind == "ascii" {
			maximum = 127
		}
		for i := range data {
			data[i] = byte((fuzzBounds{high: maximum}).sample(rng, endpoint))
		}
		if g.kind == "ascii" {
			return concreteValue{data: string(data)}
		}
		return concreteValue{data: data}
	}
}

func (v executableVerifier) fuzz(e entry, suite syntax.Fuzz, names map[string]concreteValue, report *Report) *Diagnostic {
	generators, err := fuzzGenerators(suite, names)
	if err != nil {
		return executableFailure(e, "scenario", "fuzz", suite.Line, 0, nil, nil, nil, err.Error())
	}
	properties, err := executableProperties(suite.Properties)
	if err != nil {
		return executableFailure(e, "scenario", "fuzz", suite.Line, 0, nil, nil, nil, err.Error())
	}
	for i := range suite.Runs {
		seed := uint64(i)
		if i == 0 {
			if d := v.fuzzCase(e, suite, names, generators, properties, seed, -1); d != nil {
				return d
			}
		}
		if i == suite.Runs-1 {
			if d := v.fuzzCase(e, suite, names, generators, properties, seed, 1); d != nil {
				return d
			}
		}
		if i > 0 && i < suite.Runs-1 {
			if d := v.fuzzCase(e, suite, names, generators, properties, seed, 0); d != nil {
				return d
			}
		}
		report.Summary.FuzzRuns++
	}
	return nil
}

func (v executableVerifier) fuzzCase(e entry, suite syntax.Fuzz, names map[string]concreteValue, generators []fuzzGenerator, properties []*syntax.Expr, seed uint64, endpoint int) *Diagnostic {
	host := newVirtualHost(seed)
	bindings := maps.Clone(names)
	inputs := make(map[string]any, len(generators))
	for _, g := range generators {
		value := g.sample(host.random, endpoint)
		bindings[g.name], inputs[g.name] = value, value.report()
	}
	scope := v.scope(e, host, bindings)
	source, err := scope.checkProperties(properties, suite.Properties)
	if err != nil {
		_, actual := scope.lastInvocation()
		return executableFailure(e, "scenario", "fuzz", suite.Line, seed, inputs, source, actual, err.Error())
	}
	return nil
}

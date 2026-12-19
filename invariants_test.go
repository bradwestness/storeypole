package storeypole_test

import (
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

const counterSpec = "# counter\n## Constants\n- `CAP = 100`\n## Invariants\n- `Counter`: `0 <= Value <= CAP`\n" +
	"## Behavior\n### `Increment(c: Counter) -> Counter`\n- Returns `result.Value >= c.Value`\n" +
	"| c | returns |\n| --- | --- |\n| Counter { Value: 99 } | Counter { Value: 100 } |\n" +
	"| Counter { Value: 100 } | Counter { Value: 100 } |\n"

const counterSource = `type Counter struct { Value int64 }
func Increment(c Counter) Counter {
	if c.Value == 100 { return c }
	return Counter{Value: c.Value + 1}
}
`

func TestRecordInvariantsAssumeEntryAndProveReturns(t *testing.T) {
	requireZ3(t)
	options := storeypole.VerifyOptions{}
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, counterSpec, counterSource)}, options)
	if !report.Passed || report.Summary.Examples != 2 {
		t.Fatalf("expected verified structural invariant: %+v", report)
	}
	unsafe := strings.Replace(counterSource, "if c.Value == 100 { return c }", "", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, counterSpec, unsafe)}, options), "proof")
	if !strings.Contains(d.Message, "invariant") || d.Witness == nil {
		t.Fatalf("expected invariant counterexample: %+v", d)
	}
}

func TestRecordInvariantRejectsUnknownFields(t *testing.T) {
	options := storeypole.VerifyOptions{}
	bad := strings.Replace(counterSpec, "0 <= Value <= CAP", "0 <= value <= CAP", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, bad, counterSource)}, options), "check")
	if !strings.Contains(d.Message, "value") {
		t.Fatalf("expected unknown field diagnostic: %+v", d)
	}
}

func TestMutatedRecordInvariantAndPreState(t *testing.T) {
	requireZ3(t)
	spec := "# counter\n## Invariants\n- `Counter`: `0 <= Value <= 100`\n## Behavior\n" +
		"### `Advance(c: mut Counter) -> unit`\n" +
		"- Returns `c.Value >= old(c.Value)`\n" +
		"- When `c.Value < 100`, returns `c.Value == old(c.Value) + 1`\n" +
		"| c |\n| --- |\n| Counter { Value: 42 } |\n"
	source := `type Counter struct { Value int64 }
func Advance(c *Counter) { advance(c) }
func advance(c *Counter) { if c.Value < 100 { c.Value++ } }
`
	options := storeypole.VerifyOptions{}
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, options)
	if !report.Passed || report.Summary.Examples != 1 {
		t.Fatalf("expected mutated record invariant and old-value proof: %+v", report)
	}
	bad := strings.Replace(source, "c.Value < 100", "c.Value <= 100", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, spec, bad)}, options), "proof")
	if !strings.Contains(d.Message, "mutated") || !strings.Contains(d.Message, "invariant") {
		t.Fatalf("expected framing invariant failure: %+v", d)
	}
}

func TestMutableAliasesCannotFalsifyFraming(t *testing.T) {
	requireZ3(t)
	spec := "# aliases\n## Invariants\n- `Counter`: `Value >= 0`\n## Behavior\n" +
		"### `Set(a: mut Counter, b: mut Counter) -> unit`\n- Returns `a.Value == 1`\n"
	source := "type Counter struct { Value int64 }; func Set(a, b *Counter) { a.Value = 1; b.Value = 2 }"
	options := storeypole.VerifyOptions{}
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, options), "proof")
	if d.Witness == nil || d.Witness.Aliases["b"] != "a" {
		t.Fatalf("expected proof counterexample with aliased mutable inputs: %+v", d.Witness)
	}
	withoutFalseClaim := strings.Replace(spec, "a.Value == 1", "a.Value == 1 or a.Value == 2", 1)
	if report := storeypole.Verify(t.Context(), []string{samplePackage(t, withoutFalseClaim, source)}, options); !report.Passed {
		t.Fatalf("alias-safe specification failed: %+v", report)
	}
}

func TestNestedRecordFieldMutation(t *testing.T) {
	requireZ3(t)
	spec := "# nested\n## Invariants\n- `Inner`: `0 <= Count <= 100`\n" +
		"## Behavior\n### `Advance(r: mut Outer) -> unit`\n" +
		"- Returns `r.Inner.Count >= old(r.Inner.Count)`\n" +
		"| r |\n| --- |\n| Outer { Inner: Inner { Count: 1 } } |\n"
	source := `type Inner struct { Count int64 }
type Outer struct { Inner Inner }
func Advance(r *Outer) { if r.Inner.Count < 100 { r.Inner.Count++ } }
`
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{})
	if !report.Passed {
		t.Fatalf("nested record proof failed: %+v", report)
	}
}

func TestRecordInvariantHonorsOverflowMode(t *testing.T) {
	requireZ3(t)
	bvSpec := "# wrapping\n## Limits\n- Overflow: bv\n## Invariants\n- `Mask`: `Value >= 0 and (Value + 1) < 0`\n" +
		"## Behavior\n### `Keep(m: Mask) -> Mask`\n- Returns `result.Value == 2147483647`\n" +
		"| m | returns |\n| --- | --- |\n| Mask { Value: 2147483647 } | Mask { Value: 2147483647 } |\n"
	bvSource := "type Mask struct { Value int32 }\nfunc Keep(m Mask) Mask { return m }"
	if report := storeypole.Verify(t.Context(), []string{samplePackage(t, bvSpec, bvSource)}, storeypole.VerifyOptions{}); !report.Passed {
		t.Fatalf("bv record invariant failed: %+v", report)
	}

	checkedSpec := strings.Replace(bvSpec, "Overflow: bv", "Overflow: checked", 1)
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, checkedSpec, bvSource)}, storeypole.VerifyOptions{}), "proof")

	unboundedSpec := "# unbounded\n## Limits\n- Overflow: unbounded\n## Invariants\n- `Counter`: `(Value & 1) == 0`\n" +
		"## Behavior\n### `Keep(c: Counter) -> Counter`\n- Returns `result == c`\n"
	unboundedSource := "type Counter struct { Value int64 }\nfunc Keep(c Counter) Counter { return c }"
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, unboundedSpec, unboundedSource)}, storeypole.VerifyOptions{}), "check")
	if !strings.Contains(d.Message, "bitwise") {
		t.Fatalf("expected unbounded bitwise rejection in invariant, got %+v", d)
	}
}

func TestRecordWithBytesAndEnumFields(t *testing.T) {
	requireZ3(t)
	spec := "# packet\n## Invariants\n- `Packet`: `Kind is Ready implies len(Payload) > 0`\n## Behavior\n" +
		"### `ReadyLength(p: Packet) -> i64`\n- When `p.Kind is Ready`, returns `result > 0`\n- When `p.Kind is Idle`, returns `result == 0`\n" +
		"| p | returns |\n| --- | --- |\n| Packet { Kind: Ready, Payload: b\"ok\" } | 2 |\n| Packet { Kind: Idle, Payload: b\"\" } | 0 |\n" +
		"### `Clear(p: mut Packet) -> unit`\n- Returns `p.Kind is Idle`\n"
	source := `type Status int32
const (
	Idle Status = iota
	Ready
)
type Packet struct {
	Kind Status
	Payload []byte
}
func ReadyLength(p Packet) int64 {
	if p.Kind == Ready {
		return int64(len(p.Payload))
	}
	return 0
}
func Clear(p *Packet) {
	p.Kind = Idle
	p.Payload = nil
}`
	if report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{}); !report.Passed {
		t.Fatalf("record with bytes and enum fields failed: %+v", report)
	}

	invalidEnum := strings.Replace(source, "p.Kind = Idle", "p.Kind = 99", 1)
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, spec, invalidEnum)}, storeypole.VerifyOptions{}), "proof")
}

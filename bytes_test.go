package storeypole_test

import (
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestPortableBytesContractsAndFuzz(t *testing.T) {
	requireZ3(t)
	spec := "# bytes\n## Behavior\n### `Echo(data: bytes) -> bytes`\n- Returns `result == data`\n" +
		"| data | returns |\n| --- | --- |\n| b\"\\xff\\0\" | [255, 0] |\n" +
		"#### Fuzz (3 runs, `payload`: bytes(0..=8))\n- `Echo(payload) == payload`\n"
	code := "func Echo(data []byte) []byte { return data }"
	dir := samplePackage(t, spec, code)
	report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.FuzzRuns != 3 {
		t.Fatalf("bytes verification failed: %+v", report)
	}
}

func TestPortableByteIndexRequiresBounds(t *testing.T) {
	requireZ3(t)
	spec := "# bytes\n## Behavior\n### `First(data: bytes) -> i64`\n- Given `len(data) > 0`\n" +
		"- Returns `result == load_u8(data, 0)`\n| data | returns |\n| --- | --- |\n| b\"\\xff\" | 255 |\n"
	code := "func First(data []byte) int64 { return int64(data[0]) }"
	options := storeypole.VerifyOptions{}
	if report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, options); !report.Passed {
		t.Fatalf("byte indexing failed: %+v", report)
	}
	unsafe := strings.Replace(spec, "- Given `len(data) > 0`\n", "", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, unsafe, code)}, options), "proof")
	if !strings.Contains(d.Message, "bounds") {
		t.Fatalf("expected implementation bounds proof: %+v", d)
	}
}

func TestBoundedQuantifierAndGuardedIndex(t *testing.T) {
	requireZ3(t)
	spec := "# bytes\n## Behavior\n### `Echo(data: bytes) -> bytes`\n" +
		"- Returns `forall(i, 0, len(data), load_u8(data, i) == load_u8(result, i))`\n" +
		"#### Fuzz (2 runs, `x`: bytes(0..=3))\n- `forall(i, 0, len(x), load_u8(Echo(x), i) == load_u8(x, i))`\n"
	code := "func Echo(data []byte) []byte { return data }"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, storeypole.VerifyOptions{})
	if !report.Passed {
		t.Fatalf("expected universally quantified byte identity: %+v", report)
	}
}

func TestFuzzIntegerBuffersExposeLengthsAndElements(t *testing.T) {
	requireZ3(t)
	spec := "# buffers\n## Behavior\n### `Value(x: i64) -> i64`\n- Returns `result == x`\n" +
		"#### Fuzz (3 runs, `x`: buf(0..=5, -2..=8))\n" +
		"- `forall(i, 0, len(x), Value(load(x, i)) between -2 and 8)`\n"
	code := "func Value(x int64) int64 { return x }"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.FuzzRuns != 3 {
		t.Fatalf("expected deterministic buffer property: %+v", report)
	}
}

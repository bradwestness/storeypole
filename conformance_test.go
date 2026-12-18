package storeypole

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCoreParserConformance(t *testing.T) {
	t.Run("invalid", func(t *testing.T) {
		for _, path := range coreFixtures(t, "invalid") {
			t.Run(filepath.Base(path), func(t *testing.T) {
				report := ParseCore(bytes.NewReader(fixtureBytes(t, path)))
				if report.Passed || len(report.Diagnostics) == 0 {
					t.Fatal("accepted a document rejected by the Core reference parser")
				}
			})
		}
	})
	t.Run("valid", func(t *testing.T) {
		accepted := 0
		paths := coreFixtures(t, "valid")
		for _, path := range paths {
			t.Run(filepath.Base(path), func(t *testing.T) {
				report := ParseCore(bytes.NewReader(fixtureBytes(t, path)))
				if report.Passed {
					accepted++
					return
				}
				t.Fatal(report.Diagnostics[0].Message)
			})
		}
		t.Logf("accepted %d of %d canonical valid documents", accepted, len(paths))
	})
}

func TestParsePreservesTableAndNamedCase(t *testing.T) {
	report := Parse(bytes.NewReader(fixtureBytes(t, "examples/outyet/observe.go.v.md")))
	if !report.Passed || report.Spec.Name != "outyet/release" || len(report.Spec.Functions) != 1 {
		t.Fatalf("unexpected AST: %+v", report)
	}
	fn := report.Spec.Functions[0]
	if fn.Name != "Observe" || len(fn.Examples.Rows) != 7 || len(fn.Cases) != 1 || fn.Cases[0].Bindings["status"] != "200" {
		t.Fatalf("unexpected declaration AST: %+v", fn)
	}
}

func coreFixtures(t *testing.T, group string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", "verifiedmark", "conformance", group, "*.v.md"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("Core %s fixtures: %v", group, err)
	}
	return paths
}

func fixtureBytes(t *testing.T, path string) []byte {
	t.Helper()
	input, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return input
}

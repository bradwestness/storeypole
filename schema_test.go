package storeypole_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const schemaURL = "https://verifiedmark.westness.cc/schemas/"

func TestCoreASTMatchesPublishedSchema(t *testing.T) {
	schema := publishedSchema(t, "ast.v0.5.schema.json")
	for _, group := range []string{"valid", "invalid"} {
		paths, err := filepath.Glob(filepath.Join("testdata", "verifiedmark", "conformance", group, "*.v.md"))
		if err != nil || len(paths) == 0 {
			t.Fatalf("find %s fixtures: %v", group, err)
		}
		for _, path := range paths {
			t.Run(filepath.Base(path), func(t *testing.T) {
				source, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				assertSchema(t, schema, storeypole.ParseCore(bytes.NewReader(source)))
			})
		}
	}
	assertSchema(t, schema, storeypole.ParseManifest(strings.NewReader("# policy\n## Limits\n- Overflow: bv\n")))
}

func TestVerificationOutputMatchesPublishedSchema(t *testing.T) {
	requireZ3(t)
	schema := publishedSchema(t, "verify-report.v0.5.schema.json")
	t.Run("pass", func(t *testing.T) {
		report := storeypole.Verify(t.Context(), []string{"examples/refund"}, storeypole.VerifyOptions{})
		if !report.Passed {
			t.Fatalf("unexpected verification report: %+v", report)
		}
		assertRefundPassTelemetry(t, report)
		assertSchema(t, schema, report)
	})
	t.Run("proof counterexample", func(t *testing.T) {
		dir := samplePackage(t, identitySpec, "func Value(x int64) int64 { return 0 }")
		report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{})
		rejected(t, report, "proof")
		if len(report.Digests) != 0 {
			t.Fatalf("failing report should not emit digests: %+v", report.Digests)
		}
		assertSchema(t, schema, report)
	})
	t.Run("scenario counterexample", func(t *testing.T) {
		spec := strings.Replace(identitySpec, "| 1 | 1 |", "| 1 | 2 |", 1)
		dir := samplePackage(t, spec, "func Value(x int64) int64 { return x }")
		report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{})
		d := rejected(t, report, "scenario")
		if d.Witness == nil || d.Witness.Seed == nil {
			t.Fatalf("scenario diagnostic must include a seed: %+v", d)
		}
		assertSchema(t, schema, report)
	})
}

func assertRefundPassTelemetry(t *testing.T, report storeypole.Report) {
	t.Helper()
	raw, err := os.ReadFile("examples/refund/refund.go.v.md")
	if err != nil {
		t.Fatal(err)
	}
	wantDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	if report.Digests["examples/refund/refund.go.v.md"] != wantDigest {
		t.Fatalf("digests = %+v, want %q", report.Digests, wantDigest)
	}
	if len(report.Evidence) == 0 || !report.Evidence[0].Eligible || report.Evidence[0].SpecDigest != wantDigest || report.Evidence[0].Core != "verifiedmark-core/0.5" || report.Evidence[0].Profile != "verifiedmark-go/0.4" {
		t.Fatalf("unexpected evidence: %+v", report.Evidence)
	}
	if report.Summary.StubChecks == nil || report.Summary.StubChecks.Total < 1 || report.Summary.StubChecks.Count != report.Summary.StubChecks.Total {
		t.Fatalf("expected non-empty stub_checks in summary: %+v", report.Summary)
	}
	if len(report.Evidence[0].CheckedInputs) == 0 {
		t.Fatalf("expected non-empty checked_inputs in evidence: %+v", report.Evidence[0])
	}
}

func publishedSchema(t *testing.T, name string) *jsonschema.Schema {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	for _, file := range []string{"ast.v0.3.schema.json", "ast.v0.4.schema.json", "ast.v0.5.schema.json", "verify-report.v0.2.schema.json", "verify-report.v0.3.schema.json", "verify-report.v0.4.schema.json", "verify-report.v0.5.schema.json"} {
		addPublishedSchema(t, compiler, file)
	}
	schema, err := compiler.Compile(schemaURL + name)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func addPublishedSchema(t *testing.T, compiler *jsonschema.Compiler, name string) {
	t.Helper()
	path := filepath.Join("testdata", "verifiedmark", "schemas", name)
	if name == "verify-report.v0.2.schema.json" || name == "verify-report.v0.3.schema.json" || name == "verify-report.v0.4.schema.json" || name == "verify-report.v0.5.schema.json" {
		path = filepath.Join("internal", "attestation", name)
	}
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	document, err := jsonschema.UnmarshalJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := compiler.AddResource(schemaURL+name, document); err != nil {
		t.Fatal(err)
	}
}

func assertSchema(t *testing.T, schema *jsonschema.Schema, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	result, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(result); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
}

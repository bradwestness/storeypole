package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestGenerateAndCheck(t *testing.T) {
	dir := t.TempDir()
	spec := filepath.Join(dir, "answer.go.v.md")
	output := filepath.Join(dir, "answer_storeypole_test.go")
	writeFile(t, filepath.Join(dir, "answer.go"), "package answer\nfunc Find() int64 { return 42 }\n")
	const table = "# answer\n\n## Behavior\n\n### `Find() -> i64`\n\n| returns |\n| --- |\n| 42 |\n"
	writeFile(t, spec, table)
	check := []string{"generate", "-check", spec}
	requireError(t, run(check, io.Discard, io.Discard), "missing or stale")
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("check created output or stat failed: %v", err)
	}
	if err := run([]string{"generate", spec}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := run(check, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	writeFile(t, spec, strings.ReplaceAll(table, "42", "43"))
	requireError(t, run(check, io.Discard, io.Discard), "missing or stale")
	writeFile(t, output, "package answer\n")
	requireError(t, run([]string{"generate", spec}, io.Discard, io.Discard), "refusing to overwrite")
	contents, err := os.ReadFile(output)
	if err != nil || string(contents) != "package answer\n" {
		t.Fatalf("hand-written file changed: %q, %v", contents, err)
	}
}

func TestVerifyCLIWithAttestationsBundle(t *testing.T) {
	if _, err := exec.LookPath("z3"); err != nil {
		t.Skip("Z3 is not installed")
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/bundle\n\ngo 1.24.0\n")
	writeFile(t, filepath.Join(dir, "sample.go"), "package sample\nfunc Value(x int64) int64 { return x }\n")
	specText := "# sample\n## Imports\n- `calc.py.v.md`\n## Behavior\n### `Value(x: i64) -> i64`\n- Returns `result == x`\n"
	writeFile(t, filepath.Join(dir, "sample.go.v.md"), specText)
	foreignText := "# calc\n## Permissions\n- Only: `pure`\n## Behavior\n### `calc(x: i64) -> i64`\n- Returns `result == x`\n"
	foreignSrc := "def calc(x: int) -> int:\n    return x\n"
	writeFile(t, filepath.Join(dir, "calc.py.v.md"), foreignText)
	writeFile(t, filepath.Join(dir, "calc.py"), foreignSrc)
	specDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreignText)))
	srcDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(foreignSrc)))
	bundle := fmt.Sprintf(
		`{"schema_version":"verifiedmark-report/0.3","passed":true,"stage":"ok","diagnostics":[],"reports":[{"schema_version":"verifiedmark-report/0.3","profile":"verifiedmark-python/0.2","passed":true,"stage":"ok","diagnostics":[],"digests":{"calc.py.v.md":%q},"evidence":[{"spec":"calc.py.v.md","spec_digest":%q,"core":"verifiedmark-core/0.3","profile":"verifiedmark-python/0.2","effective_policy":{"permissions":{"mode":"only","capabilities":["pure"]},"overflow":"checked"},"checked_inputs":{"calc.py":%q},"eligible":true}]}]}`,
		specDigest, specDigest, srcDigest,
	)
	bundlePath := filepath.Join(dir, "receipts.json")
	writeFile(t, bundlePath, bundle)

	var stdout, stderr bytes.Buffer
	if err := run([]string{"verify", "--json", "--attestations", bundlePath, filepath.Join(dir, "sample.go.v.md")}, &stdout, &stderr); err != nil {
		t.Fatalf("verify with attestations failed: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}
	var report storeypole.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	wantDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(specText)))
	if !report.Passed || report.Digests["sample.go.v.md"] != wantDigest {
		t.Fatalf("unexpected CLI report: %+v", report)
	}
}

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func requireError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want %q", err, want)
	}
}

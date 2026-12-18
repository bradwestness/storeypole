package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

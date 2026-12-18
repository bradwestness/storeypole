package storeypole_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestVerifierInheritsManifestPermissions(t *testing.T) {
	requireZ3(t)
	spec := "# sample\n## Behavior\n### `Value(x: i64) -> (i64, error)`\n- Returns `result == x and err != nil`\n"
	source := "import \"errors\"; func Value(x int64) (int64, error) { return x, errors.New(\"failure\") }"
	dir := samplePackage(t, spec, source)
	writeManifest(t, dir, "# root\n## Permissions\n- Allow: `alloc`\n")
	options := storeypole.VerifyOptions{}
	if report := storeypole.Verify(t.Context(), []string{dir}, options); !report.Passed {
		t.Fatalf("manifest permission should be inherited: %+v", report)
	}
}

func TestVerifierRejectsManifestPermissionWidening(t *testing.T) {
	spec := strings.Replace(identitySpec, "## Behavior", "## Permissions\n- Only: `alloc`\n## Behavior", 1)
	dir := samplePackage(t, spec, "func Value(x int64) int64 { return x }")
	writeManifest(t, dir, "# root\n## Permissions\n- Only: `pure`\n")
	report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{Z3: "unavailable-z3"})
	diagnostic := rejected(t, report, "parse")
	if !strings.Contains(diagnostic.Message, "widens") || diagnostic.Line == 0 {
		t.Fatalf("missing location or reason for widening: %+v", diagnostic)
	}
}

func writeManifest(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "_policy.go.v.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChildManifestNarrowsAncestor(t *testing.T) {
	dir := samplePackage(t, identitySpec, "func Value(x int64) int64 { return x }")
	child := filepath.Join(dir, "child")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sample.go", "sample.go.v.md"} {
		if err := os.Rename(filepath.Join(dir, name), filepath.Join(child, name)); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest(t, dir, "# root\n## Permissions\n- Only: `pure`\n")
	writeManifest(t, child, "# child\n## Permissions\n- Allow: `alloc`\n")
	report := storeypole.Verify(t.Context(), []string{child}, storeypole.VerifyOptions{})
	diagnostic := rejected(t, report, "parse")
	if !strings.HasSuffix(diagnostic.Spec, "/child/_policy.go.v.md") {
		t.Fatalf("expected child manifest diagnostic: %+v", diagnostic)
	}
}

func TestVerifierInheritsBitVectorLimits(t *testing.T) {
	requireZ3(t)
	spec := "# sample\n## Behavior\n### `Value(x: i32) -> i32`\n- Returns `result == x + 1`\n"
	dir := samplePackage(t, spec, "func Value(x int32) int32 { return x + 1 }")
	writeManifest(t, dir, "# root\n## Limits\n- Overflow: bv\n")
	if report := storeypole.Verify(t.Context(), []string{dir}, storeypole.VerifyOptions{}); !report.Passed {
		t.Fatalf("expected inherited bv arithmetic: %+v", report)
	}
}

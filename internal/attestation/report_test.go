package attestation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishedReportFixtures(t *testing.T) {
	paths, err := filepath.Glob("../../testdata/verifiedmark/conformance/reports/*.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("report fixtures: %v", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			_, err = parseVerificationReport(data)
			valid := strings.HasPrefix(filepath.Base(path), "valid_")
			if valid != (err == nil) {
				t.Fatalf("expected fixture valid=%t, got %v", valid, err)
			}
		})
	}
}

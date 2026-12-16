package sidecar

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSuppressedProhibitions_SchemaAndRoundTrip(t *testing.T) {
	for _, version := range []int{1, 2} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			raw := []byte(fmt.Sprintf("schema_version: %d\ntopic: testing\npath: docs/test.md\nsignals: []\ndirectives: []\nsuppressed_prohibitions:\n  - MUST NOT use the old transport.\n", version))
			if err := ValidateRawAgainstDeclaredSchema(raw); err != nil {
				t.Errorf("optional prohibition suppression must satisfy schema: %v", err)
			}
			path := filepath.Join(t.TempDir(), "test.edikt.yaml")
			if err := os.WriteFile(path, raw, 0o644); err != nil {
				t.Fatal(err)
			}
			sc, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			out, err := Marshal(sc)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(out), "suppressed_prohibitions:\n  - MUST NOT use the old transport.") {
				t.Fatalf("suppression lost on round-trip:\n%s", out)
			}
		})
	}
}

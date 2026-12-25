package sidecar

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzValidateRawAgainstDeclaredSchema exercises the untrusted YAML sidecar
// decoder, schema dispatcher, and v1->v2 converter against arbitrary bytes.
// Invariant: malformed or adversarial inputs must never panic.
func FuzzValidateRawAgainstDeclaredSchema(f *testing.F) {
	entries, err := os.ReadDir(filepath.Join("testdata", "regressions"))
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if raw, readErr := os.ReadFile(filepath.Join("testdata", "regressions", e.Name())); readErr == nil {
				f.Add(raw)
			}
		}
	}
	f.Add([]byte("schema_version: \"1.0\"\n"))
	f.Add([]byte("schema_version: \"2.0\"\ndirectives: []\n"))

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 64*1024 {
			return
		}
		_ = ValidateRawAgainstDeclaredSchema(raw)
		_, _ = WouldConvertToV2(raw)
	})
}

// TestSidecarParserRegressions replays every committed crash/adversarial input
// under testdata/regressions/ deterministically on C1 `go test` (RULE-0005).
func TestSidecarParserRegressions(t *testing.T) {
	dir := filepath.Join("testdata", "regressions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read regression fixtures %s: %v", dir, err)
	}
	if len(entries) == 0 {
		t.Fatalf("no regression fixtures found in %s", dir)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			raw, readErr := os.ReadFile(filepath.Join(dir, e.Name()))
			if readErr != nil {
				t.Fatalf("read fixture: %v", readErr)
			}
			schemaErr := ValidateRawAgainstDeclaredSchema(raw)
			wouldConvert, convErr := WouldConvertToV2(raw)

			switch e.Name() {
			case "empty.yaml":
				if schemaErr == nil {
					t.Fatalf("empty.yaml: expected schema validation error, got nil")
				}
				if wouldConvert {
					t.Fatalf("empty.yaml: expected WouldConvertToV2=false, got true")
				}
			case "malformed-yaml.yaml":
				if schemaErr == nil {
					t.Fatalf("malformed-yaml.yaml: expected schema validation error, got nil")
				}
				if convErr == nil || wouldConvert {
					t.Fatalf("malformed-yaml.yaml: expected WouldConvertToV2=(false, err!=nil), got (%v, %v)", wouldConvert, convErr)
				}
			case "unknown-schema-and-traversal.yaml":
				if schemaErr == nil {
					t.Fatalf("unknown-schema-and-traversal.yaml: expected schema validation error, got nil")
				}
				if wouldConvert {
					t.Fatalf("unknown-schema-and-traversal.yaml: expected WouldConvertToV2=false, got true")
				}
			}
		})
	}
}

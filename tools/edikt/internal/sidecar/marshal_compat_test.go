package sidecar

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestMarshal_IndentedLiteralQuote(t *testing.T) {
	for _, version := range []int{1, 2, 3} {
		for _, quote := range []string{
			"  Indented rule MUST hold.\n    Nested continuation.",
			"  Indented rule MUST hold.\nUnindented continuation.",
		} {
			t.Run(fmt.Sprintf("v%d/%q", version, quote), func(t *testing.T) {
				sc := &Sidecar{
					SchemaVersion: version, Topic: "testing", Path: "ADR-900-test.md",
					Directives: []Directive{{Text: "The rule MUST hold. (ref: ADR-900)",
						SourceExcerpts: []SourceExcerpt{{LineStart: 5, LineEnd: 6, Quote: quote}}}},
				}
				if version == 1 {
					sc.Directives[0].SourceExcerpt = sc.Directives[0].SourceExcerpts[0]
					sc.Directives[0].SourceExcerpts = nil
				}
				if version == 3 {
					sc.NextRuleSeq, sc.NextManualSeq = 2, 2
					sc.Directives[0].ID = "ADR-900.R1"
					sc.ManualDirectives = []string{quote}
					sc.ManualDirectiveIDs = []string{"ADR-900.M1"}
				}

				// Marshal must encode indented literals without an intermediate
				// yaml.Node text round trip. Load must retain all their whitespace.
				out, err := Marshal(sc)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Contains(out, []byte("quote: |")) {
					t.Fatalf("fixture did not encode a literal quote:\n%s", out)
				}
				path := filepath.Join(t.TempDir(), "ADR-900-test.edikt.yaml")
				if err := os.WriteFile(path, out, 0o600); err != nil {
					t.Fatal(err)
				}
				got, err := Load(path)
				if err != nil {
					t.Fatal(err)
				}
				if actual := got.Directives[0].Anchors()[0].Quote; actual != quote {
					t.Errorf("quote = %q, want %q", actual, quote)
				}
				if version == 3 && (got.ManualDirectives[0] != quote || got.ManualDirectiveIDs[0] != "ADR-900.M1") {
					t.Errorf("manual directive lost text or identity: %q / %q", got.ManualDirectives, got.ManualDirectiveIDs)
				}
				again, err := Marshal(got)
				if err != nil || !bytes.Equal(out, again) {
					t.Fatalf("round trip changed bytes: %v\n%s\nwant:\n%s", err, again, out)
				}
			})
		}
	}
}

// Reads ../../../../test/fixtures/sidecar-v2-corpus, a frozen copy of the v2 sidecars: the live corpus is schema v3, and this test pins v2 behaviour.
func TestMarshal_ArchitectureV2ByteIdentical(t *testing.T) {
	root := "../../../../test/fixtures/sidecar-v2-corpus"
	count := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".edikt.yaml") {
			return nil
		}
		count++
		t.Run(strings.TrimPrefix(path, root+"/"), func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// This is the pre-v3 decoder/encoder path. Compare canonical
			// bytes, since source files also contain comments and hand formatting.
			var legacy sidecarFields
			dec := yaml.NewDecoder(bytes.NewReader(raw))
			dec.KnownFields(true)
			if err := dec.Decode(&legacy); err != nil {
				t.Fatal(err)
			}
			if legacy.SchemaVersion != SchemaVersionV2 {
				t.Fatalf("want a v2 corpus sidecar, got v%d", legacy.SchemaVersion)
			}
			legacy.Signals = append([]string{}, legacy.Signals...)
			slices.Sort(legacy.Signals)
			var expected bytes.Buffer
			enc := yaml.NewEncoder(&expected)
			enc.SetIndent(2)
			if err := enc.Encode(legacy); err != nil {
				t.Fatal(err)
			}
			if err := enc.Close(); err != nil {
				t.Fatal(err)
			}
			sc, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			out, err := Marshal(sc)
			if err != nil || !bytes.Equal(out, expected.Bytes()) {
				t.Fatalf("v2 canonical bytes changed: %v\n%s\nwant:\n%s", err, out, expected.Bytes())
			}
			canonical := filepath.Join(t.TempDir(), entry.Name())
			if err := os.WriteFile(canonical, out, 0o600); err != nil {
				t.Fatal(err)
			}
			again, err := Load(canonical)
			if err != nil {
				t.Fatal(err)
			}
			roundtrip, err := Marshal(again)
			if err != nil || !bytes.Equal(out, roundtrip) {
				t.Fatalf("v2 round trip changed bytes: %v", err)
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("architecture corpus contained no sidecars")
	}
	t.Logf("checked all %d architecture sidecars against v2 canonical bytes", count)
}

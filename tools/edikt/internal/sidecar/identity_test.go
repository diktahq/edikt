package sidecar

import (
	"bytes"
	"fmt"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLocate_RepeatedSentenceTwice(t *testing.T) {
	got := Locate("A rule.", "A rule.\n\nA rule.")
	want := []Span{{LineStart: 1, LineEnd: 1, CharStart: 0, CharEnd: 7}, {LineStart: 3, LineEnd: 3, CharStart: 8, CharEnd: 15}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got := Locate("a a", "a a a"); len(got) != 2 {
		t.Fatalf("overlapping matches: %+v", got)
	}
}
func TestLocate_RewrappedOnce(t *testing.T) {
	got := Locate("The rule MUST hold.", "\nThe\trule\n\n MUST hold.\n")
	want := []Span{{LineStart: 2, LineEnd: 4, CharStart: 0, CharEnd: 19}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
func TestLocate_IndentedListQuoteOnce(t *testing.T) {
	if got := Locate("Rules MUST hold across lines.", "- Header\n  Rules MUST hold\n  across lines."); len(got) != 1 || got[0].LineStart != 2 || got[0].LineEnd != 3 {
		t.Fatalf("got %+v", got)
	}
	for _, body := range []string{"Rules MUST\n> hold.", "Rules MUST\n- hold."} {
		if got := Locate("Rules MUST hold.", body); len(got) != 0 {
			t.Fatalf("stripped punctuation in %q: %+v", body, got)
		}
	}
}
func TestLocate_AbsentNever(t *testing.T) {
	for _, quote := range []string{"missing", "", " \t\n"} {
		if got := Locate(quote, "real prose"); len(got) != 0 {
			t.Fatalf("%q: %+v", quote, got)
		}
	}
}
func TestMintID_ReturnsCounterThenIncrements(t *testing.T) {
	sc := &Sidecar{SourcePath: "ADR-900-example.edikt.yaml", NextRuleSeq: 1, NextManualSeq: 1}
	if got := MintRuleID(sc); got != "ADR-900.R1" || sc.NextRuleSeq != 2 {
		t.Fatalf("%s %+v", got, sc)
	}
	if got := MintManualID(sc); got != "ADR-900.M1" || sc.NextManualSeq != 2 || sc.NextRuleSeq != 2 {
		t.Fatalf("%s %+v", got, sc)
	}
}
func TestMintID_NeverReused(t *testing.T) {
	sc := &Sidecar{Path: "docs/ADR-900-example.md", NextRuleSeq: 8, NextManualSeq: 5, Directives: []Directive{{ID: "ADR-900.R7"}}}
	sc.Directives = nil
	if got := MintRuleID(sc); got != "ADR-900.R8" {
		t.Fatal(got)
	}
	if got := MintManualID(sc); got != "ADR-900.M5" {
		t.Fatal(got)
	}
}

func TestMintID_SlugGuidelines(t *testing.T) {
	for _, slug := range []string{"api-design", "error-handling", "2fa", "API-v2"} {
		for _, suffix := range []string{".md", ".edikt.yaml"} {
			t.Run(slug+suffix, func(t *testing.T) {
				path := "custom-guides/" + slug + suffix
				if !HasRecordID(path) {
					t.Fatal("slug guideline has no identity")
				}
				for _, sc := range []*Sidecar{
					{Path: path, NextRuleSeq: 1, NextManualSeq: 1},
					{SourcePath: path, NextRuleSeq: 1, NextManualSeq: 1},
				} {
					if got := MintRuleID(sc); got != "GL-"+slug+".R1" {
						t.Fatalf("rule identity: %q", got)
					}
					if got := MintManualID(sc); got != "GL-"+slug+".M1" {
						t.Fatalf("manual identity: %q", got)
					}
				}
			})
		}
	}
	for _, name := range []string{"bad_slug.md", "bad slug.md", "api.design.md", "café.md", ".md", "GL-.md", "ADR-bad.md", "INV-bad.md"} {
		if HasRecordID("custom-guides/" + name) {
			t.Errorf("invalid record name accepted: %q", name)
		}
	}
}
func TestRuleState_AllAnchors(t *testing.T) {
	a := func(q string) SourceExcerpt { return SourceExcerpt{LineStart: 99, LineEnd: 100, Quote: q} }
	for _, tc := range []struct {
		name, body string
		carried    bool
		quotes     []string
		want       State
	}{
		{"current", "one two", false, []string{"one", "two"}, Current},
		{"secondary missing", "one", false, []string{"one", "two"}, Stale},
		{"secondary doubled", "one two two", false, []string{"one", "two"}, SourceMissing},
		{"ambiguity wins over missing", "two two", false, []string{"one", "two"}, SourceMissing},
		{"carried missing", "one", true, []string{"one", "two"}, SourceMissing},
		{"current carried", "one two", true, []string{"one", "two"}, Current},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := Directive{Text: "rule", Carried: tc.carried}
			for _, q := range tc.quotes {
				d.SourceExcerpts = append(d.SourceExcerpts, a(q))
			}
			if got := RuleState(d, tc.body); got != tc.want {
				t.Fatalf("%v want %v", got, tc.want)
			}
			sc := &Sidecar{Directives: []Directive{d}}
			if got := IsStale(sc, strings.Split(tc.body, "\n")); got != (tc.want == Stale) {
				t.Fatalf("IsStale %v", got)
			}
			p := Prohibition{Text: d.Text, Carried: d.Carried, SourceExcerpts: d.SourceExcerpts}
			if got := RuleState(p, tc.body); got != tc.want {
				t.Fatalf("prohibition %v", got)
			}
			sc.Directives = nil
			sc.Prohibitions = []Prohibition{p}
			if got := IsStale(sc, strings.Split(tc.body, "\n")); got != (tc.want == Stale) {
				t.Fatalf("prohibition IsStale %v", got)
			}
		})
	}
}
func TestIsStale_MovedQuoteNotStale(t *testing.T) {
	testLocatedCurrency(t, "prefix\n\n\nA rule MUST hold.")
}
func TestIsStale_RewrappedQuoteNotStale(t *testing.T) {
	testLocatedCurrency(t, "A rule\n\t MUST hold.")
}
func testLocatedCurrency(t *testing.T, body string) {
	t.Helper()
	sc := &Sidecar{Path: "parent.md", Directives: []Directive{{Text: "enforced rule", SourceExcerpts: []SourceExcerpt{{LineStart: 90, LineEnd: 91, Quote: "A rule MUST hold."}}}}}
	before, _ := Marshal(sc)
	if IsStale(sc, strings.Split(body, "\n")) {
		t.Fatal("located quote is stale")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, sc.Path), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if stale, reason, err := sc.IsStale(root); err != nil || stale {
		t.Fatalf("stale=%v reason=%s err=%v", stale, reason, err)
	}
	after, _ := Marshal(sc)
	if !bytes.Equal(before, after) {
		t.Fatal("reader changed recorded ranges")
	}
}
func TestVerifyAnchors_MovedQuoteNoFault(t *testing.T) {
	sc := scWithAnchors(SourceExcerpt{LineStart: 900, LineEnd: 901, Quote: "A rule MUST hold."})
	if v := VerifyAnchors(sc, "prefix\n\nA rule\nMUST hold."); !v.OK() || v.Anchors != 1 {
		t.Fatalf("%+v", v)
	}
}
func TestSchemaV3_Fixtures(t *testing.T) {
	base := "../../../../test/fixtures/sidecars/v3"
	for _, group := range []string{"valid", "invalid"} {
		paths, err := filepath.Glob(filepath.Join(base, group, "*.edikt.yaml"))
		if err != nil || len(paths) == 0 {
			t.Fatalf("fixtures %s: %v %v", group, paths, err)
		}
		for _, path := range paths {
			t.Run(filepath.Base(path), func(t *testing.T) {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				err = ValidateRawAgainstDeclaredSchema(raw)
				if (err == nil) != (group == "valid") {
					t.Fatalf("validation: %v", err)
				}
			})
		}
	}
	a, err := os.ReadFile("schema/gov-sidecar.v3.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../../../../templates/schemas/gov-sidecar.v3.schema.json", "../../../../.edikt/schemas/gov-sidecar.v3.schema.json"} {
		b, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("mirror %s: %v", path, err)
		}
	}
}
func TestSchemaV3_LoadMarshal(t *testing.T) {
	path := "../../../../test/fixtures/sidecars/v3/valid/full.edikt.yaml"
	sc, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.ManualDirectives) != 1 || sc.ManualDirectiveIDs[0] != "ADR-900.M1" {
		t.Fatalf("manual projection: %+v", sc)
	}
	out, err := Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateRawAgainstDeclaredSchema(out); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "ADR-900-example.edikt.yaml")
	if err := os.WriteFile(p, out, 0600); err != nil {
		t.Fatal(err)
	}
	again, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	out2, err := Marshal(again)
	if err != nil || !bytes.Equal(out, out2) {
		t.Fatalf("roundtrip unstable: %v", err)
	}
}

func TestLocate_UnicodeOffsets(t *testing.T) {
	got := Locate("É MUST hold.", "\tpréface\n É\u00a0MUST\n hold.\n")
	want := []Span{{LineStart: 2, LineEnd: 3, CharStart: 9, CharEnd: 22}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestAutoRepair_V3LeavesRanges(t *testing.T) {
	sc := &Sidecar{SchemaVersion: 3, Directives: []Directive{{SourceExcerpts: []SourceExcerpt{{LineStart: 99, LineEnd: 100, Quote: "A rule MUST hold."}}}}}
	before, err := Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	if n := AutoRepairAnchors(sc, []string{"prefix", "A rule", " MUST hold."}); n != 0 {
		t.Fatalf("v3 repaired %d anchors", n)
	}
	after, err := Marshal(sc)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("changed v3: %v", err)
	}
}

func TestMintID_RecordKindsAndSegments(t *testing.T) {
	for _, id := range []string{"ADR-900", "INV-900", "GL-900", "ADR-GOLD-900", "GL-GOLD-900"} {
		t.Run(id, func(t *testing.T) {
			sc := &Sidecar{Path: "docs/" + id + "-example.md", NextRuleSeq: 1, NextManualSeq: 1}
			if got := MintRuleID(sc); got != id+".R1" {
				t.Fatalf("rule %q, want %s.R1", got, id)
			}
			if got := MintManualID(sc); got != id+".M1" {
				t.Fatalf("manual %q, want %s.M1", got, id)
			}
		})
	}
}

func TestMintID_StopsAtFirstNumericSegment(t *testing.T) {
	for _, tc := range []struct{ name, id string }{
		{"ADR-012-2fa-enforcement.md", "ADR-012"},
		{"ADR-030-JSON-only.md", "ADR-030"},
		{"INV-GOLD-001-x.md", "INV-GOLD-001"},
		{"INV-GOLD-001-002.md", "INV-GOLD-001"},
		{"INV-2FA-001-x.md", "INV-2FA-001"},
		{"ADR-012.md", "ADR-012"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, sc := range []*Sidecar{
				{Path: "docs/" + tc.name, NextRuleSeq: 1, NextManualSeq: 1},
				{SourcePath: "docs/" + strings.TrimSuffix(tc.name, ".md") + ".edikt.yaml", NextRuleSeq: 1, NextManualSeq: 1},
			} {
				if got := MintRuleID(sc); got != tc.id+".R1" {
					t.Errorf("rule %q, want %s.R1", got, tc.id)
				}
				if got := MintManualID(sc); got != tc.id+".M1" {
					t.Errorf("manual %q, want %s.M1", got, tc.id)
				}
			}
		})
	}
}

func TestSchemaV3_LegacyManualDecodingUnchanged(t *testing.T) {
	for _, version := range []int{1, 2} {
		for _, manual := range []string{"null", "[true, 42]", "[Callers MUST hold.]"} {
			t.Run(fmt.Sprintf("v%d/%s", version, manual), func(t *testing.T) {
				raw := fmt.Sprintf("schema_version: %d\ntopic: testing\npath: parent.md\nsignals: []\ndirectives: []\nmanual_directives: %s\n", version, manual)
				var old sidecarFields
				if err := yaml.Unmarshal([]byte(raw), &old); err != nil {
					t.Fatal(err)
				}
				var sc Sidecar
				if err := yaml.Unmarshal([]byte(raw), &sc); err != nil {
					t.Fatalf("legacy decode changed: %v", err)
				}
				if !reflect.DeepEqual(sc.ManualDirectives, old.ManualDirectives) {
					t.Fatalf("manual projection changed: %+v", sc)
				}
				var expected bytes.Buffer
				enc := yaml.NewEncoder(&expected)
				enc.SetIndent(2)
				if err := enc.Encode(old); err != nil {
					t.Fatal(err)
				}
				actual, err := Marshal(&sc)
				if err != nil || !bytes.Equal(expected.Bytes(), actual) {
					t.Fatalf("legacy serialization changed: %v\n%s\nwant:\n%s", err, actual, expected.Bytes())
				}
			})
		}
	}
}

func TestSchemaV3_UnknownFieldsRejected(t *testing.T) {
	raw, err := os.ReadFile("../../../../test/fixtures/sidecars/v3/valid/full.edikt.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{string(raw) + "invented: true\n", strings.Replace(string(raw), "  text: Callers MUST retain manual rules.", "  text: Callers MUST retain manual rules.\n  invented: true", 1)} {
		path := filepath.Join(t.TempDir(), "test.edikt.yaml")
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatal("unknown field accepted")
		}
	}
}

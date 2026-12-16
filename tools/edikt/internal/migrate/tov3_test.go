package migrate

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"gopkg.in/yaml.v3"
)

func TestToV3_Cases(t *testing.T) {
	if !reflect.DeepEqual(Cases, []string{"clean", "quote-not-found", "quote-ambiguous", "no-source-sentence"}) {
		t.Fatalf("cases: %v", Cases)
	}
	for _, tc := range []struct {
		name, stem, caseName string
		excluded             bool
		rules, manuals       int
	}{
		{"clean sidecar", "decisions/ADR-701-clean", "clean", false, 3, 1},
		{"quote-not-found", "decisions/ADR-702-missing", "quote-not-found", false, 1, 0},
		{"quote-ambiguous", "decisions/ADR-703-ambiguous", "quote-ambiguous", false, 1, 0},
		{"no-source-sentence", "invariants/INV-701-fallback", "no-source-sentence", false, 1, 0},
		{"guideline", "guidelines/GL-701-clean", "clean", false, 1, 0},
		{"slug guideline", "guidelines/error-handling", "clean", false, 1, 1},
		{"excluded record", "decisions/ADR-704-superseded", "", true, 1, 0},
		{"skeleton", "decisions/ADR-705-skeleton", "no-source-sentence", false, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			fixture := filepath.Join("../../../../test/fixtures/spec027/v2-corpus", tc.stem)
			before, err := os.ReadFile(fixture + ".edikt.yaml")
			if err != nil {
				t.Fatal(err)
			}
			parent, err := os.ReadFile(fixture + ".md")
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, filepath.Base(tc.stem)+".edikt.yaml")
			if err := os.WriteFile(path, before, 0600); err != nil {
				t.Fatal(err)
			}
			mdPath := strings.TrimSuffix(path, ".edikt.yaml") + ".md"
			if err := os.WriteFile(mdPath, parent, 0600); err != nil {
				t.Fatal(err)
			}
			report, err := ToV3(path)
			if err != nil {
				t.Fatal(err)
			}
			if !report.Changed || report.Excluded != tc.excluded {
				t.Fatalf("report: %+v", report)
			}
			if tc.name == "slug guideline" && report.ID != "GL-error-handling" {
				t.Fatalf("slug identity: %q", report.ID)
			}
			sc, err := sidecar.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if sc.NextRuleSeq != tc.rules+1 || sc.NextManualSeq != tc.manuals+1 {
				t.Fatalf("counters: %+v", sc)
			}
			if sc.SchemaVersion != 3 {
				t.Fatal("not v3")
			}
			n := 0
			for _, d := range sc.Directives {
				n++
				if d.ID != fmt.Sprintf("%s.R%d", report.ID, n) {
					t.Fatal(d.ID)
				}
			}
			for _, p := range sc.Prohibitions {
				n++
				if p.ID != fmt.Sprintf("%s.R%d", report.ID, n) {
					t.Fatal(p.ID)
				}
			}
			for i, id := range sc.ManualDirectiveIDs {
				if id != fmt.Sprintf("%s.M%d", report.ID, i+1) {
					t.Fatal(id)
				}
			}
			if tc.excluded {
				if len(report.Rules) != 0 || report.String() != fmt.Sprintf("excluded %s %s\n", report.ID, path) {
					t.Fatalf("excluded: %+v %s", report, report.String())
				}
			} else {
				if len(report.Rules) != tc.rules {
					t.Fatalf("rules: %+v", report)
				}
				for _, r := range report.Rules {
					if r.Case != tc.caseName {
						t.Fatalf("case: %+v", r)
					}
				}
				if (tc.caseName != "clean") != (report.String() != "") {
					t.Fatalf("output: %q", report.String())
				}
			}
			after, _ := os.ReadFile(path)
			assertV3OnlyAdditions(t, before, after)
			assertV3FixtureBytes(t, before, after)
			for _, d := range sc.Directives {
				wantCarried := tc.caseName == "quote-not-found" || tc.caseName == "quote-ambiguous"
				if d.Carried != wantCarried {
					t.Fatalf("carried: %+v", d)
				}
			}
			again, err := ToV3(path)
			if err != nil {
				t.Fatal(err)
			}
			final, _ := os.ReadFile(path)
			if again.Changed || !bytes.Equal(after, final) || report.String() != again.String() {
				t.Fatalf("second run: %+v %q", again, again.String())
			}
			mdAfter, _ := os.ReadFile(mdPath)
			if !bytes.Equal(parent, mdAfter) {
				t.Fatal("parent changed")
			}
			fi, _ := os.Stat(path)
			if fi.Mode().Perm() != 0600 {
				t.Fatal("mode changed")
			}
		})
	}
}

func assertV3OnlyAdditions(t *testing.T, before, after []byte) {
	t.Helper()
	var a, b map[string]any
	if err := yaml.Unmarshal(before, &a); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(after, &b); err != nil {
		t.Fatal(err)
	}
	b["schema_version"] = 2
	delete(b, "next_rule_seq")
	delete(b, "next_manual_seq")
	for _, key := range []string{"directives", "prohibitions"} {
		list, _ := b[key].([]any)
		for _, item := range list {
			m := item.(map[string]any)
			delete(m, "id")
			delete(m, "carried")
		}
	}
	if list, ok := b["manual_directives"].([]any); ok {
		for i, item := range list {
			list[i] = item.(map[string]any)["text"]
		}
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("non-added fields changed:\nbefore: %s\nafter: %s", before, after)
	}
}

func TestToV3_Formatting(t *testing.T) {
	for _, tc := range []struct{ name, raw string }{
		{"flow", `# keep flow spacing
{schema_version: 2, topic: migration, path: ADR-801-flow.md, signals: [migration], directives: [{text: Rule MUST hold., source_excerpts: [{line_start: 5, line_end: 5, quote: Rule MUST hold.}]}], manual_directives: ['Manual: keep it.', Plain rule, Multi-line
  flow scalar]}`},
		{"manual scalars", `schema_version: 2
topic: migration
path: ADR-801-flow.md
signals: [migration]
directives: []
manual_directives:
  - Plain text, with punctuation:and words # comment
  - "Escaped \"quoted\" text."
    # Keep this separate comment.
  - |-
    Multiline literal.
    Second line.
  - >-
    Folded
    text.
  - Multi-line plain
    continuation here.
`},
		{"manual literal with significant spaces", strings.ReplaceAll(`schema_version: 2
topic: migration
path: ADR-801-flow.md
signals: [migration]
directives: []
manual_directives:
  - |-
    Workers MUST stop.
    <spaces>
    Readers MUST wait.
`, "<spaces>", "  ")},
		{"crlf", strings.ReplaceAll(`schema_version: 2
topic: migration
path: ADR-801-flow.md
signals: [migration]
directives:
  - text: Rule MUST hold.
    source_excerpts:
      - {line_start: 5, line_end: 5, quote: Rule MUST hold.}
manual_directives:
  - Manual rule.
`, "\n", "\r\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "ADR-801-flow.edikt.yaml")
			if err := os.WriteFile(path, []byte(tc.raw), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "ADR-801-flow.md"), []byte("# Title\n\n**Status:** Accepted\n\nRule MUST hold.\n"), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := ToV3(path); err != nil {
				t.Fatal(err)
			}
			after, _ := os.ReadFile(path)
			assertV3OnlyAdditions(t, []byte(tc.raw), after)
			if _, err := sidecar.Load(path); err != nil {
				t.Fatal(err)
			}
			if _, err := ToV3(path); err != nil {
				t.Fatal(err)
			}
			again, _ := os.ReadFile(path)
			if !bytes.Equal(after, again) {
				t.Fatal("second run changed bytes")
			}
		})
	}
}

func TestToV3_PriorityAndExclusions(t *testing.T) {
	for _, tc := range []struct {
		name, extra, quotes, body, want string
		excluded                        bool
	}{
		{"all anchors", "", "Absent quote.|Repeated quote.", "Repeated quote.\nRepeated quote.", "quote-ambiguous", false},
		{"second missing", "", "Rule MUST hold.|Absent quote.", "Rule MUST hold.", "quote-not-found", false},
		{"migration skip", "migration: skip\n", "Absent quote.", "Different prose.", "", true},
		{"proposed", "status: proposed\n", "Absent quote.", "Different prose.", "", true},
		{"rejected", "status: rejected\n", "Absent quote.", "Different prose.", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "ADR-801-test.edikt.yaml")
			parent := "---\nstatus: accepted\n" + tc.extra + "---\n# Title\n" + tc.body
			if tc.name == "proposed" || tc.name == "rejected" {
				parent = strings.Replace(parent, "status: accepted\n", "", 1)
			}
			if err := os.WriteFile(strings.TrimSuffix(path, ".edikt.yaml")+".md", []byte(parent), 0644); err != nil {
				t.Fatal(err)
			}
			// Deliberately put prohibitions first: automatic identities still mint
			// directives, then prohibitions, using a single counter.
			raw := `schema_version: 2
topic: migration
path: ADR-801-test.md
signals: [migration]
prohibitions:
  - text: Rule MUST NOT fail.
    source_excerpts:
      - {line_start: 5, line_end: 5, quote: Absent quote.}
directives:
  - text: Rule MUST hold.
    source_excerpts:
`
			for _, q := range strings.Split(tc.quotes, "|") {
				raw += "      - {line_start: 5, line_end: 5, quote: " + q + "}\n"
			}
			if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
				t.Fatal(err)
			}
			r, err := ToV3(path)
			if err != nil {
				t.Fatal(err)
			}
			if r.Excluded != tc.excluded {
				t.Fatal(r)
			}
			if !tc.excluded && (r.Rules[0].Case != tc.want || r.Rules[0].ID != "ADR-801.R1" || r.Rules[1].ID != "ADR-801.R2") {
				t.Fatal(r)
			}
			if tc.excluded && (len(r.Rules) != 0 || !strings.HasPrefix(r.String(), "excluded ")) {
				t.Fatal(r)
			}
			after, _ := os.ReadFile(path)
			assertV3OnlyAdditions(t, []byte(raw), after)
		})
	}
}

// This independent inverse checks source bytes as well as decoded YAML. A
// semantic round trip alone would miss quote, whitespace and comment churn.
func assertV3FixtureBytes(t *testing.T, before, after []byte) {
	t.Helper()
	text := regexp.MustCompile(`(?m)^next_(?:rule|manual)_seq: [0-9]+\n`).ReplaceAllString(string(after), "")
	text = strings.Replace(text, "schema_version: 3", "schema_version: 2", 1)
	parts := strings.SplitN(text, "manual_directives:\n", 2)
	auto := regexp.MustCompile(`(?m)^  - id: [^\n]+\n(?:    carried: true\n)?    `)
	parts[0] = auto.ReplaceAllString(parts[0], "  - ")
	if len(parts) == 2 {
		manual := regexp.MustCompile(`(?m)^  - id: [^\n]+\n    text: `)
		parts[1] = manual.ReplaceAllString(parts[1], "  - ")
	}
	restored := strings.Join(parts, "manual_directives:\n")
	if restored != string(before) {
		t.Fatalf("unrelated bytes changed:\n%s", after)
	}
}

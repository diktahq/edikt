package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/migrate"
)

func TestDoctor_RuleSourceMissing(t *testing.T) {
	t.Run("migrated quote-not-found", func(t *testing.T) {
		root := scaffoldProject(t)
		stem := "decisions/ADR-702-missing"
		fixture := "../../../test/fixtures/spec027/v2-corpus/" + stem
		rel := "docs/architecture/" + stem
		for _, suffix := range []string{".md", ".edikt.yaml"} {
			raw, err := os.ReadFile(fixture + suffix)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, rel+suffix), strings.ReplaceAll(string(raw), stem+".md", rel+".md"))
		}
		report, err := migrate.ToV3(filepath.Join(root, rel+".edikt.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(report.String(), "quote-not-found ADR-702.R1") {
			t.Fatal(report)
		}
		var out bytes.Buffer
		errs, warns, ran := runSidecarChecks(root, &out)
		if !ran || errs != 0 || warns != 1 || !strings.Contains(out.String(), "rule-source-missing ADR-702.R1") {
			t.Fatalf("errs=%d warns=%d ran=%v: %s", errs, warns, ran, &out)
		}
	})

	for _, tc := range []struct {
		name, body, status   string
		carried, warn, drift bool
	}{
		{"doubled", "The rule MUST hold.\nThe rule MUST hold.", "Accepted", false, true, false},
		{"carried absent", "Different prose.", "Accepted", true, true, false},
		{"carried empty", "Different prose.", "Accepted", true, true, true},
		{"current carried", "The rule MUST hold.\nSecond anchor.", "Accepted", true, false, false},
		{"superseded", "The rule MUST hold.\nThe rule MUST hold.", "Superseded", false, false, false},
		{"proposed", "The rule MUST hold.\nThe rule MUST hold.", "Proposed", false, false, false},
		{"deleted", "Different prose.", "Accepted", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := scaffoldProject(t)
			rel := "docs/architecture/decisions/ADR-900-test.md"
			writeFile(t, filepath.Join(root, rel), "# Title\n\n**Status:** "+tc.status+"\n\n"+tc.body+"\n")
			raw := `schema_version: 3
topic: testing
path: ` + rel + `
next_rule_seq: 3
next_manual_seq: 1
signals: [testing]
directives:
  - id: ADR-900.R1
    text: "The rule MUST hold. (ref: ADR-900)"
    source_excerpts:
      - {line_start: 5, line_end: 5, quote: The rule MUST hold.}
prohibitions:
  - id: ADR-900.R2
    text: "The rule MUST NOT fail. (ref: ADR-900)"
    source_excerpts:
      - {line_start: 5, line_end: 5, quote: The rule MUST hold.}
`
			if tc.carried {
				raw = strings.ReplaceAll(raw, "    text:", "    carried: true\n    text:")
			}
			if tc.name == "carried empty" {
				raw = strings.ReplaceAll(raw, "quote: The rule MUST hold.", `quote: "  "`)
			}
			if tc.name == "current carried" {
				raw = strings.ReplaceAll(raw, "    source_excerpts:\n", "    source_excerpts:\n      - {line_start: 6, line_end: 6, quote: Second anchor.}\n")
			}
			writeFile(t, filepath.Join(root, strings.TrimSuffix(rel, ".md")+".edikt.yaml"), raw)
			var out bytes.Buffer
			errs, warns, _ := runSidecarChecks(root, &out)
			if got := strings.Contains(out.String(), "rule-source-missing ADR-900.R1"); got != tc.warn {
				t.Fatalf("warning=%v want %v: %s", got, tc.warn, &out)
			}
			if tc.warn && (warns != 2 || strings.Count(out.String(), "/edikt:adr:compile ADR-900") != 2 || !strings.Contains(out.String(), "rule-source-missing ADR-900.R2")) {
				t.Fatalf("missing per-rule warnings: %s", &out)
			}
			if got := strings.Contains(out.String(), "ERROR: ANCHOR DRIFT"); got != tc.drift {
				t.Fatalf("drift=%v want %v (errs %d): %s", got, tc.drift, errs, &out)
			}
		})
	}
	for _, tc := range []struct {
		path, command string
	}{
		{"docs/guidelines/error-handling.md", "/edikt:guideline:compile error-handling"},
		{"docs/guidelines/GL-900-verify.md", "/edikt:guideline:compile GL-900-verify"},
		{"docs/architecture/decisions/ADR-GOLD-001-test.md", "/edikt:adr:compile ADR-GOLD-001"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			root := scaffoldProject(t)
			writeFile(t, filepath.Join(root, tc.path), "# Title\n\n**Status:** Accepted\n\nThe rule MUST hold.\nThe rule MUST hold.\n")
			writeFile(t, filepath.Join(root, strings.TrimSuffix(tc.path, ".md")+".edikt.yaml"), `schema_version: 2
topic: testing
path: `+tc.path+`
signals: [testing]
directives:
  - text: "The rule MUST hold."
    source_excerpts:
      - {line_start: 5, line_end: 5, quote: The rule MUST hold.}
`)
			var out bytes.Buffer
			errs, warns, ran := runSidecarChecks(root, &out)
			if !ran || errs != 0 || warns != 1 || !strings.Contains(out.String(), "WARN: rule-source-missing ") {
				t.Fatalf("expected one source-missing warning, got errs=%d warns=%d ran=%v: %s", errs, warns, ran, &out)
			}
			if !strings.Contains(out.String(), "run "+tc.command+"\n") {
				t.Fatalf("missing full compile command %q: %s", tc.command, &out)
			}
		})
	}
}

func TestDoctor_RuleIDFailures(t *testing.T) {
	root := scaffoldProject(t)
	rel := "docs/architecture/decisions/ADR-900-test.md"
	validMd(t, root, rel)
	raw := strings.Replace(validSidecar(rel), "schema_version: 1", "schema_version: 3\nnext_rule_seq: 1\nnext_manual_seq: 1", 1)
	raw = strings.Replace(raw, "    source_excerpt:\n      line_start: 3\n      line_end: 3\n      quote:", "    source_excerpts:\n      - line_start: 3\n        line_end: 3\n        quote:", 1)
	raw = strings.Replace(raw, "  - text:", "  - id: ADR-900.R1\n    text:", 1)
	// A duplicate introduced by a merge, plus a stale counter.
	raw += "prohibitions:\n  - id: ADR-900.R1\n    text: \"Hooks MUST NOT fail. (ref: ADR-900)\"\n    source_excerpts:\n      - {line_start: 3, line_end: 3, quote: Hooks must emit JSON.}\n"
	writeFile(t, filepath.Join(root, strings.TrimSuffix(rel, ".md")+".edikt.yaml"), raw)
	var out bytes.Buffer
	errs, ran := runRuleIDCheck(root, &out)
	if !ran || errs != 2 || !strings.Contains(out.String(), "rule-id-duplicate ADR-900.R1") || !strings.Contains(out.String(), "next_rule_seq") {
		t.Fatalf("errs=%d ran=%v: %s", errs, ran, &out)
	}
}

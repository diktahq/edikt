package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"gopkg.in/yaml.v3"
)

// `suppressed_directives` was READABLE AND UNWRITABLE: five places in the
// binary subtract it at render time, the compile command documents the merge
// formula that uses it, and its own misuse warning says "use
// suppressed_directives instead" — while no verb could write one.
//
// The case that matters is not hypothetical. An accepted ADR is refined by a
// later accepted ADR that withdraws one clause. The parent is immutable, so
// the extractor keeps emitting the withdrawn directive: two active directives
// requiring opposite things, and the documented remedy could not be performed.
// The only way through was hand-editing the sidecar YAML, which is what the
// enrich command's own rationale exists to prevent — and the first attempt at
// it broke the file on an apostrophe.

func runSuppress(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return runCmd(t, append([]string{"sidecar", "suppress-directive"}, args...)...)
}

func sidecarWithDirective(t *testing.T, dir, text string) string {
	t.Helper()
	body := "schema_version: 2\n" +
		"topic: testing\n" +
		"path: docs/architecture/decisions/ADR-900-x.md\n" +
		"signals: []\n" +
		"directives:\n" +
		"  - text: " + yamlQuote(text) + "\n" +
		"    source_excerpts:\n" +
		"      - line_start: 1\n" +
		"        line_end: 1\n" +
		"        quote: " + yamlQuote(text) + "\n"
	return writeTempSidecar(t, dir, "ADR-900-x", body)
}

const withdrawn = "Hooks MUST shell out to python3 for JSON. (ref: ADR-900)"

func TestSuppressDirective_WritesTheSuppressionWithItsReason(t *testing.T) {
	p := sidecarWithDirective(t, t.TempDir(), withdrawn)

	out, err := runSuppress(t, "--path", p, "--text", withdrawn, "--reason", "withdrawn by ADR-901, which forbids shelling out")
	if err != nil {
		t.Fatalf("suppression must succeed: %v\n%s", err, out)
	}
	sc, lerr := sidecar.Load(p)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(sc.SuppressedDirectives) != 1 || sc.SuppressedDirectives[0] != withdrawn {
		t.Fatalf("the exact text must be recorded, got %+v", sc.SuppressedDirectives)
	}
	// The directive itself is untouched: the parent is immutable and the
	// extractor will emit it again. Suppression subtracts at render time.
	if len(sc.Directives) != 1 {
		t.Fatalf("suppression must not delete the directive, got %d", len(sc.Directives))
	}
	// THE REASON IS NOT IN THE SIDECAR, and that is deliberate:
	// suppressed_directives is a list of strings and the schema is closed, so
	// a reason field is a schema change and a schema change is an ADR. The
	// decision is recorded where this project already records a human's
	// decision about a sidecar — beside the approval diffs — so the record
	// exists today and the sidecar keeps the shape every reader handles.
	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), "ADR-901") {
		t.Errorf("the reason must NOT be written into the sidecar (the schema has no field for it):\n%s", raw)
	}
	recDir := filepath.Join(filepath.Dir(p), SuppressionRecordDir)
	found := ""
	if entries, derr := os.ReadDir(recDir); derr == nil {
		for _, e := range entries {
			b, _ := os.ReadFile(filepath.Join(recDir, e.Name()))
			if strings.Contains(string(b), "ADR-901") && strings.Contains(string(b), withdrawn) {
				found = e.Name()
			}
		}
	}
	if found == "" {
		t.Errorf("the reason must be recorded under %s so a reader knows which record withdrew it", SuppressionRecordDir)
	}
}

// Exact-string match, and a miss is a refusal: a suppression that matches
// nothing is already a compile warning, so writing one is writing a defect.
func TestSuppressDirective_RefusesWhenNoDirectiveMatches(t *testing.T) {
	p := sidecarWithDirective(t, t.TempDir(), withdrawn)
	out, err := runSuppress(t, "--path", p, "--text", "Hooks MUST NOT shell out.", "--reason", "typo in the text")
	if err == nil {
		t.Fatalf("a text matching no directive must be refused:\n%s", out)
	}
	combined := out + " " + err.Error()
	if !strings.Contains(combined, "no directive") && !strings.Contains(combined, "matches") {
		t.Errorf("the refusal must say the text matched nothing:\n%s", combined)
	}
	sc, _ := sidecar.Load(p)
	if len(sc.SuppressedDirectives) != 0 {
		t.Errorf("a refused suppression must write nothing")
	}
}

func TestSuppressDirective_NoMatchSamplesDirectivesAndProhibitions(t *testing.T) {
	p := sidecarWithDirective(t, t.TempDir(), withdrawn)
	const prohibition = "MUST NOT use the retired transport."
	addSuppressionTestEntry(t, p, "prohibitions", prohibition)
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	out, err := runSuppress(t, "--path", p, "--text", "no exact match", "--reason", "find the exact rule")
	if err == nil {
		t.Fatalf("a miss must be refused:\n%s", out)
	}
	combined := out + " " + err.Error()
	for _, want := range []string{withdrawn, prohibition, "exact string comparison"} {
		if !strings.Contains(combined, want) {
			t.Errorf("no-match error must help locate the exact rule; missing %q:\n%s", want, combined)
		}
	}
	after, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Error("a no-match refusal must leave the sidecar byte-intact")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), SuppressionRecordDir)); !os.IsNotExist(err) {
		t.Errorf("a no-match refusal must not create reason records: %v", err)
	}
}

func TestSuppressDirective_RefusesADuplicate(t *testing.T) {
	p := sidecarWithDirective(t, t.TempDir(), withdrawn)
	if _, err := runSuppress(t, "--path", p, "--text", withdrawn, "--reason", "first"); err != nil {
		t.Fatal(err)
	}
	out, err := runSuppress(t, "--path", p, "--text", withdrawn, "--reason", "second")
	if err == nil {
		t.Fatalf("a duplicate suppression must be refused:\n%s", out)
	}
	sc, _ := sidecar.Load(p)
	if len(sc.SuppressedDirectives) != 1 {
		t.Fatalf("the duplicate must not be appended, got %+v", sc.SuppressedDirectives)
	}
}

// A reason is not optional: the whole point of the record is that a later
// reader knows which record withdrew the clause.
func TestSuppressDirective_RefusesWithoutAReason(t *testing.T) {
	p := sidecarWithDirective(t, t.TempDir(), withdrawn)
	if out, err := runSuppress(t, "--path", p, "--text", withdrawn); err == nil {
		t.Fatalf("a suppression with no reason must be refused:\n%s", out)
	}
}

// The apostrophe case, which is how the hand-edit broke: the writer is the
// YAML marshaller, so quoting is not the author's problem.
func TestSuppressDirective_HandlesQuotesAndApostrophes(t *testing.T) {
	text := "A hook's payload MUST NOT be \"trusted\" input. (ref: ADR-900)"
	p := sidecarWithDirective(t, t.TempDir(), text)
	if out, err := runSuppress(t, "--path", p, "--text", text, "--reason", "withdrawn by ADR-901's clause 3"); err != nil {
		t.Fatalf("an apostrophe must not break the write: %v\n%s", err, out)
	}
	sc, lerr := sidecar.Load(p)
	if lerr != nil {
		t.Fatalf("the file must still parse: %v", lerr)
	}
	if len(sc.SuppressedDirectives) != 1 || sc.SuppressedDirectives[0] != text {
		t.Fatalf("the text must round-trip exactly, got %+v", sc.SuppressedDirectives)
	}
}

// A missing sidecar is exit 2, matching add-manual-directive's contract.
func TestSuppressDirective_MissingSidecarIsExitTwo(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "ADR-999-x.edikt.yaml")
	out, err := runSuppress(t, "--path", missing, "--text", withdrawn, "--reason", "x")
	if err == nil {
		t.Fatalf("a missing sidecar must be refused:\n%s", out)
	}
}

func addSuppressionTestEntry(t *testing.T, path, list, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := f.WriteString(list + ":\n  - text: " + yamlQuote(text) + "\n" +
		"    source_excerpts:\n      - line_start: 1\n        line_end: 1\n        quote: " + yamlQuote(text) + "\n")
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("append fixture: %v, close: %v", writeErr, closeErr)
	}
}

func TestSuppressDirective_ProhibitionIsRecordedAndNotCompiled(t *testing.T) {
	root := t.TempDir()
	const text = "MUST NOT use the retired transport."
	p := sidecarWithDirective(t, root, "The active transport MUST remain available.")
	addSuppressionTestEntry(t, p, "prohibitions", text)
	// A declared scope keeps this topic on the rules-file compile path.
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("paths: [\"src/**/*.go\"]\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	compileTopic := func() string {
		t.Helper()
		sc, err := sidecar.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		_, err = phaseb.Merge(root, []sidecar.Pair{{ArtifactID: "ADR-900", SidecarPath: p, Sidecar: sc}}, phaseb.Options{})
		if err != nil {
			t.Fatal(err)
		}
		body, err := os.ReadFile(filepath.Join(root, ".claude", "rules", "governance", "testing.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	if !strings.Contains(compileTopic(), text) {
		t.Fatal("control: prohibition must compile before suppression")
	}
	if out, err := runSuppress(t, "--path", p, "--text", text, "--reason", "transport retired"); err != nil {
		t.Fatalf("suppress prohibition: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var stored struct {
		SuppressedProhibitions []string              `yaml:"suppressed_prohibitions"`
		Prohibitions           []sidecar.Prohibition `yaml:"prohibitions"`
	}
	if err := yaml.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored.SuppressedProhibitions) != 1 || stored.SuppressedProhibitions[0] != text || len(stored.Prohibitions) != 1 {
		t.Fatalf("suppression must be recorded without deleting the prohibition: %+v", stored)
	}
	if err := sidecar.ValidateRawAgainstDeclaredSchema(raw); err != nil {
		t.Fatalf("suppressed sidecar must satisfy its schema: %v", err)
	}
	if body := compileTopic(); strings.Contains(body, text) || !strings.Contains(body, "active transport") {
		t.Fatalf("compile must drop only the suppressed prohibition:\n%s", body)
	}
	entries, err := os.ReadDir(filepath.Join(root, SuppressionRecordDir))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one reason record, got %v: %v", entries, err)
	}
	record, err := os.ReadFile(filepath.Join(root, SuppressionRecordDir, entries[0].Name()))
	if err != nil || !strings.Contains(string(record), text) || !strings.Contains(string(record), "transport retired") {
		t.Fatalf("reason record must explain the prohibition: %s, %v", record, err)
	}
}

func TestSuppressDirective_RefusesAmbiguousText(t *testing.T) {
	for _, list := range []string{"both", "directives", "prohibitions"} {
		t.Run(list, func(t *testing.T) {
			p := sidecarWithDirective(t, t.TempDir(), withdrawn)
			if list == "both" {
				addSuppressionTestEntry(t, p, "prohibitions", withdrawn)
			} else {
				sc, err := sidecar.Load(p)
				if err != nil {
					t.Fatal(err)
				}
				if list == "directives" {
					sc.Directives = append(sc.Directives, sc.Directives[0])
				} else {
					d := sc.Directives[0]
					sc.Directives = nil
					sc.Prohibitions = []sidecar.Prohibition{{Text: d.Text, SourceExcerpts: d.SourceExcerpts}, {Text: d.Text, SourceExcerpts: d.SourceExcerpts}}
				}
				raw, err := sidecar.Marshal(sc)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, raw, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			out, err := runSuppress(t, "--path", p, "--text", withdrawn, "--reason", "ambiguous")
			if !isExitCode(err, 3) || !strings.Contains(out, "ambiguous") || !strings.Contains(out, "directives") || !strings.Contains(out, "prohibitions") {
				t.Errorf("must refuse and name the ambiguous lists with exit 3: %v\n%s", err, out)
			}
			after, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Error("ambiguous suppression changed sidecar")
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(p), SuppressionRecordDir)); !os.IsNotExist(err) {
				t.Errorf("ambiguous suppression wrote a reason record: %v", err)
			}
		})
	}
}

func TestSuppressDirective_SameSecondKeepsDistinctReasons(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := sidecarWithDirective(t, t.TempDir(), withdrawn)
		sc, err := sidecar.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		second := "A second directive MUST remain auditable."
		d := sc.Directives[0]
		d.Text = second
		sc.Directives = append(sc.Directives, d)
		raw, err := sidecar.Marshal(sc)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		oldPath, oldText, oldReason := suppressPath, suppressText, suppressReason
		defer func() { suppressPath, suppressText, suppressReason = oldPath, oldText, oldReason }()
		start := time.Now()
		for _, text := range []string{withdrawn, second} {
			suppressPath, suppressText, suppressReason = p, text, "withdrawn: "+text
			if err := runSuppressDirective(suppressDirectiveCmd, nil); err != nil {
				t.Fatal(err)
			}
		}
		if !time.Now().Equal(start) {
			t.Fatal("fixture did not suppress in the same second")
		}
		entries, err := os.ReadDir(filepath.Join(filepath.Dir(p), SuppressionRecordDir))
		if err != nil || len(entries) != 2 {
			t.Fatalf("two suppressions must leave two distinct reason records, got %v: %v", entries, err)
		}
		texts := map[string]bool{}
		for _, e := range entries {
			raw, err := os.ReadFile(filepath.Join(filepath.Dir(p), SuppressionRecordDir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			var r suppressionRecord
			if err := yaml.Unmarshal(raw, &r); err != nil {
				t.Fatal(err)
			}
			texts[r.DirectiveText] = true
		}
		if !texts[withdrawn] || !texts[second] {
			t.Fatalf("a reason record was lost: %v", texts)
		}
	})
}

func TestSuppressDirective_ExistingReasonRecordIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := sidecarWithDirective(t, t.TempDir(), withdrawn)
		before, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		oldPath, oldText, oldReason := suppressPath, suppressText, suppressReason
		defer func() { suppressPath, suppressText, suppressReason = oldPath, oldText, oldReason }()
		suppressPath, suppressText, suppressReason = p, withdrawn, "first reason"
		if err := runSuppressDirective(suppressDirectiveCmd, nil); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(filepath.Dir(p), SuppressionRecordDir)
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			t.Fatalf("reason record: %v, %v", entries, err)
		}
		recordPath := filepath.Join(dir, entries[0].Name())
		recordBefore, err := os.ReadFile(recordPath)
		if err != nil {
			t.Fatal(err)
		}
		// Recreate an unsuppressed sidecar while keeping the existing audit record.
		if err := os.WriteFile(p, before, 0o644); err != nil {
			t.Fatal(err)
		}
		suppressReason = "replacement reason"
		if err := runSuppressDirective(suppressDirectiveCmd, nil); err == nil || !strings.Contains(err.Error(), "exist") {
			t.Errorf("existing reason record must cause a refusal: %v", err)
		}
		recordAfter, err := os.ReadFile(recordPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(recordBefore) != string(recordAfter) {
			t.Error("existing reason record was overwritten")
		}
		after, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) {
			t.Error("record collision must not write suppression")
		}
	})
}

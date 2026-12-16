package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func recordText(id, status, section, body string) string {
	return "---\nid: " + id + "\nstatus: " + status + "\ntitle: Fixture\n---\n# " + id + "\n\n## " + section + "\n\n" + body + "\n"
}

func routingFixture(t *testing.T) (string, Base, string, []ChangedFile) {
	t.Helper()
	r := repo(t)
	put(t, r, ".edikt/config.yaml", "paths:\n  decisions: rules/adr\n  invariants: rules/inv\n  guidelines: rules/gl\n")
	for _, id := range []string{"INV-001", "INV-002", "INV-003"} {
		put(t, r, "rules/inv/"+id+".md", recordText(id, "active", "Statement", "Keep the original constraint."))
	}
	for _, id := range []string{"ADR-001", "ADR-002"} {
		put(t, r, "rules/adr/"+id+".md", recordText(id, "accepted", "Decision", "Code MUST retain the original contract."))
	}
	put(t, r, "rules/adr/ADR-001.edikt.yaml", "paths: ['src/**/*.go']\n")
	put(t, r, "rules/adr/ADR-002.edikt.yaml", "paths: ['other/**']\n")
	put(t, r, "rules/adr/ADR-003.md", "---\nid: ADR-003\nstatus: superseded\nsuperseded_by: ADR-001\n---\n## Decision\nNever deliver this retired sentence.\n")
	put(t, r, "rules/adr/ADR-004.md", recordText("ADR-004", "proposed", "Decision", "MUST not govern."))
	put(t, r, "rules/gl/GL-001.md", recordText("GL-001", "active", "Guidance", "Code SHOULD remain clear."))
	put(t, r, "rules/gl/GL-001.edikt.yaml", "paths: ['src/**']\n")
	put(t, r, "src/a.go", "old\n")
	a := save(t, r)
	tg(t, r, "symbolic-ref", "HEAD", "refs/heads/feature")
	tg(t, r, "update-ref", "HEAD", a)
	put(t, r, "rules/inv/INV-002.md", recordText("INV-002", "active", "Statement", "WEAKENED constraint."))
	put(t, r, "rules/adr/ADR-005.md", recordText("ADR-005", "accepted", "Decision", "New rule MUST not govern itself."))
	put(t, r, "rules/adr/ADR-001.edikt.yaml", "paths: ['never/**']\n")
	put(t, r, ".edikt/config.yaml", "paths:\n  invariants: elsewhere\n")
	save(t, r, a)
	put(t, r, "rules/inv/INV-001.md", recordText("INV-001", "active", "Statement", "UNCOMMITTED text."))
	put(t, r, ".edikt/review-waivers.yaml", "waivers: []\n")
	put(t, r, "src/a.go", "new\n")
	b, tree := base(t, r), snap(t, r)
	changed, err := ChangedFiles(r, b.Tree, tree)
	if err != nil {
		t.Fatal(err)
	}
	return r, b, tree, changed
}

// Mutation checked: reading HEAD instead of RecordsTree failed base-INV-002,
// full, and index; base-INV-001 and pointers stayed green. Restored afterward.
func TestRouteRecords(t *testing.T) {
	isolate(t)
	r, b, _, changed := routingFixture(t)
	got, err := RouteRecords(r, b, changed)
	if err != nil {
		t.Fatal(err)
	}
	full, indexed, pointers := []string{}, []string{}, []string{}
	for _, rec := range got.Records {
		t.Run("base-"+rec.ID, func(t *testing.T) {
			if strings.Contains(rec.Text, "UNCOMMITTED") || strings.Contains(rec.Text, "WEAKENED") {
				t.Fatalf("non-base text: %+v", rec)
			}
		})
		switch {
		case rec.SupersededBy != "":
			pointers = append(pointers, rec.ID+": superseded by "+rec.SupersededBy)
		case rec.Full:
			full = append(full, rec.ID)
		default:
			indexed = append(indexed, rec.ID)
		}
	}
	slices.Sort(full)
	t.Run("full", func(t *testing.T) {
		if !slices.Equal(full, []string{"ADR-001", "GL-001", "INV-001", "INV-002", "INV-003"}) {
			t.Fatalf("full %v", full)
		}
	})
	t.Run("index", func(t *testing.T) {
		if !slices.Equal(indexed, []string{"ADR-002"}) {
			t.Fatalf("index %v", indexed)
		}
	})
	t.Run("pointers", func(t *testing.T) {
		if !slices.Equal(pointers, []string{"ADR-003: superseded by ADR-001"}) {
			t.Fatalf("pointers %v", pointers)
		}
	})
	for _, p := range []string{"rules/inv/INV-001.md", "rules/inv/INV-002.md", "rules/adr/ADR-005.md", "rules/adr/ADR-001.edikt.yaml", ".edikt/config.yaml", ".edikt/review-waivers.yaml"} {
		if !slices.Contains(got.RuleEdits, p) {
			t.Fatalf("rule edit missing: %s in %v", p, got.RuleEdits)
		}
	}
	run := renderFixture(t, RenderInput{RunID: "routing", Records: got, BudgetTokens: 100000})
	if !strings.Contains(run.Index["ADR-002"], "S") || !strings.Contains(run.Prompt, "this change edits the rules") || strings.Contains(run.Prompt, "Never deliver this retired sentence") {
		t.Fatalf("bad rendered routing: %+v", run)
	}
}

func TestRouteRecordsWholeDocument(t *testing.T) {
	isolate(t)
	r, b, _, changed := routingFixture(t)
	routed, err := RouteRecords(r, b, changed)
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range routed.Records {
		if rec.SupersededBy != "" {
			continue
		}
		if rec.Text != read(t, r, b.RecordsTree, rec.Path) {
			t.Fatalf("original document not retained: %s", rec.ID)
		}
	}
	run := renderFixture(t, RenderInput{Records: routed})
	if !strings.Contains(run.Prompt, "status: active\n") {
		t.Fatal("frontmatter context omitted")
	}
	for _, s := range run.Sentences {
		if strings.HasPrefix(s.Text, "status:") || strings.HasPrefix(s.Text, "title:") {
			t.Fatalf("frontmatter numbered: %+v", s)
		}
	}
}

// Mutation checked with TestRouteRecords: replacing RecordsTree with HEAD
// failed base-INV-002 while base-INV-001 stayed green. Restored afterward.
func TestRecordsFromDiffBase(t *testing.T) { TestRouteRecords(t) }

func TestRecordsFromDiffBaseEmpty(t *testing.T) {
	isolate(t)
	r, _, tree, changed := routingFixture(t)
	empty := tg(t, r, "hash-object", "-t", "tree", os.DevNull)
	head := tg(t, r, "rev-parse", "HEAD")
	// Empty-base config uses defaults, so put HEAD's same record/sidecar
	// corpus under the default paths as well, without copying working edits.
	files, err := ListAt(r, head)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range files {
		for old, dir := range map[string]string{"rules/adr/": "docs/architecture/decisions/", "rules/inv/": "docs/architecture/invariants/", "rules/gl/": "docs/guidelines/"} {
			if strings.HasPrefix(p, old) {
				put(t, r, dir+strings.TrimPrefix(p, old), read(t, r, head, p))
			}
		}
	}
	save(t, r, head)
	head = tg(t, r, "rev-parse", "HEAD")
	got, err := RouteRecords(r, Base{Tree: empty, Empty: true, RecordsTree: head}, changed)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.RuleEdits) != 0 || len(got.Records) != 8 {
		t.Fatalf("empty base routing: %+v; snapshot %s", got, tree)
	}
	seen := map[string]Record{}
	for _, rec := range got.Records {
		seen[rec.ID] = rec
		if strings.Contains(rec.Text, "UNCOMMITTED") {
			t.Fatal("working edit governed empty-base review")
		}
	}
	for _, id := range []string{"INV-001", "INV-002", "INV-003"} {
		if !seen[id].Full {
			t.Fatalf("HEAD invariant not full: %s", id)
		}
	}
	if !strings.Contains(seen["INV-002"].Text, "WEAKENED") || seen["ADR-005"].ID == "" {
		t.Fatal("empty base did not use HEAD's committed corpus")
	}
	run := renderFixture(t, RenderInput{Records: got})
	if strings.Contains(run.Prompt, "this change edits the rules") {
		t.Fatal("empty base listed edits to rules")
	}
	put(t, r, "docs/architecture/invariants/INV-001.md", "uncommitted")
	again, err := RouteRecords(r, Base{Tree: empty, Empty: true, RecordsTree: head}, changed)
	if err != nil || !reflect.DeepEqual(again, got) {
		t.Fatalf("HEAD source changed: %+v %v", again, err)
	}
}

func TestHiddenFromReviewStagedOldIgnore(t *testing.T) {
	isolate(t)
	for _, fresh := range []bool{false, true} {
		t.Run(map[bool]string{false: "old", true: "new"}[fresh], func(t *testing.T) {
			r := repo(t)
			ignore := "ignored/\n"
			if fresh {
				ignore = ""
			}
			put(t, r, ".gitignore", ignore)
			a := save(t, r)
			put(t, r, ".gitignore", "ignored/\n")
			put(t, r, "ignored/staged.go", "staged\n")
			put(t, r, "ignored/unstaged.go", "unstaged\n")
			tg(t, r, "add", "-f", "ignored/staged.go")
			before := tg(t, r, "ls-files", "--stage")
			s := snap(t, r)
			hidden, err := HiddenFromReview(r, a, s)
			if err != nil || !slices.Contains(hidden, "ignored/staged.go") || (!fresh && slices.Contains(hidden, "ignored/unstaged.go")) {
				t.Fatalf("hidden %v %v", hidden, err)
			}
			if after := tg(t, r, "ls-files", "--stage"); before != after {
				t.Fatal("real index mutated")
			}
		})
	}
}

func TestDiffOrderFile(t *testing.T) {
	isolate(t)
	r := repo(t)
	put(t, r, "a", "old\n")
	put(t, r, "z", "old\n")
	a := save(t, r)
	put(t, r, "a", "new\n")
	put(t, r, "z", "new\n")
	s := snap(t, r)
	want, err := Diff(r, a, s)
	if err != nil {
		t.Fatal(err)
	}
	order := filepath.Join(t.TempDir(), "order")
	put(t, filepath.Dir(order), filepath.Base(order), "z\na\n")
	tg(t, r, "config", "diff.orderFile", order)
	got, err := Diff(r, a, s)
	if err != nil || got != want {
		t.Fatalf("order config altered diff: %v\n%s", err, got)
	}
	tg(t, r, "config", "diff.orderFile", order+"-absent")
	if got, err := Diff(r, a, s); err != nil || got != want {
		t.Fatalf("missing orderFile: %v", err)
	}
}

func TestRouteRecordsSidecarQuotes(t *testing.T) {
	isolate(t)
	for _, tc := range []struct{ name, sidecar, id string }{
		{"legacy", "manual_directives: ['Code MUST retain the original contract.']\n", ""},
		{"directive", "directives:\n  - id: ADR-001.R1\n    source_excerpts:\n      - quote: 'Code MUST retain\n          the original contract.'\n", "ADR-001.R1"},
		{"prohibition", "prohibitions:\n  - id: ADR-001.R2\n    source_excerpts:\n      - quote: Code MUST retain the original contract.\n", "ADR-001.R2"},
		{"second quote only", "directives:\n  - id: ADR-001.R3\n    source_excerpts:\n      - quote: Something else.\n      - quote: Code MUST retain the original contract.\n", ""},
		{"invalid id", "directives:\n  - id: ADR-001.X1\n    source_excerpts:\n      - quote: Code MUST retain the original contract.\n", ""},
		{"manual without quote", "manual_directives:\n  - id: ADR-001.M1\n    text: Code MUST retain the original contract.\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, b, _, changed := routingFixture(t)
			put(t, r, "rules/adr/ADR-001.edikt.yaml", "paths: ['src/**']\n"+tc.sidecar)
			b.RecordsTree = save(t, r, tg(t, r, "rev-parse", "HEAD"))
			routed, err := RouteRecords(r, b, changed)
			if err != nil {
				t.Fatal(err)
			}
			run := renderFixture(t, RenderInput{Records: routed})
			found := false
			for _, s := range run.Sentences {
				if s.Record != "ADR-001" || s.Text != "Code MUST retain the original contract." {
					continue
				}
				found = true
				if tc.id == "" && s.RuleID != nil || tc.id != "" && (s.RuleID == nil || *s.RuleID != tc.id) {
					t.Fatalf("wrong rule id: %+v", s)
				}
			}
			if !found {
				t.Fatal("sentence missing")
			}
			if tc.id != "" && !strings.Contains(run.Prompt, tc.id) {
				t.Fatal("rule id not printed beside sentence")
			}
		})
	}
}

func TestRouteRecordsSkipListed(t *testing.T) {
	isolate(t)
	for _, tc := range []struct{ name, text string }{
		{"README.md", "# Documentation\n"},
		{"TEMPLATE.md", "# Record template\n"},
		{"migration.md", "---\nmigration: skip\n---\n# Legacy\n"},
		{"legacy.md", "---\ndocuments_legacy_format: true\n---\n# Legacy\n"},
		{"opt-out.md", "<!-- edikt:sidecar:skip -->\n# Context\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := repo(t)
			put(t, r, "docs/architecture/invariants/INV-001.md", recordText("INV-001", "active", "Statement", "Keep this."))
			put(t, r, "docs/architecture/invariants/"+tc.name, tc.text)
			tree := save(t, r)
			// Working content must not decide whether a base file is skipped.
			put(t, r, "docs/architecture/invariants/"+tc.name, "changed working content")
			got, err := RouteRecords(r, Base{RecordsTree: tree, ConfigTree: tree}, nil)
			if err != nil || len(got.Records) != 1 || got.Records[0].ID != "INV-001" {
				t.Fatalf("records %+v: %v", got, err)
			}
		})
	}
}

func TestRouteRecordsSlugGuideline(t *testing.T) {
	isolate(t)
	r := repo(t)
	put(t, r, "docs/guidelines/error-handling.md", "# Error Handling Guidelines\n\n## Rules\n\n- Code MUST retain errors.\n")
	put(t, r, "docs/guidelines/error-handling.edikt.yaml", "paths: ['src/**']\n")
	put(t, r, "src/a.go", "old\n")
	tree := save(t, r)
	got, err := RouteRecords(r, Base{RecordsTree: tree, ConfigTree: tree}, []ChangedFile{{Path: "src/a.go", Status: "M"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Records) != 1 || got.Records[0].ID != "error-handling" || !got.Records[0].Full {
		t.Fatalf("%+v", got)
	}
	put(t, r, "src/a.go", "new\n")
	run := renderFixture(t, RenderInput{Records: got, DiffRoot: r, Base: Base{Tree: tree}, Tree: snap(t, r), ChangedFiles: []ChangedFile{{Path: "src/a.go", Status: "M"}}})
	var key string
	for k, s := range run.Sentences {
		if s.Record == "error-handling" {
			key = k
		}
	}
	if key == "" {
		t.Fatal("slug guideline not numbered")
	}
	v := Verdict{RunID: run.RunID, Status: "findings", PartsRead: []string{run.PromptNonce}, RecordsOpenedFromIndex: []string{"error-handling"}, Findings: []Finding{{Record: "error-handling", Sentence: key, Class: "violation", Where: Location{File: "src/a.go", LineRange: "1"}, Problem: "problem", Fix: "fix"}}, Resolutions: []Resolution{}}
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	decoded := DecodeVerdict(data)
	if decoded.Status != "findings" {
		t.Fatalf("slug verdict rejected: %+v", decoded)
	}
	if got := Evaluate(decoded, run); got.Outcome != "findings" || len(got.GroundedFindings) != 1 {
		t.Fatalf("slug finding did not ground: %+v", got)
	}
}

func TestRouteRecordsTrailingSlash(t *testing.T) {
	isolate(t)
	r := repo(t)
	put(t, r, ".edikt/config.yaml", "paths:\n  decisions: rules/adr/\n")
	put(t, r, "rules/adr/ADR-001.md", recordText("ADR-001", "accepted", "Decision", "Keep this."))
	tree := save(t, r)
	got, err := RouteRecords(r, Base{RecordsTree: tree, ConfigTree: tree}, []ChangedFile{{Path: "rules/adr/ADR-001.md", Status: "M"}})
	if err != nil || len(got.Records) != 1 || !slices.Contains(got.RuleEdits, "rules/adr/ADR-001.md") {
		t.Fatalf("%+v: %v", got, err)
	}
}

func TestRouteRecordsMalformedConfig(t *testing.T) {
	isolate(t)
	for _, config := range []string{"paths: [broken", "paths: wrong-type\n"} {
		t.Run(config, func(t *testing.T) {
			r := repo(t)
			put(t, r, ".edikt/config.yaml", config)
			tree := save(t, r)
			_, err := RouteRecords(r, Base{RecordsTree: tree, ConfigTree: tree}, nil)
			if err == nil || !strings.Contains(err.Error(), ".edikt/config.yaml") {
				t.Fatalf("config did not fail closed naming file: %v", err)
			}
		})
	}
}

func TestHiddenFromReviewStagedGlobalIgnore(t *testing.T) {
	isolate(t)
	for _, fresh := range []bool{false, true} {
		t.Run(map[bool]string{false: "old", true: "new"}[fresh], func(t *testing.T) {
			r := repo(t)
			put(t, r, "keep", "base\n")
			excludes := filepath.Join(t.TempDir(), "ignore")
			put(t, filepath.Dir(excludes), filepath.Base(excludes), "global/\n")
			if !fresh {
				tg(t, r, "config", "core.excludesFile", excludes)
			}
			a := save(t, r)
			if fresh {
				tg(t, r, "config", "core.excludesFile", excludes)
			}
			put(t, r, "global/staged.go", "staged\n")
			put(t, r, "global/unstaged.go", "unstaged\n")
			tg(t, r, "add", "-f", "global/staged.go")
			before := tg(t, r, "ls-files", "--stage")
			tree := snap(t, r)
			files, err := ListAt(r, tree)
			if err != nil || slices.Contains(files, "global/staged.go") || slices.Contains(files, "global/unstaged.go") {
				t.Fatalf("snapshot: %v %v", files, err)
			}
			hidden, err := HiddenFromReview(r, a, tree)
			if err != nil || !slices.Equal(hidden, []string{"global/staged.go"}) {
				t.Fatalf("hidden %v: %v", hidden, err)
			}
			if before != tg(t, r, "ls-files", "--stage") {
				t.Fatal("real index mutated")
			}
		})
	}
}

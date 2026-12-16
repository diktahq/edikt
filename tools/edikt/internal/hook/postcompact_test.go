package hook

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func compactRootFixture(t *testing.T, root string) {
	t.Helper()
	writeTestFile(t, filepath.Join(root, ".edikt/config.yaml"), "base: docs\nplans:\n  dir: docs/plans\n")
	writeTestFile(t, filepath.Join(root, "docs/architecture/invariants/INV-001-rule.md"), "# Source title\n\n**Status:** Active\n")
	writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\n- Recovery MUST preserve constraints. (ref: INV-001)\n  intent: not delivered\n")
	writeTestFile(t, filepath.Join(root, "docs/plans/PLAN-demo.md"), "# Plan: Recovery\n\n| Phase | Status | Attempt | Updated |\n|---|---|---|---|\n| 2 | in progress | 1/5 | today |\n")
	writeTestFile(t, filepath.Join(root, ".edikt/state/plan-eval/PLAN-demo-eval.json"), `{"phases":[{"criteria":[{"id":"check-one","status":"fail","fail_reason":"retry required"}]}]}`)
}

// Red on the base: postcompact.go:67 read config from cwd instead of root;
// postcompact.go:107 looked up the relative plan path against process cwd.
func TestSessionCompact_ResolvesRootFromSubdir(t *testing.T) {
	root := t.TempDir()
	compactRootFixture(t, root)
	t.Chdir(root)
	inv := &Invocation{Payload: adapter.Payload{Source: "compact", Cwd: t.TempDir()}}
	want := sessionCompact(inv).Response.Context
	if !strings.Contains(want, "Recovery MUST preserve constraints") || !strings.Contains(want, "Re-read docs/plans/PLAN-demo.md") {
		t.Fatalf("root control did not deliver plan and statement: %q", want)
	}
	sub := filepath.Join(root, "tools/x")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	if got := sessionCompact(inv).Response.Context; got != want {
		t.Fatalf("subdirectory message = %q; root message = %q", got, want)
	}
}

// Captured before production edits on the base; pins postcompact.go:84-91's
// message and :107's root-relative plan spelling byte for byte. Red-first
// mutation: changing the recovery prefix at :84 broke this literal assertion.
func TestSessionCompact_RootOutputUnchanged(t *testing.T) {
	root := t.TempDir()
	compactRootFixture(t, root)
	t.Chdir(root)
	const want = "Context recovered after compaction. Active plan: Plan: Recovery. Phase 2 — in progress (attempt 1/5). Last failing criteria: check-one (retry required). Re-read docs/plans/PLAN-demo.md for full phase details. Invariants (1): Recovery MUST preserve constraints. These are hard constraints — never violate them."
	if got := sessionCompact(&Invocation{Payload: adapter.Payload{Source: "compact"}}).Response.Context; got != want {
		t.Fatalf("root output = %q; want %q", got, want)
	}
}

// Protects postcompact.go:68-70's silent no-config return and rejects using
// payload cwd as a project lookup source, even when it names a real project.
// Red-first mutation: using inv.Payload.Cwd as cwd before :67 broke the silence assertion.
func TestSessionCompact_NoProjectIsSilent(t *testing.T) {
	project := t.TempDir()
	compactRootFixture(t, project)
	t.Chdir(t.TempDir())
	if got := sessionCompact(&Invocation{Payload: adapter.Payload{Source: "compact", Cwd: project}}); got.Response != (adapter.Response{}) {
		t.Fatalf("outside a project must be silent: %+v", got)
	}
}

// Red on the base: postcompact.go:67 accepted HOME's global config directly.
func TestSessionCompact_GlobalConfigIsNotAProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("EDIKT_HOME", "")
	compactRootFixture(t, home)
	t.Chdir(home)
	inv := &Invocation{Payload: adapter.Payload{Source: "compact"}}
	if got := sessionCompact(inv); got.Response != (adapter.Response{}) {
		t.Errorf("global config must be silent: %+v", got)
	}
	project := filepath.Join(home, "proj")
	compactRootFixture(t, project)
	sub := filepath.Join(project, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	if got := sessionCompact(inv).Response.Context; !strings.Contains(got, "Recovery MUST preserve constraints") {
		t.Fatalf("real project under HOME must be found: %q", got)
	}
}

// TestPostCompactRendersAttemptOnlyWhenWellFormed is the Go-side successor to
// test-v040-plan-harness.sh's retired "PostCompact hook extracts ATTEMPT
// variable" and "has backward compatibility check (grep -qE)" assertions.
// Both grepped post-compact.sh, which is now a ten-line exec shim.
//
// The corpus cannot stand in for them: deleting the attempt suffix from
// postCompactPlanMessage leaves `dev hook-corpus diff --hook post-compact` at
// 4/4, because no recorded scenario has a plan row carrying a fourth field.
// Confirmed by mutation before this test was written.
//
// The backward-compatibility half is the point of the second case. The bash
// original only used ATTEMPT when it matched N/N, so a plan table whose
// fourth column holds something else (a date, a note) renders without an
// attempt clause rather than printing garbage into the recovery message.
func TestPostCompactRendersAttemptOnlyWhenWellFormed(t *testing.T) {
	row := func(fourth string) string {
		// Column order matches the real progress table:
		// | Phase | Status | Attempt | Updated |  e.g. "| 12 | done | 1/5 | 2026-08-21 |"
		return "# Plan: Demo\n\n" +
			"| Phase | Status | Attempt | Updated |\n" +
			"|-------|--------|---------|---------|\n" +
			"| 2 | in progress | " + fourth + " | 2026-03-20 |\n"
	}

	cases := []struct {
		name   string
		fourth string
		want   string
		absent bool
	}{
		{name: "well-formed N/N renders", fourth: "2/5", want: "(attempt 2/5)"},
		{name: "non-conforming field is dropped", fourth: "2026-03-20", want: "(attempt", absent: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cwd := t.TempDir()
			t.Chdir(cwd)
			writeTestFile(t, filepath.Join(cwd, ".edikt", "config.yaml"), "base: docs\n")
			writeTestFile(t, filepath.Join(cwd, "docs", "plans", "PLAN-001-demo.md"), row(tc.fourth))

			got := postCompactPlanMessage(cwd, filepath.Join("docs", "plans"))
			if got == "" {
				t.Fatalf("no plan message rendered at all — the fixture is not being read")
			}
			if tc.absent {
				if strings.Contains(got, tc.want) {
					t.Errorf("fourth field %q is not N/N, want no attempt clause; got %q", tc.fourth, got)
				}
				// Positive control: the message must still name the phase, or
				// this case would pass on an empty-ish render.
				if !strings.Contains(got, "Phase 2") {
					t.Errorf("message lost the phase entirely: %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("want %q in message, got %q", tc.want, got)
			}
		})
	}
}

// PostCompact is not a hookSpecificOutput event; the handler must reply with
// nothing model-facing, whatever the project holds.
func TestPostCompact_IsQuiet(t *testing.T) {
	res := postCompact(&Invocation{Name: "post-compact"})
	if res.Response != (adapter.Response{}) {
		t.Fatalf("post-compact must reply with nothing; got %+v", res.Response)
	}
}

// sessionCompact injects only when the host says the session started from a
// compaction, and carries the same message postCompact used to build.
func TestSessionCompact_InjectsOnlyForCompactSource(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".edikt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".edikt", "config.yaml"), []byte("base: docs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inv := filepath.Join(dir, "docs", "architecture", "invariants")
	if err := os.MkdirAll(inv, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inv, "INV-001-no-compiled-code.md"), []byte("# INV-001 — No compiled code\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd) //nolint:errcheck

	for _, src := range []string{"startup", "resume", "clear", "fork", ""} {
		res := sessionCompact(&Invocation{Name: "session-compact", Payload: adapter.Payload{Source: src}})
		if res.Response.Context != "" {
			t.Errorf("source %q must not inject; got %q", src, res.Response.Context)
		}
	}
	res := sessionCompact(&Invocation{Name: "session-compact", Payload: adapter.Payload{Source: "compact"}})
	if !strings.HasPrefix(res.Response.Context, "Context recovered after compaction.") || !strings.Contains(res.Response.Context, "INV-001") {
		t.Fatalf("source compact must inject the recovery message with invariants; got %q", res.Response.Context)
	}
	// And the envelope it becomes is one the host reads.
	if _, err := adapter.Encode("SessionStart", res.Response); err != nil {
		t.Fatalf("SessionStart must encode the recovery context: %v", err)
	}
}

// Red before the fix: postcompact.go:242 delivered firstLine(body), not
// statements from the compiled core. The intent and other sections are not rules.
func TestPostCompactInvariants_DeliversStatements(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "docs/architecture/invariants/INV-001-one.md"), "---\ntitle: First title\nstatus: active\n---\n# First heading\n")
	writeTestFile(t, filepath.Join(root, "docs/architecture/invariants/INV-002-two.md"), "# Second title\n\n**Status:** Active\n")
	writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "# Governance\n\n- Outside MUST stay out. (ref: INV-001)\n\n## Non-Negotiable Constraints\n\n- First MUST hold. (ref: INV-001)\n  intent: secret first intent\n- Second MUST hold. (ref: INV-002)\n  intent: secret second intent\n\n## Topics\n\n- Topic MUST stay out. (ref: INV-001)\n")
	got := postCompactInvariantsMessage(root, "docs")
	want := "Invariants (2): First MUST hold, Second MUST hold. These are hard constraints — never violate them."
	if got != want {
		t.Errorf("want %q, got %q", want, got)
	}
	for _, unwanted := range []string{"intent", "---", "First title", "Second title", "Outside", "Topic", "unavailable"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected %q in %q", unwanted, got)
		}
	}
}

// Red before the fix: postcompact.go:239-242 never checked status, so both
// revoked titles were delivered and line 245 counted all three files.
func TestPostCompactInvariants_SkipsRevoked(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"INV-001-active.md":      "# Active\n\n**Status:** Active\n",
		"INV-002-frontmatter.md": "---\nstatus: revoked\n---\n# Frontmatter revoked\n",
		"INV-003-bold.md":        "# Bold revoked\n\n**Status:** Revoked\n",
	} {
		writeTestFile(t, filepath.Join(root, "docs/invariants", name), body)
	}
	writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\n- Active MUST hold. (ref: INV-001)\n- Frontmatter revoked MUST stay out. (ref: INV-002)\n- Bold revoked MUST stay out. (ref: INV-003)\n")
	got := postCompactInvariantsMessage(root, "docs")
	want := "Invariants (1): Active MUST hold. These are hard constraints — never violate them."
	if got != want {
		t.Fatalf("want %q, got %q", want, got)
	}
}

// Red before the fix: postcompact.go:245 counted every .md, including
// excluded records and files with no corresponding compiled statement.
func TestPostCompactInvariants_CountMatchesDelivered(t *testing.T) {
	for _, compiled := range []bool{true, false} {
		t.Run(fmt.Sprintf("compiled=%t", compiled), func(t *testing.T) {
			root := t.TempDir()
			for name, body := range map[string]string{
				"INV-001-one.md":        "# One\n",
				"INV-002-two.md":        "# Two\n",
				"INV-003-revoked.md":    "# Revoked\n\n**Status:** Revoked\n",
				"INV-004-uncompiled.md": "# Uncompiled\n",
				"notes.txt":             "not an invariant\n",
			} {
				writeTestFile(t, filepath.Join(root, "docs/invariants", name), body)
			}
			if compiled {
				writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\n- One MUST hold (ref: INV-001)\n- Two MUST hold (ref: INV-002)\n- Revoked MUST stay out (ref: INV-003)\n- Missing MUST stay out (ref: INV-005)\n")
			}
			got := postCompactInvariantsMessage(root, "docs")
			prefix, rest, ok := strings.Cut(got, ": ")
			delivered, _, sentence := strings.Cut(rest, ". These are hard constraints")
			wantCount := 3
			if !ok || !sentence || prefix != fmt.Sprintf("Invariants (%d)", wantCount) || len(strings.Split(delivered, ", ")) != wantCount {
				t.Fatalf("count must equal %d delivered items, got %q", wantCount, got)
			}
			if strings.Contains(got, "Revoked") || strings.Contains(got, "Missing") {
				t.Fatalf("excluded or unresolved statement delivered: %q", got)
			}
		})
	}
}

// Red before the fix: postcompact.go:242 used the frontmatter delimiter as
// the title instead of Frontmatter.Title.
func TestPostCompactInvariants_FallbackFrontmatterFileIsNamedByTitle(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-title.md"), "---\ntitle: Title from frontmatter\n---\n# Different heading\n")
	got := postCompactInvariantsMessage(root, "docs")
	if !strings.Contains(got, "Invariants (1): Title from frontmatter.") || strings.Contains(got, "---") || strings.Contains(got, "Different heading") {
		t.Fatalf("want frontmatter title, got %q", got)
	}
}

// Red before the fix: postcompact.go:242 delivered '---', never searching
// the body for its first '# ' heading when the title was absent.
func TestPostCompactInvariants_FallbackFrontmatterWithoutTitleUsesHeading(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-heading.md"), "---\nstatus: active\n---\nIntroduction\n\n# Z\n")
	got := postCompactInvariantsMessage(root, "docs")
	if !strings.Contains(got, "Invariants (1): Z.") || strings.Contains(got, "---") {
		t.Fatalf("want first body heading, got %q", got)
	}
}

// Red before the fix: postcompact.go:244-245 returned the title sentence
// alone, with no notice that the statements were unavailable.
func TestPostCompactInvariants_FallbackHeadingFirstKeepsTitleSentence(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-demo.md"), "# INV-001: Demo Invariant For Corpus Fixtures\n")
	want := "Invariants (1): INV-001: Demo Invariant For Corpus Fixtures. These are hard constraints — never violate them."
	got := postCompactInvariantsMessage(root, "docs")
	if !strings.HasPrefix(got, want) || !strings.Contains(strings.TrimPrefix(got, want), "statements were unavailable") {
		t.Fatalf("want unchanged title sentence followed by unavailable-statements notice, got %q", got)
	}
}

// Red before the fix: postcompact.go:242 delivered malformed YAML as the
// name. A parse failure must retain the file under its base name.
func TestPostCompactInvariants_UnloadableFileListedByBaseName(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-malformed.md"), "---\ntitle: [invalid YAML\n---\n# Not a usable title\n")
	got := postCompactInvariantsMessage(root, "docs")
	if !strings.Contains(got, "Invariants (1): INV-001-malformed.") || strings.Contains(got, "---") || strings.Contains(got, "Not a usable title") {
		t.Fatalf("want unloadable file's base name, got %q", got)
	}
}

func TestPostCompactInvariants_FallbackWithoutParsedBullets(t *testing.T) {
	for _, core := range []string{
		"",
		"## Non-Negotiable Constraints\n- Unrelated rule (ref: ADR-001)\n",
		"## Topics\n- Wrong section (ref: INV-001)\n",
	} {
		t.Run(core, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-empty.md"), "")
			writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), core)
			want := "Invariants (1): INV-001-empty. These are hard constraints — never violate them. 1 invariant(s) were not in the compiled core; recompiling governance refreshes them."
			if got := postCompactInvariantsMessage(root, "docs"); got != want {
				t.Fatalf("want basename fallback and notice, got %q", got)
			}
		})
	}
}

// The old unresolved-core expectation was the defect: active files must be
// delivered even when no compiled bullet resolves. StaleCoreFallsBack covers it.
func TestPostCompactInvariants_NoDeliveredItemsIsQuiet(t *testing.T) {
	for _, setup := range []string{"missing directory", "empty directory", "only revoked"} {
		t.Run(setup, func(t *testing.T) {
			root := t.TempDir()
			switch setup {
			case "empty directory":
				if err := os.MkdirAll(filepath.Join(root, "docs/invariants"), 0o755); err != nil {
					t.Fatal(err)
				}
			case "only revoked":
				writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-revoked.md"), "# Revoked\n\n**Status:** Revoked\n")
			}
			if got := postCompactInvariantsMessage(root, "docs"); got != "" {
				t.Fatalf("nothing delivered must be quiet, got %q", got)
			}
		})
	}
}

func TestPostCompactInvariants_PrefixCollision(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "docs/invariants/INV-GOLD-retired.md"), "# Retired\n\n**Status:** Revoked\n")
	writeTestFile(t, filepath.Join(root, "docs/invariants/INV-GOLD-001-active.md"), "# Active title\n")
	writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\n- Revoked MUST stay out. (ref: INV-GOLD)\n- Active MUST hold. (ref: INV-GOLD-001)\n")
	want := "Invariants (1): Active MUST hold. These are hard constraints — never violate them."
	if got := postCompactInvariantsMessage(root, "docs"); got != want {
		t.Fatalf("want only the exact active ID's statement, got %q", got)
	}
}

// The old NoDeliveredItemsIsQuiet/unresolved core expectation was the defect.
// Both a wholly stale core and a newly added, uncompiled invariant need fallback.
func TestPostCompactInvariants_StaleCoreFallsBack(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprintf("partial=%t", partial), func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "docs/invariants/INV-0010-other.md"), "---\ntitle: First fallback title\n---\n# Different heading\n")
			writeTestFile(t, filepath.Join(root, "docs/invariants/INV-002-new.md"), "# Second fallback title\n")
			core := "## Non-Negotiable Constraints\n- Missing MUST stay out. (ref: INV-001)\n"
			items := "First fallback title, Second fallback title"
			fallbackCount := 2
			if partial {
				core += "- First MUST hold. (ref: INV-0010)\n"
				items = "First MUST hold, Second fallback title"
				fallbackCount = 1
			}
			writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), core)
			want := fmt.Sprintf("Invariants (2): %s. These are hard constraints — never violate them. %d invariant(s) were not in the compiled core; recompiling governance refreshes them.", items, fallbackCount)
			if got := postCompactInvariantsMessage(root, "docs"); got != want {
				t.Fatalf("want both active files with fallback count %d, got %q", fallbackCount, got)
			}
		})
	}
}

// These boundaries follow sidecar's whole uppercase/digit segment convention,
// including a lowercase first segment and a mixed-case segment after the ID.
func TestPostCompactInvariants_FileIDBoundaries(t *testing.T) {
	for _, tc := range []struct{ file, id string }{
		{"INV-GOLD-001-active.md", "INV-GOLD-001"},
		{"INV-GOLD-001-ACTIVE.md", "INV-GOLD-001-ACTIVE"},
		{"INV-GOLD-001mixed-slug.md", "INV-GOLD"},
		{"INV-hooks.md", "INV-"},
		{"INV-template-old.md", "INV-"},
		{"INV-001mixed-slug.md", "INV-"},
		{"INV--slug.md", "INV-"},
		{"INV-.md", "INV-"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "docs/invariants", tc.file), "# Fallback title\n")
			writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), fmt.Sprintf("## Non-Negotiable Constraints\n- Exact MUST hold. (ref: %s)\n", tc.id))
			want := "Invariants (1): Exact MUST hold. These are hard constraints — never violate them."
			if got := postCompactInvariantsMessage(root, "docs"); got != want {
				t.Fatalf("want compiled statement for ID %q, got %q", tc.id, got)
			}
		})
	}
}

func TestSessionCompact_FallbackRecordingUnchanged(t *testing.T) {
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "test/fixtures/hook-corpus/session-compact/recordings/compact/stdout.raw"))
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Output struct {
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(raw, &recorded); err != nil {
		t.Fatal(err)
	}
	if recorded.Output.Context == "" {
		t.Fatal("recording contains no context to compare")
	}
	t.Chdir(filepath.Join(root, "test/fixtures/hook-corpus/_base/project"))
	got := sessionCompact(&Invocation{Name: "session-compact", Payload: adapter.Payload{Source: "compact"}})
	if got.Response.Context != recorded.Output.Context {
		t.Fatalf("fallback-only recording output changed: want %q, got %q", recorded.Output.Context, got.Response.Context)
	}
}

// The real core's INV-018 reference has a trailing period; it is still a
// constraint bullet. CRLF and bare-id filenames also resolve to actual files.
func TestPostCompactInvariants_CoreReferenceWithTrailingPeriod(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "docs/invariants/INV-018.md"), "# Title\n")
	writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\r\n- Volume MUST hold (ref: INV-018).\r\n  intent: excluded\r\n")
	want := "Invariants (1): Volume MUST hold. These are hard constraints — never violate them."
	if got := postCompactInvariantsMessage(root, "docs"); got != want {
		t.Fatalf("want compiled statement, got %q", got)
	}
}

func TestPostCompactInvariants_AlphanumericIDs(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"INV-001-one.md", "INV-GOLD-001-gold.md", "INV-X9-A2.md", "INV--slug.md"} {
		writeTestFile(t, filepath.Join(root, "docs/invariants", name), "# Active invariant\n")
	}
	writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\n- Numeric MUST hold. (ref: INV-001)\n- Gold MUST hold. (ref: INV-GOLD-001)\n- Alphanumeric MUST hold. (ref: INV-X9-A2)\n- Degenerate MUST hold. (ref: INV-)\n")
	want := "Invariants (4): Numeric MUST hold, Gold MUST hold, Alphanumeric MUST hold, Degenerate MUST hold. These are hard constraints — never violate them."
	if got := postCompactInvariantsMessage(root, "docs"); got != want {
		t.Fatalf("want all artifact ID forms delivered, got %q", got)
	}
}

// Red before the fix: Discover skipped these files, but recovery delivered
// their titles and falsely counted them as repairable by recompilation.
func TestPostCompactInvariants_DiscoverSkipAgreement(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"README.md", "# Directory documentation\n"},
		{"ReadMe.md", "# Directory documentation\n"},
		{"INV-002-sidecar.md", "---\nsidecar: 'skip'\n---\n# Opted out\n"},
		{"INV-002-migration.md", "---\nmigration: skip\n---\n# Legacy\n"},
		{"INV-002-legacy.md", "---\ndocuments_legacy_format: true\n---\n# Legacy\n"},
		{"INV-002-sidecar-marker.md", "# Opted out\n<!-- edikt:sidecar:skip reason=\"deliberate\" -->\n"},
		{"INV-002-migration-marker.md", "# Legacy\n<!-- edikt:migration:skip -->\n"},
		{"INV-002-superseded.md", "---\nstatus: Superseded by INV-003\n---\n# Retired\n"},
		{"INV-002-deprecated.md", "# Retired\n**Status:** Deprecated\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-active.md"), "# Active\n")
			writeTestFile(t, filepath.Join(root, "docs/invariants", tc.name), tc.body)
			pairs, err := sidecar.Discover(root, []string{"", "docs/invariants"})
			if err != nil || len(pairs) != 2 {
				t.Fatalf("Discover fixture: pairs=%v, err=%v", pairs, err)
			}
			for _, pair := range pairs {
				wantSkip := filepath.Base(pair.ParentPath) == tc.name
				if pair.Skip != wantSkip {
					t.Fatalf("Discover skip for %s = %t, want %t", pair.ParentPath, pair.Skip, wantSkip)
				}
			}
			writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\n- Active MUST hold. (ref: INV-001)\n- Skipped MUST stay out. (ref: INV-002)\n")
			want := "Invariants (1): Active MUST hold. These are hard constraints — never violate them."
			if got := postCompactInvariantsMessage(root, "docs"); got != want {
				t.Fatalf("want Discover's included set, got %q", got)
			}
		})
	}
}

// Red before the fix: every fallback counted toward the refresh notice, even
// when Phase B could never promote a manual-only or fully suppressed sidecar.
func TestPostCompactInvariants_NoticeCountsOnlyCoreCandidates(t *testing.T) {
	directive := "directives:\n  - text: Rule MUST hold.\n    source_excerpt:\n      line_start: 1\n      line_end: 1\n      quote: Rule MUST hold.\n"
	for _, tc := range []struct {
		name, yaml string
		refresh    bool
	}{
		{"manual only", "manual_directives: [Manual MUST hold.]\n", false},
		{"suppressed only", directive + "suppressed_directives: [Rule MUST hold.]\n", false},
		{"manual and suppressed", directive + "suppressed_directives: [Rule MUST hold.]\nmanual_directives: [Manual MUST hold.]\n", false},
		{"empty directives", "directives: []\n", false},
		{"surviving directive", directive + "suppressed_directives: [Other rule.]\n", true},
		{"missing sidecar", "", true},
		{"unloadable sidecar", "[invalid YAML", true},
	} {
		for _, coreExists := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/core=%t", tc.name, coreExists), func(t *testing.T) {
				root := t.TempDir()
				writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-title.md"), "# Fallback title\n")
				if tc.yaml != "" {
					path := filepath.Join(root, "docs/invariants/INV-001-title.edikt.yaml")
					writeTestFile(t, path, "schema_version: 1\ntopic: testing\npath: docs/invariants/INV-001-title.md\n"+tc.yaml)
					if tc.name != "unloadable sidecar" {
						if _, err := sidecar.Load(path); err != nil {
							t.Fatalf("sidecar fixture must load: %v", err)
						}
					}
				}
				if coreExists {
					writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\n")
				}
				want := "Invariants (1): Fallback title. These are hard constraints — never violate them."
				if !coreExists {
					want += " Invariant statements were unavailable; only titles are listed."
				} else if tc.refresh {
					want += " 1 invariant(s) were not in the compiled core; recompiling governance refreshes them."
				}
				if got := postCompactInvariantsMessage(root, "docs"); got != want {
					t.Fatalf("want %q, got %q", want, got)
				}
			})
		}
	}
}

// Red before the fix: dot-only statements resolved the file and delivered an
// empty item instead of falling back to the source title.
func TestPostCompactInvariants_DotOnlyStatementFallsBack(t *testing.T) {
	for _, statement := range []string{".", "...", " ...  "} {
		t.Run(statement, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-title.md"), "# Fallback title\n")
			writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\n- "+statement+" (ref: INV-001)\n")
			want := "Invariants (1): Fallback title. These are hard constraints — never violate them. 1 invariant(s) were not in the compiled core; recompiling governance refreshes them."
			if got := postCompactInvariantsMessage(root, "docs"); got != want {
				t.Fatalf("want title fallback for empty statement, got %q", got)
			}
		})
	}
}

// Red before the fix: a multiline frontmatter title was delivered verbatim,
// including later lines, instead of its trimmed first non-empty line.
func TestPostCompactInvariants_FallbackTitleFirstNonEmptyLine(t *testing.T) {
	for _, title := range []string{
		"title: |\n  First title\n  Second line\n",
		"title: |\n\n  First title\n  Second line\n",
		"title: \"  \\n  First title  \\nSecond line\"\n",
	} {
		t.Run(title, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-title.md"), "---\n"+title+"---\n# Different heading\n")
			want := "Invariants (1): First title. These are hard constraints — never violate them. Invariant statements were unavailable; only titles are listed."
			if got := postCompactInvariantsMessage(root, "docs"); got != want {
				t.Fatalf("want first non-empty title line only, got %q", got)
			}
		})
	}
}

// Red before this round's fix: files without a non-empty INV- ID counted
// toward the refresh notice, with or without an unsuppressed sidecar directive.
func TestPostCompactInvariants_NoNoticeWithoutInvariantID(t *testing.T) {
	for _, file := range []string{"index.md", "_index.md", "_template.md", "notes.md", "inv-002-lower.md", "INV-.md", "INV-hooks.md"} {
		for _, withSidecar := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/sidecar=%t", file, withSidecar), func(t *testing.T) {
				root := t.TempDir()
				writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-active.md"), "# Active\n")
				parentPath := filepath.Join(root, "docs/invariants", file)
				writeTestFile(t, parentPath, "# Fallback title\n")
				if withSidecar {
					path := strings.TrimSuffix(parentPath, ".md") + ".edikt.yaml"
					writeTestFile(t, path, "schema_version: 1\ntopic: testing\npath: docs/invariants/"+file+"\ndirectives:\n  - text: Rule MUST hold.\n    source_excerpt:\n      line_start: 1\n      line_end: 1\n      quote: Rule MUST hold.\n")
					if _, err := sidecar.Load(path); err != nil {
						t.Fatalf("sidecar fixture must load: %v", err)
					}
				}
				writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\n- Active MUST hold. (ref: INV-001)\n")
				if postCompactInvariantCoreCandidate(parentPath) {
					t.Error("file without a non-empty INV- ID must not be a core candidate")
				}
				want := "Invariants (2): Active MUST hold, Fallback title. These are hard constraints — never violate them."
				if got := postCompactInvariantsMessage(root, "docs"); got != want {
					t.Errorf("want unchanged delivery without refresh notice, got %q", got)
				}
			})
		}
	}
}

// Red before this round's fix: alternating trailing dots and whitespace
// survived trimming, producing dot-only items or leaving dots on real statements.
func TestPostCompactInvariants_TrailingDotsAndWhitespace(t *testing.T) {
	for _, tc := range []struct{ statement, item, notice string }{
		{". .", "Fallback title", " 1 invariant(s) were not in the compiled core; recompiling governance refreshes them."},
		{".\t.", "Fallback title", " 1 invariant(s) were not in the compiled core; recompiling governance refreshes them."},
		{"Rule. .", "Rule", ""},
	} {
		t.Run(tc.statement, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-title.md"), "# Fallback title\n")
			writeTestFile(t, filepath.Join(root, ".claude/rules/governance.md"), "## Non-Negotiable Constraints\n- "+tc.statement+" (ref: INV-001)\n")
			want := "Invariants (1): " + tc.item + ". These are hard constraints — never violate them." + tc.notice
			if got := postCompactInvariantsMessage(root, "docs"); got != want {
				t.Fatalf("want %q, got %q", want, got)
			}
		})
	}
}

// Red before this round's fix: CR and Unicode line separators remained in
// fallback titles, so later title lines leaked into the delivered item.
func TestPostCompactInvariants_FallbackTitleLineBreaks(t *testing.T) {
	for _, title := range []string{"First\rSecond", "First\u2028Second"} {
		t.Run(fmt.Sprintf("%q", title), func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-title.md"), "---\ntitle: "+fmt.Sprintf("%q", title)+"\n---\n# Different heading\n")
			want := "Invariants (1): First. These are hard constraints — never violate them. Invariant statements were unavailable; only titles are listed."
			if got := postCompactInvariantsMessage(root, "docs"); got != want {
				t.Fatalf("want first non-empty title line only, got %q", got)
			}
		})
	}
}

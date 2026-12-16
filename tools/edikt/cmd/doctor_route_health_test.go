package cmd

// Header: each test was run RED first by breaking exactly one line of
// doctor_route_health.go (and the line restored):
//
//	DeadGlobReported             - `dead = append(dead, f)` replaced by `_ = f`
//	LiveGlobNotReported          - `live = true` replaced by `live = false`
//	NoPathsIsQuiet               - `if scoped == 0 {` replaced by `if false {`
//	UnroutedRecordReported       - `if !reached {` (append to unrouted) replaced by `if false {`
//	InactiveRecordsNeverReported - the StatusExcluded `continue` guard made unreachable
//	NoCompiledGovernanceIsNotRun - the absent-manifest notRun replaced by `return 0, true`
//	OutputIsCapped               - `i == routeHealthShown` replaced by `i == 1000`

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

type rhRecord struct {
	id     string // ADR-001, INV-002 ...
	status string // body "**Status:**" value
	topic  string
	paths  []string
}

func rhIsolate(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("CLAUDE_HOME", filepath.Join(root, "claude-home"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "claude-config"))
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	return proj
}

// rhWriteRecords writes each record's markdown and sidecar.
func rhWriteRecords(t *testing.T, root string, recs []rhRecord) {
	t.Helper()
	for _, r := range recs {
		dir := "docs/architecture/decisions"
		if strings.HasPrefix(r.id, "INV-") {
			dir = "docs/architecture/invariants"
		}
		rel := fmt.Sprintf("%s/%s-record.md", dir, r.id)
		writeFile(t, filepath.Join(root, rel), "# "+r.id+"\n\n**Status:** "+r.status+"\n\nThe record MUST hold.\n")
		var paths string
		if len(r.paths) > 0 {
			paths = "paths:\n"
			for _, p := range r.paths {
				paths += fmt.Sprintf("  - %q\n", p)
			}
		}
		writeFile(t, filepath.Join(root, strings.TrimSuffix(rel, ".md")+".edikt.yaml"),
			"schema_version: 1\ntopic: "+r.topic+"\npath: "+rel+"\nsignals:\n  - x\n"+paths+
				"directives:\n  - text: \"The record MUST hold. (ref: "+r.id+")\"\n    source_excerpt:\n      line_start: 5\n      line_end: 5\n      quote: \"The record MUST hold.\"\n")
	}
}

// rhCompile runs the real compiler over the fixture: phaseb.Merge writes the
// core, topic files, skill packages, delivery-map.yaml and manifest.yaml, so
// the harness cannot drift from compile. The pair filter mirrors
// internal/govrun/twophase.go (the loop before `pairs = active`): drop Skip
// pairs and pairs sidecar.StatusExcluded disqualifies.
func rhCompile(t *testing.T, root string) {
	t.Helper()
	all, err := sidecar.Discover(root, govrun.GovernanceDirs(root))
	if err != nil {
		t.Fatal(err)
	}
	var pairs []sidecar.Pair
	for _, p := range all {
		if p.Skip {
			continue
		}
		if excluded, _ := sidecar.StatusExcluded(p.Kind, p.ParentPath); excluded {
			continue
		}
		pairs = append(pairs, p)
	}
	if _, err := phaseb.Merge(root, pairs, phaseb.Options{CompiledAt: "2026-10-30T00:00:00Z", CompilerVersion: "x"}); err != nil {
		t.Fatal(err)
	}
}

func rhRun(t *testing.T, root string) (int, bool, string) {
	t.Helper()
	var out bytes.Buffer
	n, ran := runRouteHealthCheck(root, &out)
	return n, ran, out.String()
}

func TestDoctorRouteHealth_DeadGlobReported(t *testing.T) {
	root := rhIsolate(t)
	writeFile(t, filepath.Join(root, "src", "main.go"), "package main\n")
	rhWriteRecords(t, root, []rhRecord{{id: "ADR-001", status: "Accepted", topic: "api", paths: []string{"nowhere/**/*.rs"}}})
	rhCompile(t, root)

	n, ran, out := rhRun(t, root)
	if !ran || n != 1 {
		t.Fatalf("want ran with 1 finding, got ran=%v n=%d\n%s", ran, n, out)
	}
	if !strings.Contains(out, `dead: "nowhere/**/*.rs" (ADR-001)`) || !strings.Contains(out, "WARN: 1 path glob(s) match no file") {
		t.Fatalf("output must name the glob and the record:\n%s", out)
	}
}

func TestDoctorRouteHealth_LiveGlobNotReported(t *testing.T) {
	root := rhIsolate(t)
	writeFile(t, filepath.Join(root, "src", "main.go"), "package main\n")
	rhWriteRecords(t, root, []rhRecord{{id: "ADR-001", status: "Accepted", topic: "api", paths: []string{"src/**/*.go"}}})
	rhCompile(t, root)

	n, ran, out := rhRun(t, root)
	if !ran || n != 0 || strings.Contains(out, "WARN") {
		t.Fatalf("a live glob must report nothing, got ran=%v n=%d\n%s", ran, n, out)
	}
}

func TestDoctorRouteHealth_NoPathsIsQuiet(t *testing.T) {
	root := rhIsolate(t)
	rhWriteRecords(t, root, []rhRecord{{id: "ADR-001", status: "Accepted", topic: "process"}})
	rhCompile(t, root)

	n, ran, out := rhRun(t, root)
	if !ran || n != 0 || strings.Contains(out, "WARN") {
		t.Fatalf("no paths: must report no finding, got ran=%v n=%d\n%s", ran, n, out)
	}
	if !strings.Contains(out, "nothing was scoped") {
		t.Fatalf("must say nothing was scoped, not stay silent:\n%s", out)
	}
}

func TestDoctorRouteHealth_UnroutedRecordReported(t *testing.T) {
	root := rhIsolate(t)
	writeFile(t, filepath.Join(root, "src", "main.go"), "package main\n")
	rhWriteRecords(t, root, []rhRecord{
		{id: "ADR-001", status: "Accepted", topic: "api", paths: []string{"src/**"}},
		{id: "ADR-002", status: "Accepted", topic: "db", paths: []string{"src/**"}},
	})
	rhCompile(t, root)

	if n, _, out := rhRun(t, root); n != 0 {
		t.Fatalf("both routed before removal, got %d\n%s", n, out)
	}
	// Remove the one surface that carries ADR-002.
	if err := os.Remove(filepath.Join(root, ".claude", "rules", "governance", "db.md")); err != nil {
		t.Fatal(err)
	}
	n, ran, out := rhRun(t, root)
	if !ran || n != 1 || !strings.Contains(out, "unrouted: ADR-002") {
		t.Fatalf("ADR-002 must be reported by id, got ran=%v n=%d\n%s", ran, n, out)
	}
	if strings.Contains(out, "ADR-001") {
		t.Fatalf("ADR-001 is still carried and must not be reported:\n%s", out)
	}
}

func TestDoctorRouteHealth_InactiveRecordsNeverReported(t *testing.T) {
	root := rhIsolate(t)
	writeFile(t, filepath.Join(root, "src", "main.go"), "package main\n")
	rhWriteRecords(t, root, []rhRecord{
		{id: "ADR-001", status: "Accepted", topic: "api", paths: []string{"src/**"}},
		{id: "ADR-002", status: "Superseded by ADR-001", topic: "gone", paths: []string{"missing/**"}},
		{id: "ADR-003", status: "Proposed", topic: "gone", paths: []string{"missing/**"}},
		{id: "INV-004", status: "Revoked", topic: "gone", paths: []string{"missing/**"}},
	})
	rhCompile(t, root) // no surface for topic "gone"

	n, ran, out := rhRun(t, root)
	if !ran || n != 0 || strings.Contains(out, "WARN") {
		t.Fatalf("revoked, superseded and proposed records must never be reported, got ran=%v n=%d\n%s", ran, n, out)
	}
}

func TestDoctorRouteHealth_NoCompiledGovernanceIsNotRun(t *testing.T) {
	root := rhIsolate(t)
	rhGit(t, root, "init", "--quiet")
	rhWriteRecords(t, root, []rhRecord{{id: "ADR-001", status: "Accepted", topic: "api", paths: []string{"nowhere/**"}}})

	n, ran, out := rhRun(t, root)
	if ran || n != 0 || !strings.Contains(out, "not run") || !strings.Contains(out, "no compiled governance") {
		t.Fatalf("no manifest must say not run and why, got ran=%v n=%d\n%s", ran, n, out)
	}
	if strings.Contains(strings.ToLower(out), "ok") || strings.Contains(out, "WARN") || strings.Contains(out, "over-broad") {
		t.Fatalf("a check that did not run must not print a clean line:\n%s", out)
	}

	// An unreadable manifest is also not run, with the reason.
	rhCompile(t, root)
	writeFile(t, filepath.Join(root, ".claude", "rules", "governance", "manifest.yaml"), "garbage: [\n")
	n, ran, out = rhRun(t, root)
	if ran || n != 0 || !strings.Contains(out, "not run") || !strings.Contains(out, "manifest.yaml") {
		t.Fatalf("a corrupt manifest must say not run and why, got ran=%v n=%d\n%s", ran, n, out)
	}
}

func rhGit(t *testing.T, root string, args ...string) {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = root
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// Track a fixed denominator; governance and generated surfaces stay untracked.
// A newline in a matched name also checks that git's NUL framing is preserved.
func rhTrackedFixture(t *testing.T, matched, total int, records []rhRecord) string {
	t.Helper()
	root := rhIsolate(t)
	rhWriteRecords(t, root, records)
	rhCompile(t, root)
	rhGit(t, root, "init", "--quiet")
	for i := range total {
		dir := "other"
		if i < matched {
			dir = "src"
		}
		writeFile(t, filepath.Join(root, dir, fmt.Sprintf("file %02d\n.go", i)), "fixture\n")
	}
	writeFile(t, filepath.Join(root, "other", "scope.txt"), "untracked live auxiliary scope\n")
	rhGit(t, root, "add", "--", "src", "other/*.go")
	return root
}

func rhBroadRecords() []rhRecord {
	// Each record has just one glob, but their topic has two distinct globs.
	return []rhRecord{
		{id: "ADR-001", status: "Accepted", topic: "api", paths: []string{"src/**"}},
		{id: "ADR-002", status: "Accepted", topic: "api", paths: []string{"other/*.txt"}},
	}
}

func TestDoctorRouteHealth_OverBroadGlobReported(t *testing.T) {
	root := rhTrackedFixture(t, 6, 20, rhBroadRecords())
	n, ran, out := rhRun(t, root)
	if !ran || n != 1 || !strings.Contains(out, `over-broad path glob "src/**" (ADR-001) matches 30% of tracked files`) {
		t.Fatalf("want one over-broad warning with record and tracked share, got ran=%v n=%d\n%s", ran, n, out)
	}
}

func TestDoctorRouteHealth_NarrowGlobQuiet(t *testing.T) {
	root := rhTrackedFixture(t, 1, 20, rhBroadRecords())
	n, ran, out := rhRun(t, root)
	if !ran || n != 0 || strings.Contains(out, "WARN") || strings.Contains(out, "not run") {
		t.Fatalf("a measured 5%% glob must be quiet, got ran=%v n=%d\n%s", ran, n, out)
	}
}

func TestDoctorRouteHealth_OnlyGlobExempt(t *testing.T) {
	records := rhBroadRecords()
	records[1].paths = []string{"src/**"} // topic union has one entry, despite two records
	root := rhTrackedFixture(t, 6, 20, records)
	n, ran, out := rhRun(t, root)
	if !ran || n != 0 || strings.Contains(out, "WARN") || strings.Contains(out, "not run") {
		t.Fatalf("a topic's only glob must be exempt, got ran=%v n=%d\n%s", ran, n, out)
	}
}

func TestDoctorRouteHealth_CountsTrackedFilesOnly(t *testing.T) {
	root := rhTrackedFixture(t, 6, 20, rhBroadRecords())
	nested := filepath.Join(root, "checkout")
	for i := range 100 {
		writeFile(t, filepath.Join(nested, fmt.Sprintf("file%03d.go", i)), "fixture\n")
	}
	rhGit(t, nested, "init", "--quiet")
	rhGit(t, nested, "add", ".")
	n, ran, out := rhRun(t, root)
	if !ran || n != 1 || !strings.Contains(out, `over-broad path glob "src/**" (ADR-001) matches 30% of tracked files`) {
		t.Fatalf("an untracked checkout must not dilute the tracked share, got ran=%v n=%d\n%s", ran, n, out)
	}
}

func TestDoctorRouteHealth_OverBroadThresholdAndFloor(t *testing.T) {
	for _, tc := range []struct {
		name, percentage string
		matched, total   int
		want             bool
	}{
		{"boundary", "20", 4, 20, true},
		{"below", "19", 19, 100, false},
		{"floor", "28", 6, 21, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := rhTrackedFixture(t, tc.matched, tc.total, rhBroadRecords())
			n, ran, out := rhRun(t, root)
			wantWarnings := 0
			if tc.want {
				wantWarnings = 1
			}
			if !ran || strings.Contains(out, "not run") || strings.Contains(out, "over-broad path glob") != tc.want || n != wantWarnings {
				t.Fatalf("wrong threshold result: ran=%v n=%d\n%s", ran, n, out)
			}
			if tc.want && !strings.Contains(out, "matches "+tc.percentage+"% of tracked files") {
				t.Fatalf("percentage must be floored:\n%s", out)
			}
		})
	}
}

func TestDoctorRouteHealth_OverBroadNotRun(t *testing.T) {
	for _, mode := range []string{"not-repository", "empty-index", "git-failure"} {
		t.Run(mode, func(t *testing.T) {
			root := rhIsolate(t)
			rhWriteRecords(t, root, rhBroadRecords())
			writeFile(t, filepath.Join(root, "src", "main.go"), "fixture\n")
			writeFile(t, filepath.Join(root, "other", "scope.txt"), "fixture\n")
			rhCompile(t, root)
			if mode == "empty-index" {
				rhGit(t, root, "init", "--quiet")
			}
			if mode == "git-failure" {
				bin := t.TempDir()
				writeFile(t, filepath.Join(bin, "git"), "#!/bin/sh\nexit 42\n")
				if err := os.Chmod(filepath.Join(bin, "git"), 0o755); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", bin)
			}
			n, ran, out := rhRun(t, root)
			if !ran || n != 0 || !strings.Contains(out, "over-broad glob check not run — ") || strings.Contains(out, "WARN") {
				t.Fatalf("unmeasurable share must say not run without a warning, got ran=%v n=%d\n%s", ran, n, out)
			}
		})
	}
}

func TestDoctorRouteHealth_OverBroadOutputIsCapped(t *testing.T) {
	records := rhBroadRecords()
	for i := 3; i <= 12; i++ {
		records = append(records, rhRecord{id: fmt.Sprintf("ADR-%03d", i), status: "Accepted", topic: "api", paths: []string{"src/**", "src/**"}})
	}
	root := rhTrackedFixture(t, 6, 20, records)
	n, ran, out := rhRun(t, root)
	if !ran || n != 1 || strings.Count(out, "WARN:") != 1 || strings.Count(out, "    over-broad path glob ") != routeHealthShown || !strings.Contains(out, "... and 3 more") {
		t.Fatalf("over-broad findings must be deduplicated and capped as one warning class, got ran=%v n=%d\n%s", ran, n, out)
	}
}

func TestDoctorRouteHealth_OutputIsCapped(t *testing.T) {
	root := rhIsolate(t)
	writeFile(t, filepath.Join(root, "src", "main.go"), "package main\n")
	var paths []string
	for i := 0; i < 30; i++ {
		paths = append(paths, fmt.Sprintf("dead%02d/**", i))
	}
	rhWriteRecords(t, root, []rhRecord{{id: "ADR-001", status: "Accepted", topic: "api", paths: paths}})
	rhCompile(t, root)

	n, ran, out := rhRun(t, root)
	if !ran || n != 1 {
		t.Fatalf("want one warning for the dead-glob class, got ran=%v n=%d", ran, n)
	}
	if got := strings.Count(out, "WARN:"); got > 2 {
		t.Fatalf("want at most 2 WARN lines (one per class), got %d\n%s", got, out)
	}
	if got := strings.Count(out, "    dead: "); got != routeHealthShown {
		t.Fatalf("want %d detail lines, got %d\n%s", routeHealthShown, got, out)
	}
	if strings.Contains(out, "WARN: dead path glob") {
		t.Fatalf("items must be detail lines, not WARN lines:\n%s", out)
	}
	if !strings.Contains(out, "... and 22 more") {
		t.Fatalf("must count the rest:\n%s", out)
	}
}

// A pathless non-invariant record retires its whole topic to the skill
// package (phaseb/merge.go:580, 617-632), so no topic file exists. Once that
// skill package is gone, both records of the topic reach nothing.
func TestDoctorRouteHealth_PathlessRecordRetiresTopicToSkill(t *testing.T) {
	root := rhIsolate(t)
	writeFile(t, filepath.Join(root, "src", "main.go"), "package main\n")
	rhWriteRecords(t, root, []rhRecord{
		{id: "ADR-001", status: "Accepted", topic: "api", paths: []string{"src/**"}},
		{id: "ADR-002", status: "Accepted", topic: "api"},
	})
	rhCompile(t, root)

	if _, err := os.Stat(filepath.Join(root, ".claude", "rules", "governance", "api.md")); err == nil {
		t.Fatal("compile must not write a topic file for a topic with a pathless record")
	}
	if n, _, out := rhRun(t, root); n != 0 || strings.Contains(out, "WARN") {
		t.Fatalf("both carried by the skill package before removal, got %d\n%s", n, out)
	}
	if err := os.Remove(filepath.Join(root, ".claude", "skills", "edikt-api", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	_, ran, out := rhRun(t, root)
	if !ran || !strings.Contains(out, "unrouted: ADR-001") || !strings.Contains(out, "unrouted: ADR-002") {
		t.Fatalf("both ids must be reported, got ran=%v\n%s", ran, out)
	}
}

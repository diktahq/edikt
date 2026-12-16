package govrun

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"github.com/diktahq/edikt/tools/edikt/model"
)

// #9 (c4-a/b/c/e), #7 (c3-e), updated for SPEC-027 Phase 1a: a quote
// uniquely located in the parent is current even when its recorded range
// moved. The rules these tests hold:
//
//   - under CheckOnly, nothing on disk moves (bytes, header, mtime);
//   - moved quotes need no repair, count as current and retain recorded ranges;
//   - a deleted quote is stale, counted once and reported as the residual;
//   - a full compile keeps current sidecars byte-identical, including headers.

const autorepairHeader = "# yaml-language-server: $schema=../../../.edikt/schemas/gov-sidecar.v2.schema.json"

// driftedParent puts the rule at line 11; the sidecars below anchor it at 9.
func driftedParent(id, status string) string {
	return "---\nstatus: " + status + "\n---\n\n# " + id + " — drift\n\n## Decision\n\nContext line one.\nContext line two.\nDrifted rule MUST hold.\n"
}

func driftedSidecar(relPath, id string) string {
	return autorepairHeader + `
schema_version: 2
topic: "testing"
path: "` + relPath + `"
signals:
  - "zebra"
  - "alpha"
directives:
  - text: "Drifted rule MUST hold. (ref: ` + id + `)"
    source_excerpts:
      - line_start: 9
        line_end: 9
        quote: "Drifted rule MUST hold."
`
}

// partialSidecar: directive[0] is drifted but findable; directive[1]'s quote
// is gone from the prose, so the repair can only ever be partial.
func partialSidecar(relPath, id string) string {
	return autorepairHeader + `
schema_version: 2
topic: "testing"
path: "` + relPath + `"
signals:
  - "partial"
directives:
  - text: "Drifted rule MUST hold. (ref: ` + id + `)"
    source_excerpts:
      - line_start: 9
        line_end: 9
        quote: "Drifted rule MUST hold."
  - text: "Vanished rule MUST hold. (ref: ` + id + `)"
    source_excerpts:
      - line_start: 10
        line_end: 10
        quote: "Vanished rule MUST hold."
`
}

type driftFixture struct {
	root     string
	sidecars map[string]string // id -> absolute sidecar path
}

func writeDriftFixture(t *testing.T, partial ...string) driftFixture {
	t.Helper()
	root := t.TempDir()
	adrDir := filepath.Join(root, "docs", "architecture", "decisions")
	invDir := filepath.Join(root, "docs", "architecture", "invariants")
	for _, d := range []string{adrDir, invDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	isPartial := map[string]bool{}
	for _, id := range partial {
		isPartial[id] = true
	}
	fx := driftFixture{root: root, sidecars: map[string]string{}}
	write := func(dir, rel, id, status string) {
		md := filepath.Join(dir, id+".md")
		if err := os.WriteFile(md, []byte(driftedParent(id, status)), 0o644); err != nil {
			t.Fatal(err)
		}
		body := driftedSidecar(rel+"/"+id+".md", id)
		if isPartial[id] {
			body = partialSidecar(rel+"/"+id+".md", id)
		}
		sc := filepath.Join(dir, id+".edikt.yaml")
		if err := os.WriteFile(sc, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		fx.sidecars[id] = sc
	}
	write(adrDir, "docs/architecture/decisions", "ADR-090", "accepted")
	write(invDir, "docs/architecture/invariants", "INV-090", "active")
	for _, id := range partial {
		if strings.HasPrefix(id, "ADR-") && id != "ADR-090" {
			write(adrDir, "docs/architecture/decisions", id, "accepted")
		}
	}
	stageExtractorAgent(t, root, "claude-sonnet-5")
	return fx
}

type fileState struct {
	bytes []byte
	mtime time.Time
}

func snapshot(t *testing.T, paths map[string]string) map[string]fileState {
	t.Helper()
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	out := map[string]fileState{}
	for id, p := range paths {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out[id] = fileState{bytes: b, mtime: old}
	}
	return out
}

func assertUntouched(t *testing.T, paths map[string]string, before map[string]fileState) {
	t.Helper()
	for id, p := range paths {
		b, _ := os.ReadFile(p)
		if !bytes.Equal(b, before[id].bytes) {
			t.Errorf("%s: run modified the sidecar:\n--- before\n%s--- after\n%s", id, before[id].bytes, b)
		}
		if !strings.HasPrefix(string(b), autorepairHeader+"\n") {
			t.Errorf("%s: the schema header is gone", id)
		}
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if !st.ModTime().Equal(before[id].mtime) {
			t.Errorf("%s: run touched the mtime (%v -> %v)", id, before[id].mtime, st.ModTime())
		}
	}
}

func countOf(xs []string, x string) int {
	n := 0
	for _, v := range xs {
		if v == x {
			n++
		}
	}
	return n
}

func TestRunTwoPhase_CheckOnlyNeverPersistsAutorepair(t *testing.T) {
	t.Setenv("EDIKT_HEADLESS", "1")
	fx := writeDriftFixture(t)
	before := snapshot(t, fx.sidecars)

	var errBuf, outBuf bytes.Buffer
	// Establish rendered surfaces so the check can pass every gate, rather
	// than failing for missing output unrelated to anchor currency.
	if _, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: fx.root, NoWait: true, Stderr: &errBuf, Stdout: &outBuf, OnLoss: "accept"}, model.RealClock{}); err != nil {
		t.Fatalf("prepare rendered surfaces: %v\n%s%s", err, outBuf.String(), errBuf.String())
	}
	assertUntouched(t, fx.sidecars, before)
	errBuf.Reset()
	outBuf.Reset()
	res, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: fx.root, CheckOnly: true, NoWait: true, Stderr: &errBuf, Stdout: &outBuf}, model.RealClock{})
	combined := outBuf.String() + errBuf.String()

	assertUntouched(t, fx.sidecars, before)
	if err != nil {
		t.Fatalf("--check over uniquely located quotes must pass: %v\n%s", err, combined)
	}
	if res == nil {
		t.Fatalf("no result: %v", err)
	}
	if len(res.StaleSidecars) != 0 || len(res.RepairableSidecars) != 0 {
		t.Errorf("located quotes classified stale/repairable: %v / %v", res.StaleSidecars, res.RepairableSidecars)
	}
	if strings.Contains(combined, "stale:") || strings.Contains(combined, "autorepair:") {
		t.Errorf("located quotes requested repair or extraction:\n%s", combined)
	}
	if !strings.Contains(combined, "anchor drift: 0 stale (2 sidecar(s))") {
		t.Errorf("located quotes must report zero stale:\n%s", combined)
	}
	// A fresh load is current while retaining the historical line range.
	sc, lerr := sidecar.Load(fx.sidecars["ADR-090"])
	if lerr != nil {
		t.Fatal(lerr)
	}
	if stale, reason, err := sc.IsStale(fx.root); err != nil || stale {
		t.Errorf("located on-disk quote is stale: %v %s %v", stale, reason, err)
	}
	if a := sc.Directives[0].Anchors()[0]; a.LineStart != 9 || a.LineEnd != 9 {
		t.Errorf("check rewrote historical range: %+v", a)
	}
}

func regexpStaleLine(out, id string) bool {
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "stale: "+id+" ") {
			return true
		}
	}
	return false
}

func TestRunTwoPhase_CheckOnlyStillStaleNotDoubleCounted(t *testing.T) {
	t.Setenv("EDIKT_HEADLESS", "1")
	fx := writeDriftFixture(t, "ADR-091")
	before := snapshot(t, fx.sidecars)

	var errBuf bytes.Buffer
	res, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: fx.root, CheckOnly: true, NoWait: true, Stderr: &errBuf, Stdout: &errBuf}, model.RealClock{})
	assertUntouched(t, fx.sidecars, before)
	if err == nil || res == nil {
		t.Fatalf("--check over stale sidecars must fail with a result; err=%v\n%s", err, errBuf.String())
	}
	if len(res.StaleSidecars) != 1 || countOf(res.StaleSidecars, "ADR-091") != 1 {
		t.Errorf("only the deleted quote is stale, exactly once: %v", res.StaleSidecars)
	}
	for _, id := range []string{"ADR-090", "INV-090"} {
		if regexpStaleLine(errBuf.String(), id) {
			t.Errorf("located quote %s reported stale:\n%s", id, errBuf.String())
		}
	}
	if len(res.RepairableSidecars) != 0 {
		t.Errorf("deleted quotes need extraction; located quotes need no repair: %v", res.RepairableSidecars)
	}
	if !strings.Contains(errBuf.String(), "error: 1 sidecar(s) stale — 0 mechanically repairable (run edikt gov compile), 1 need extraction (run /edikt:gov:compile in Claude Code)") {
		t.Errorf("the refusal must count the split exactly:\n%s", errBuf.String())
	}
}

func TestRunTwoPhase_PartialRepairReportsResidualAnchor(t *testing.T) {
	t.Setenv("EDIKT_HEADLESS", "1")
	fx := writeDriftFixture(t, "ADR-091")
	before := snapshot(t, fx.sidecars)
	var errBuf bytes.Buffer
	res, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: fx.root, CheckOnly: true, NoWait: true, Stderr: &errBuf, Stdout: &errBuf}, model.RealClock{})
	assertUntouched(t, fx.sidecars, before)
	if err == nil || res == nil {
		t.Fatalf("deleted quote must fail the check with a result: %v\n%s", err, errBuf.String())
	}
	out := errBuf.String()
	// directive[0] is current by location; directive[1] was deleted. The
	// residual diagnostic must name the missing quote, independent of ranges.
	if !strings.Contains(out, "stale: ADR-091 — directive[1].anchor[0]: quote not found in parent") {
		t.Errorf("a partial repair must report the RESIDUAL anchor:\n%s", out)
	}
	if strings.Contains(out, "stale: ADR-091 — directive[0]") {
		t.Errorf("the located anchor was reported as the reason:\n%s", out)
	}
}

func TestRunTwoPhase_FullCompileAppliesAutorepairKeepingHeader(t *testing.T) {
	t.Setenv("EDIKT_HEADLESS", "")
	fx := writeDriftFixture(t)
	before := snapshot(t, fx.sidecars)

	var errBuf, outBuf bytes.Buffer
	res, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: fx.root, NoWait: true, Stderr: &errBuf, Stdout: &outBuf, OnLoss: "accept"}, model.RealClock{})
	if err != nil {
		t.Fatalf("full compile over located quotes must succeed: %v\n%s%s", err, outBuf.String(), errBuf.String())
	}
	assertUntouched(t, fx.sidecars, before)
	if res == nil || len(res.StaleSidecars) != 0 || len(res.RepairableSidecars) != 0 {
		t.Fatalf("located quotes must compile without repair or extraction: %+v", res)
	}
	if strings.Contains(errBuf.String(), "autorepair:") {
		t.Errorf("located quotes triggered autorepair:\n%s", errBuf.String())
	}
	for id, p := range fx.sidecars {
		b, _ := os.ReadFile(p)
		if !strings.HasPrefix(string(b), autorepairHeader+"\n") {
			t.Errorf("%s: the persisted repair dropped the schema header:\n%s", id, b)
		}
		sc, err := sidecar.Load(p)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if a := sc.Directives[0].SourceExcerpts[0]; a.LineStart != 9 || a.LineEnd != 9 {
			t.Errorf("%s: historical range changed, anchor at %d-%d", id, a.LineStart, a.LineEnd)
		}
	}
	// Phase B must compile the current on-disk sidecars as they stand. A
	// subsequent check compares their render to the surfaces just produced.
	errBuf.Reset()
	outBuf.Reset()
	if _, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: fx.root, CheckOnly: true, NoWait: true, Stderr: &errBuf, Stdout: &outBuf}, model.RealClock{}); err != nil {
		t.Fatalf("--check after the located compile must be clean: %v\n%s%s", err, outBuf.String(), errBuf.String())
	}
	assertUntouched(t, fx.sidecars, before)
	if !strings.Contains(errBuf.String(), "anchor drift: 0 stale (2 sidecar(s))") {
		t.Errorf("the clean check must report the computed count:\n%s", errBuf.String())
	}
}

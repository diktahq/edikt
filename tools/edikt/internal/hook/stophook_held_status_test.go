package hook

// Regression targets in the pre-change stophook.go:
// - line 704 skips only Skip/LoadErr/missing sidecars, so revoked invariants
//   and proposed ADRs reach IsStale (the active invariant is a passing control).
// - lines 954 and 966 append one line per held item; the mixed and held-only
//   tests fail on those lines before the collapse change.
// - line 966's single-known-item output and lines 997-1042's tally are passing
//   compatibility controls: their bytes must not change.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func seedStopHookStatusDrift(t *testing.T, root, rel, status string) {
	t.Helper()
	parent := filepath.Join(root, filepath.FromSlash(rel))
	writeTestFile(t, parent, "---\nstatus: "+status+"\n---\n# Record\n\nThe current sentence MUST hold.\n")
	sc := &sidecar.Sidecar{
		SchemaVersion: 1,
		Topic:         "demo",
		Path:          rel,
		Directives: []sidecar.Directive{{
			Text: "The old sentence MUST hold.",
			SourceExcerpt: sidecar.SourceExcerpt{
				LineStart: 7, LineEnd: 7, Quote: "The old sentence MUST hold.",
			},
		}},
	}
	body, err := sidecar.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	scPath := strings.TrimSuffix(parent, ".md") + ".edikt.yaml"
	writeTestFile(t, scPath, string(body))
	manifest := filepath.Join(root, ".claude", "rules", "governance", "manifest.yaml")
	writeTestFile(t, manifest, "# manifest\n")
	now := time.Now()
	for i, path := range []string{manifest, scPath, parent} {
		at := now.Add(time.Duration(i-3) * time.Hour)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := sidecar.Load(scPath)
	if err != nil {
		t.Fatal(err)
	}
	if stale, _, err := loaded.IsStale(root); err != nil || !stale {
		t.Fatalf("fixture must genuinely be stale: stale=%v err=%v", stale, err)
	}
}

func TestStopHookRevokedInvariantIsNotStale(t *testing.T) {
	root, _ := stopHookSandbox(t)
	seedStopHookStatusDrift(t, root, "docs/architecture/invariants/INV-900-demo.md", "revoked")
	if ids, ok := stopHookSidecarDriftFast(root); !ok || len(ids) != 0 {
		t.Fatalf("revoked invariant must be excluded: ids=%v ok=%v", ids, ok)
	}
	if got := stopHook(newStopHookInvocation("Updated the README wording.")); got.Response.Message != "" || got.Response.Text != adapter.ContinueTrueReply {
		t.Fatalf("revoked invariant must produce no stale signal: %+v", got.Response)
	}
}

func TestStopHookProposedADRIsNotStale(t *testing.T) {
	root, _ := stopHookSandbox(t)
	seedStopHookStatusDrift(t, root, "docs/architecture/decisions/ADR-900-demo.md", "proposed")
	if ids, ok := stopHookSidecarDriftFast(root); !ok || len(ids) != 0 {
		t.Fatalf("proposed ADR must be excluded using its real kind: ids=%v ok=%v", ids, ok)
	}
	if got := stopHook(newStopHookInvocation("Updated the README wording.")); got.Response.Message != "" || got.Response.Text != adapter.ContinueTrueReply {
		t.Fatalf("proposed ADR must produce no stale signal: %+v", got.Response)
	}
}

func TestStopHookActiveInvariantStillStale(t *testing.T) {
	root, _ := stopHookSandbox(t)
	seedStopHookStatusDrift(t, root, "docs/architecture/invariants/INV-900-demo.md", "active")
	if ids, ok := stopHookSidecarDriftFast(root); !ok || !reflect.DeepEqual(ids, []string{"INV-900"}) {
		t.Fatalf("active invariant must still be stale: ids=%v ok=%v", ids, ok)
	}
	got := stopHook(newStopHookInvocation("Updated the README wording."))
	for _, want := range []string{
		"⚠ sidecar-stale: INV-900 — sidecar anchors no longer match the prose.",
		"run /edikt:gov:compile to resync, or hold with: edikt hook ack <fingerprint> --until <event> --why <reason>",
	} {
		if !strings.Contains(got.Response.Message, want) {
			t.Errorf("fresh active drift must retain signal and remedy %q: %q", want, got.Response.Message)
		}
	}
}

const stopHookThreeHeldLine = "⏸ 3 items held (adr-candidate x2, security-audit x1): " +
	"[b7463493b0291dc8] [c3e00f2baafee2dd] [3ee5d71bc0021ae8] — " +
	"edikt hook held lists the acked ones (ack with --why to silence details)"

func seedStopHookHeldItems(t *testing.T) (string, []typedSignal) {
	t.Helper()
	root, _ := stopHookSandbox(t)
	writeDeliveryMap(t, root)
	if err := hookmatch.Append(hookmatch.Record{Outcome: "matched", SessionID: "held-session", Path: "commands/adr/new.md"}); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, ".edikt", "state", "hook-ledger.jsonl"),
		`{"event":"surfaced","kind":"adr-candidate","fingerprint":"b7463493b0291dc8"}`+"\n"+
			`{"event":"surfaced","kind":"security-audit","fingerprint":"c3e00f2baafee2dd"}`+"\n"+
			`{"event":"surfaced","kind":"adr-candidate","fingerprint":"3ee5d71bc0021ae8"}`+"\n")
	writeTestFile(t, filepath.Join(root, ".edikt", "state", "hook-acks.json"),
		`{"b7463493b0291dc8":{"until":"compile-clean","why":"decision under review"},`+
			`"c3e00f2baafee2dd":{"until":"compile-clean","why":"audit under review"}}`)
	return root, []typedSignal{
		{kind: "adr-candidate", subject: "held decision", evidence: "decision language detected", ask: "run /edikt:adr:new"},
		{kind: "security-audit", subject: "held audit", evidence: "security terms detected", ask: "run /edikt:sdlc:audit"},
		{kind: "adr-candidate", subject: "known decision", evidence: "decision language detected", ask: "run /edikt:adr:new"},
	}
}

func TestStopHookHeldItemsCollapseToOneCountLine(t *testing.T) {
	root, items := seedStopHookHeldItems(t)
	ledger := filepath.Join(root, ".edikt", "state", "hook-ledger.jsonl")
	acks := filepath.Join(root, ".edikt", "state", "hook-acks.json")
	// Pin today's tally, including its exclusion of actively acked candidates.
	wantTally := "governance this session: 2 rules in scope for 1 files touched " +
		"(ambient + topic + skill loads, hook-journal.jsonl session held-session); " +
		"1 candidate artifact(s) held (stop-hook) — journal history may predate this session's earliest visible record; counts are a lower bound"
	if tally, ok := stopHookRenderTally(root, "held-session", ledger, acks); !ok || tally != wantTally {
		t.Fatalf("pre-render tally = %q, %v; want %q", tally, ok, wantTally)
	}
	items = append(items, typedSignal{kind: "doc-gap", subject: "POST /fresh", evidence: "new HTTP route referenced", ask: "consider /edikt:docs:review to check documentation"})
	got := stopHookRender(root, "held-session", items)
	wantFresh := "📄 doc-gap: POST /fresh — new HTTP route referenced. consider /edikt:docs:review to check documentation [e6c0c66eb82ab820]"
	want := strings.Join([]string{wantFresh, stopHookThreeHeldLine, wantTally}, "\n")
	if got.Response.Message != want {
		t.Errorf("message = %q; want exactly one held line, fresh line and unchanged tally: %q", got.Response.Message, want)
	}
	if tally, ok := stopHookRenderTally(root, "held-session", ledger, acks); !ok || tally != wantTally {
		t.Errorf("post-render tally = %q, %v; want %q", tally, ok, wantTally)
	}
	// Collapsing output must preserve the existing ledger events and order.
	body, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 6 {
		t.Fatalf("ledger has %d records; want 3 seeded plus 2 held and 1 surfaced", len(lines))
	}
	for i, want := range []stopHookLedgerRecord{
		{Event: "held", Kind: "adr-candidate", Subject: "held decision", Fingerprint: "b7463493b0291dc8"},
		{Event: "held", Kind: "security-audit", Subject: "held audit", Fingerprint: "c3e00f2baafee2dd"},
		{Event: "surfaced", Kind: "doc-gap", Subject: "POST /fresh", Evidence: "new HTTP route referenced", Fingerprint: "e6c0c66eb82ab820"},
	} {
		var rec stopHookLedgerRecord
		if err := json.Unmarshal([]byte(lines[i+3]), &rec); err != nil {
			t.Fatal(err)
		}
		if _, err := time.Parse(time.RFC3339, rec.TS); err != nil {
			t.Errorf("ledger timestamp = %q: %v", rec.TS, err)
		}
		rec.TS = ""
		if rec != want {
			t.Errorf("ledger append = %+v; want %+v", rec, want)
		}
	}
}

func TestStopHookHeldOnlyStopStillEmitsCountLine(t *testing.T) {
	root, items := seedStopHookHeldItems(t)
	for stop := 1; stop <= 2; stop++ {
		got := stopHookRender(root, "held-session", items)
		lines := strings.Split(got.Response.Message, "\n")
		if len(lines) != 2 || lines[0] != stopHookThreeHeldLine || !strings.HasPrefix(lines[1], "governance this session:") {
			t.Errorf("Stop %d must retain held count and tally in the same session: %q", stop, got.Response.Message)
		}
	}
}

func TestStopHookSingleHeldItemKeepsRecordedLine(t *testing.T) {
	// Read before stopHookSandbox changes cwd.
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "test", "fixtures", "hook-corpus", "stop-hook", "recordings", "dedup-disabled", "stdout.raw"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 2 {
		t.Fatalf("dedup-disabled recording has %d lines; want 2", len(lines))
	}
	var recorded struct {
		Message string `json:"systemMessage"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &recorded); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(recorded.Message, "⏸ 1 known item held:") {
		t.Fatalf("recording must contain the known-item compatibility line: %q", recorded.Message)
	}
	root, _ := stopHookSandbox(t)
	writeTestFile(t, filepath.Join(root, ".edikt", "config.yaml"), "edikt_version: 0.8.0\nsignals:\n  adr_candidate: eager\n")
	stopHook(newStopHookInvocation(stopHookDecisionMessage))
	got := stopHook(newStopHookInvocation(stopHookDecisionMessage))
	if got.Response.Message != recorded.Message {
		t.Fatalf("single known item = %q; want recorded line %q", got.Response.Message, recorded.Message)
	}
}

package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func roundReply(t *testing.T, r string, s Session, findings []Finding, resolutions ...Resolution) {
	t.Helper()
	status := "clean"
	if len(findings) > 0 {
		status = "findings"
	}
	if findings == nil {
		findings = []Finding{}
	}
	if resolutions == nil {
		resolutions = []Resolution{}
	}
	v := Verdict{RunID: s.RunID, Status: status, PartsRead: []string{s.Input.PromptNonce}, RecordsOpenedFromIndex: []string{}, Findings: findings, Resolutions: resolutions, Summary: "done"}
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	put(t, r, ".edikt/state/review/run/"+s.Lane+"/verdict.json", string(b))
}
func roundPrepare(t *testing.T, svc Service, req Request, round int) Session {
	t.Helper()
	if got := svc.Prepare(req); got.Code != 10 {
		t.Fatal(got)
	}
	lane := req.Lane
	if lane == "" {
		lane = "local"
	}
	b, e := os.ReadFile(filepath.Join(svc.GovernanceRoot, ".edikt/state/review/run", lane, "run.json"))
	if e != nil {
		t.Fatal(e)
	}
	var s Session
	if e = json.Unmarshal(b, &s); e != nil {
		t.Fatal(e)
	}
	if s.Round != round {
		t.Fatalf("round %d, want %d", s.Round, round)
	}
	return s
}
func mustFinding(file, span string) Finding {
	return Finding{Record: "INV-001", Sentence: "S1", Class: "violation", Where: Location{File: file, LineRange: span}, Problem: "bad", Fix: "repair"}
}
func TestRounds(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{r}
	s := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1")})
	if g := svc.Record("local", ""); g.Code != 20 {
		t.Fatal(g)
	}
	put(t, r, ".edikt/state/review/run/local/responses.txt", "F1: dispute: this is intentional\n")
	save(t, r, tg(t, r, "rev-parse", "HEAD"))
	s2 := roundPrepare(t, svc, Request{}, 2)
	if s2.ReviewID != s.ReviewID {
		t.Fatal("commit reset review id")
	}
	roundReply(t, r, s2, []Finding{mustFinding("code.go", "1")}, Resolution{"F1", "persists"})
	if g := svc.Record("local", ""); g.Code != 22 || !strings.Contains(g.Text, "this is intentional") || !strings.Contains(g.Text, "F1") {
		t.Fatal(g)
	}
	before, _ := os.ReadFile(filepath.Join(r, ".edikt/state/review/run/local/run.json"))
	if g := svc.Prepare(Request{}); g.Code != 22 {
		t.Fatal(g)
	}
	after, _ := os.ReadFile(filepath.Join(r, ".edikt/state/review/run/local/run.json"))
	if string(before) != string(after) {
		t.Fatal("tombstone launched")
	}
	other := roundPrepare(t, svc, Request{Lane: "other"}, 1)
	roundReply(t, r, other, []Finding{mustFinding("code.go", "1")})
	if g := svc.Record("other", ""); g.Code != 20 {
		t.Fatal(g)
	}
	put(t, r, "code.go", "new tree\n")
	next := roundPrepare(t, svc, Request{}, 1)
	if next.ReviewID == s.ReviewID {
		t.Fatal("new loop reused id")
	}
	roundReply(t, r, next, nil)
	if g := svc.Record("local", ""); g.Code != 0 {
		t.Fatal(g)
	}
	if _, e := os.Stat(filepath.Join(r, ".edikt/state/review", roundKey(next))); !os.IsNotExist(e) {
		t.Fatal("clean retained state", e)
	}
	put(t, r, "code.go", "later\n")
	roundPrepare(t, svc, Request{}, 1)
}
func TestRoundsDeletedState(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{r}
	s := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1")})
	svc.Record("local", "")
	if e := os.Remove(filepath.Join(r, ".edikt/state/review", roundKey(s))); e != nil {
		t.Fatal(e)
	}
	next := roundPrepare(t, svc, Request{}, 1)
	if next.ReviewID == s.ReviewID {
		t.Fatal("deleted state reused id")
	}
}
func TestResponses(t *testing.T)            { testResponsesDeleted(t, false) }
func TestDeletedFileStaysOpen(t *testing.T) { testResponsesDeleted(t, true) }
func testResponsesDeleted(t *testing.T, deleted bool) {
	r := sessionRepo(t, "")
	svc := Service{r}
	put(t, r, "other.go", "new\n")
	s := roundPrepare(t, svc, Request{}, 1)
	fs := []Finding{mustFinding("code.go", "1"), mustFinding("other.go", "1")}
	fs = append(fs, mustFinding("code.go", "1"))
	fs[2].Class = "reintroduces-retired"
	roundReply(t, r, s, fs)
	if g := svc.Record("local", ""); g.Code != 20 {
		t.Fatal(g)
	}
	b, e := os.ReadFile(filepath.Join(r, ".edikt/state/review/run/local/responses.txt"))
	if e != nil || strings.Count(string(b), ": fixed: ") != 3 {
		t.Fatal(string(b), e)
	}
	put(t, r, ".edikt/state/review/run/local/responses.txt", "F1: dispute: keep the behaviour\nF2: fixed: repaired\nF9: dispute: unknown\nmalformed\n")
	if deleted {
		if e := os.Remove(filepath.Join(r, "code.go")); e != nil {
			t.Fatal(e)
		}
	}
	g := svc.Prepare(Request{})
	if g.Code != 10 || !strings.Contains(g.Text, "2 not understood") {
		t.Fatal(g)
	}
	s = loadSession(t, r)
	historyPart := false
	for _, p := range s.Input.Parts {
		if strings.Contains(p.Content, "# Previous findings") && !strings.Contains(p.Content, "# Diff") {
			historyPart = true
		}
	}
	if !historyPart {
		t.Fatal("round history did not receive its own part")
	}
	if !strings.Contains(s.Input.Prompt, "> F1: dispute: keep the behaviour") || !strings.Contains(s.Input.Prompt, "Previous findings") || !strings.Contains(s.Input.Prompt, "Files changed since") {
		t.Fatal(s.Input.Prompt)
	}
	roundReply(t, r, s, nil, Resolution{"F1", "persists"}, Resolution{"F2", "fixed"}, Resolution{"F3", "fix-removes-behaviour"})
	g = svc.Record("local", "")
	if g.Code != 22 || len(g.Evaluation.GroundedFindings) != 2 || !strings.Contains(g.Text, "keep the behaviour") {
		t.Fatal(g)
	}
}
func TestResponsesAloneCloseNothing(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{r}
	s := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1")})
	svc.Record("local", "")
	put(t, r, ".edikt/state/review/run/local/responses.txt", "F1: dispute: ignore this\n")
	s = roundPrepare(t, svc, Request{}, 2)
	roundReply(t, r, s, nil)
	if g := svc.Record("local", ""); g.Code != 22 {
		t.Fatal(g)
	}
}

func TestRoundsFixedDeletesState(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{r}
	s := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1")})
	if g := svc.Record("local", ""); g.Code != 20 {
		t.Fatal(g)
	}
	s = roundPrepare(t, svc, Request{}, 2)
	roundReply(t, r, s, nil, Resolution{"F1", "fixed"})
	if g := svc.Record("local", ""); g.Code != 0 || g.Outcome != "clean" {
		t.Fatal(g)
	}
	if _, e := os.Stat(filepath.Join(r, ".edikt/state/review", roundKey(s))); !os.IsNotExist(e) {
		t.Fatal("fixed state retained", e)
	}
}
func TestResponsesRetryRetainsDispute(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{r}
	s := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1")})
	svc.Record("local", "")
	put(t, r, ".edikt/state/review/run/local/responses.txt", "F1: dispute: retain this response\n")
	roundPrepare(t, svc, Request{}, 2)
	put(t, r, ".edikt/state/review/run/local/verdict.json", "invalid")
	if g := svc.Record("local", ""); g.Code != 21 {
		t.Fatal(g)
	}
	s = roundPrepare(t, svc, Request{}, 2)
	if !strings.Contains(s.Input.Prompt, "> F1: dispute: retain this response") {
		t.Fatal("retry lost dispute")
	}
}
func TestResponsesGrammar(t *testing.T) {
	isolate(t)
	open := []OpenFinding{{ID: "F1"}}
	for _, tc := range []struct {
		line string
		bad  int
	}{
		{"F1: fixed: done", 0}, {"F1: dispute: " + strings.Repeat("é", 300), 0},
		{"F1: fixed: ", 1}, {"F1: fixed: " + strings.Repeat("x", 301), 1},
		{"F2: fixed: done", 1}, {"F1: accept: done", 1}, {"F1:fixed: done", 1}, {"F1: fixed: done\n\n", 1},
	} {
		got, bad := responseLines([]byte(tc.line), open)
		if bad != tc.bad || (bad == 0 && len(got) != 1) {
			t.Fatal(tc, bad, got)
		}
	}
}

func TestRoundsChangedTombstoneBypassesOldCache(t *testing.T) {
	r := sessionRepo(t, "review:\n  rounds: 1\n")
	svc := Service{r}
	s := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, nil)
	if g := svc.Record("local", ""); g.Code != 0 {
		t.Fatal(g)
	}
	put(t, r, "code.go", "another tree\n")
	s = roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1")})
	if g := svc.Record("local", ""); g.Code != 22 {
		t.Fatal(g)
	}
	put(t, r, "code.go", "changed\n")
	next := roundPrepare(t, svc, Request{}, 1)
	if next.ReviewID == s.ReviewID {
		t.Fatal("changed tombstone retained review id")
	}
}

func TestRoundsDetachedCommitContinuity(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{r}
	tg(t, r, "update-ref", "--no-deref", "HEAD", tg(t, r, "rev-parse", "HEAD"))
	s := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1")})
	if g := svc.Record("local", ""); g.Code != 20 {
		t.Fatal(g)
	}
	save(t, r, tg(t, r, "rev-parse", "HEAD"))
	next := roundPrepare(t, svc, Request{}, 2)
	if next.ReviewID != s.ReviewID {
		t.Fatal("detached commit reset loop")
	}
}

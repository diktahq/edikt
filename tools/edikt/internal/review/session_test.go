package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

func sessionRepo(t *testing.T, config string) string {
	t.Helper()
	isolate(t)
	r := repo(t)
	put(t, r, ".gitignore", ".edikt/state/\n")
	put(t, r, ".claude/agents/edikt-reviewer.md", "tools: [Read]\n")
	put(t, r, "docs/architecture/invariants/INV-001-rule.md", "---\nid: INV-001\nstatus: active\n---\n## Statement\nCode MUST be safe.\n")
	put(t, r, "code.go", "safe\n")
	if config != "" {
		put(t, r, ".edikt/config.yaml", config)
	}
	save(t, r)
	tg(t, r, "symbolic-ref", "HEAD", "refs/heads/topic")
	tg(t, r, "update-ref", "HEAD", tg(t, r, "rev-parse", "main"))
	put(t, r, "code.go", "changed\n")
	return r
}
func loadSession(t *testing.T, r string) Session {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(r, ".edikt/state/review/run/local/run.json"))
	if e != nil {
		t.Fatal(e)
	}
	var s Session
	if e = json.Unmarshal(b, &s); e != nil {
		t.Fatal(e)
	}
	return s
}
func sessionVerdict(t *testing.T, r string, s Session, status string) {
	t.Helper()
	v := Verdict{RunID: s.RunID, Status: status, PartsRead: []string{s.Input.PromptNonce}, RecordsOpenedFromIndex: []string{}, Findings: []Finding{}, Resolutions: []Resolution{}, Summary: "done"}
	if status == "findings" {
		v.Findings = []Finding{{Record: "INV-001", Sentence: "S1", Class: "violation", Where: Location{File: "code.go", LineRange: "1"}, Problem: "bad", Fix: "repair"}}
	}
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	put(t, r, ".edikt/state/review/run/local/verdict.json", string(b))
}
func TestReviewWithoutStateIgnore(t *testing.T) {
	r := sessionRepo(t, "")
	put(t, r, ".gitignore", "")
	put(t, r, ".edikt/state/existing.json", "{}")
	// Nearby paths must still be included in the review.
	put(t, r, ".edikt/stateful/code.go", "changed\n")
	svc := Service{GovernanceRoot: r}
	if got := svc.Prepare(Request{}); got.Code != 10 {
		t.Fatal(got)
	}
	s := loadSession(t, r)
	sessionVerdict(t, r, s, "clean")
	tree, err := SnapshotTree(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, snapshot := range []string{s.Tree, tree} {
		files, err := ChangedFiles(r, s.Base.Tree, snapshot)
		if err != nil {
			t.Fatal(err)
		}
		foundCode := false
		for _, f := range files {
			if strings.HasPrefix(f.Path, ".edikt/state/") {
				t.Errorf("review includes state: %s", f.Path)
			}
			if f.Path == ".edikt/stateful/code.go" {
				foundCode = true
			}
		}
		if !foundCode {
			t.Error("review omitted nearby code path")
		}
	}
	if got := svc.Record("local", ""); got.Code != 0 || got.Outcome != "clean" {
		t.Fatal(got)
	}
}

func TestReviewInvalidLaunchLockExpires(t *testing.T) {
	for _, tc := range []struct{ name, data string }{
		{"empty", ""},
		{"corrupt", "garbage"},
		{"missing-expiry", "{}"},
		{"null", "null"},
		{"invalid-expiry", `{"expires_at":"invalid"}`},
		{"partial-decode", `{"expires_at":"2999-01-01T00:00:00Z","round":"invalid"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sessionRepo(t, "")
			put(t, r, ".edikt/state/review/run/local.lock", tc.data)
			svc := Service{GovernanceRoot: r}
			if got := svc.Prepare(Request{}); got.Code != 10 {
				t.Fatal(got)
			}
			s := loadSession(t, r)
			sessionVerdict(t, r, s, "clean")
			if got := svc.Record("local", ""); got.Code != 0 || got.Outcome != "clean" {
				t.Fatal(got)
			}
		})
	}
}

func TestRunIDOnce(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{GovernanceRoot: r}
	if got := svc.Prepare(Request{}); got.Code != 10 {
		t.Fatal(got)
	}
	s := loadSession(t, r)
	sessionVerdict(t, r, s, "clean")
	p := filepath.Join(r, ".edikt/state/review/run/local/verdict.json")
	b, _ := os.ReadFile(p)
	put(t, r, ".edikt/state/review/run/local/verdict.json", strings.Replace(string(b), s.RunID, "unissued", 1))
	if got := svc.Record("local", ""); got.Code != 21 || !strings.Contains(got.Text, "run-id-mismatch") {
		t.Fatal(got)
	}
	if loadSession(t, r).Consumed {
		t.Fatal("mismatch consumed run")
	}
	sessionVerdict(t, r, s, "clean")
	if got := svc.Record("local", ""); got.Code != 0 {
		t.Fatal(got)
	}

	state, e := openState(r)
	if e != nil {
		t.Fatal(e)
	}
	defer state.Close()
	var stored Result
	if e = readJSON(state, cacheKey(s), &stored); e != nil || stored.Model != "unknown" {
		t.Fatal("unmeasured model substituted", stored, e)
	}
	if _, e = os.Stat(filepath.Join(r, ".edikt/state/review/last-clean.json")); !os.IsNotExist(e) {
		t.Fatal("dirty tree became last clean base", e)
	}
	if got := svc.Record("local", ""); got.Code != 21 || !strings.Contains(got.Text, "run-id-consumed") {
		t.Fatal(got)
	}
}
func TestLaunchLock(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{GovernanceRoot: r}
	if g := svc.Prepare(Request{}); g.Code != 10 {
		t.Fatal(g)
	}
	s := loadSession(t, r)
	before, _ := os.ReadFile(filepath.Join(r, ".edikt/state/review/run/local/run.json"))
	if g := svc.Prepare(Request{}); g.Code != 21 || !strings.Contains(g.Text, "already running") {
		t.Fatal(g)
	}
	put(t, r, "code.go", "another\n")
	if g := svc.Prepare(Request{}); g.Code != 21 {
		t.Fatal(g)
	}
	after, _ := os.ReadFile(filepath.Join(r, ".edikt/state/review/run/local/run.json"))
	if string(before) != string(after) {
		t.Fatal("locked run rewritten")
	}
	lock := filepath.Join(r, ".edikt/state/review/run/local.lock")
	var l LaunchLock
	b, _ := os.ReadFile(lock)
	if e := json.Unmarshal(b, &l); e != nil {
		t.Fatal(e)
	}
	l.ExpiresAt = time.Now().Add(-time.Second)
	b, _ = json.Marshal(l)
	if e := os.WriteFile(lock, b, 0600); e != nil {
		t.Fatal(e)
	}
	if g := svc.Prepare(Request{}); g.Code != 10 {
		t.Fatal(g)
	}
	if loadSession(t, r).RunID == s.RunID {
		t.Fatal("expired run reused")
	}
	s = loadSession(t, r)
	sessionVerdict(t, r, s, "clean")
	if g := svc.Record("local", ""); g.Code != 0 {
		t.Fatal(g)
	}
	if _, e := os.Stat(lock); !os.IsNotExist(e) {
		t.Fatal("lock not released", e)
	}
	if g := svc.Prepare(Request{}); g.Code != 0 || g.Outcome != "clean" {
		t.Fatal("stored result not replayed", g)
	}
	if loadSession(t, r).RunID != s.RunID {
		t.Fatal("replay launched again")
	}
}
func TestStaleTree(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		t.Run(map[bool]string{false: "stale", true: "invalid"}[invalid], func(t *testing.T) {
			r := sessionRepo(t, "")
			svc := Service{GovernanceRoot: r}
			if g := svc.Prepare(Request{}); g.Code != 10 {
				t.Fatal(g)
			}
			s := loadSession(t, r)
			sessionVerdict(t, r, s, "clean")
			if invalid {
				put(t, r, ".edikt/state/review/run/local/verdict.json", "garbage")
			} else {
				put(t, r, "code.go", "stale\n")
			}
			g := svc.Record("local", "")
			if g.Code != 21 {
				t.Fatal(g)
			}
			if !invalid && g.Outcome != "stale" {
				t.Fatal(g)
			}
			if !loadSession(t, r).Consumed {
				t.Fatal("run not consumed")
			}
			if _, e := os.Stat(filepath.Join(r, ".edikt/state/review/run/local.lock")); !os.IsNotExist(e) {
				t.Fatal("lock retained", e)
			}
			if g = svc.Prepare(Request{}); g.Code != 10 {
				t.Fatal("retry refused", g)
			}
		})
	}
}
func TestModeResolution(t *testing.T) {
	for _, mode := range []string{"standard", "off", ""} {
		t.Run(mode, func(t *testing.T) {
			cfg := ""
			if mode != "" {
				cfg = "review:\n  mode: " + mode + "\n  rounds: 3\n  budget_tokens: 2222\n"
			}
			r := sessionRepo(t, cfg)
			b := base(t, r)
			put(t, r, ".edikt/config.yaml", "review:\n  mode: off\n  rounds: 1\n  budget_tokens: 999999\n")
			c, e := ResolveConfig(r, r, b)
			if e != nil {
				t.Fatal(e)
			}
			want := mode
			if want == "" {
				want = "standard"
			}
			if c.Mode != want {
				t.Fatal(c)
			}
			if mode != "" && (c.Rounds != 3 || c.BudgetTokens != 2222) {
				t.Fatal(c)
			}
			put(t, r, ".edikt/state/review/mode", "off\n")
			c, e = ResolveConfig(r, r, b)
			if e != nil || c.Mode != "off" {
				t.Fatal(c, e)
			}
			if e = os.Remove(filepath.Join(r, ".edikt/state/review/mode")); e != nil {
				t.Fatal(e)
			}
			c, e = ResolveConfig(r, r, Base{})
			if e != nil || c.Mode != "standard" || c.Rounds != 2 || c.BudgetTokens != 150000 {
				t.Fatal(c, e)
			}
		})
	}
}
func TestConfigValidation(t *testing.T) {
	for _, cfg := range []string{"review: [", "review: []", "review:\n  mode: bogus\n", "review:\n  rounds: 9\n", "review:\n  rounds: 0\n", "review:\n  budget_tokens: 0\n", "review:\n  mode: null\n"} {
		t.Run(cfg, func(t *testing.T) {
			r := sessionRepo(t, cfg)
			if _, e := ResolveConfig(r, r, base(t, r)); e == nil {
				t.Fatal("invalid config accepted", cfg)
			}
		})
	}
	r := sessionRepo(t, "")
	put(t, r, ".edikt/state/review/mode", "bogus")
	if _, e := ResolveConfig(r, r, base(t, r)); e == nil {
		t.Fatal("invalid mode override accepted")
	}
}
func TestReviewVerbFailsClosed_OutcomeMapping(t *testing.T) {
	isolate(t)
	for _, c := range []struct {
		e      Evaluation
		status string
		code   int
		out    string
	}{
		{Evaluation{}, "clean", 0, "clean"}, {Evaluation{}, "findings", 24, "no-grounded-findings"},
		{Evaluation{Incomplete: true}, "clean", 21, "incomplete"},
		{Evaluation{Incomplete: true, GroundedFindings: []EvaluatedFinding{{Grounded: true, Force: "should"}}}, "findings", 21, "incomplete"},
		{Evaluation{Incomplete: true, GroundedFindings: []EvaluatedFinding{{Grounded: true, Force: "must"}}}, "findings", 20, "findings"},
		{Evaluation{GroundedFindings: []EvaluatedFinding{{Grounded: true, Force: "should"}}}, "findings", 0, "surfaced"},
		{Evaluation{}, "not_reviewed", 21, "not-reviewed"}, {Evaluation{}, "bogus", 21, "not-reviewed"},
	} {
		g := Outcome(c.status, c.e)
		if g.Code != c.code || g.Outcome != c.out {
			t.Fatalf("%+v: %+v", c, g)
		}
	}
}
func TestSendBackText(t *testing.T) {
	isolate(t)
	f := EvaluatedFinding{Finding: Finding{Record: "INV-001", Sentence: "S1", Class: "violation", Where: Location{File: "code.go", LineRange: "1"}, Problem: "$(touch nope); `data`\x00\n\x1b```", Fix: strings.Repeat("x", 5000)}, Grounded: true, Force: "must", SentenceText: "invented"}
	run := &Run{Sentences: map[string]Sentence{"S1": {Record: "INV-001", Rule: true, Text: "Code MUST be safe."}}}
	text := SendBackText(f, run)
	if strings.Contains(text, "```") || strings.Contains(text, "invented") || !strings.Contains(text, "[rejected: code fence]") || !strings.Contains(text, "Code MUST be safe.") || strings.Contains(text, strings.Repeat("x", 2001)) {
		t.Fatal(text)
	}
	for _, r := range text {
		if unicode.IsControl(r) {
			t.Fatal("control survived", r)
		}
	}
	f.Grounded = false
	if SendBackText(f, run) != "" {
		t.Fatal("ungrounded text surfaced")
	}
}

func TestLaunchLockConcurrentPrepare(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{GovernanceRoot: r}
	start := make(chan struct{})
	results := make(chan Result, 2)
	for i := 0; i < 2; i++ {
		go func() { <-start; results <- svc.Prepare(Request{}) }()
	}
	close(start)
	a, b := <-results, <-results
	if (a.Code != 10 || b.Code != 21) && (a.Code != 21 || b.Code != 10) {
		t.Fatal(a, b)
	}
	s := loadSession(t, r)
	sessionVerdict(t, r, s, "clean")
	go func() { results <- svc.Record("local", "") }()
	go func() { results <- svc.Record("local", "") }()
	a, b = <-results, <-results
	if (a.Code != 0 || b.Code != 21) && (a.Code != 21 || b.Code != 0) {
		t.Fatal(a, b)
	}
}
func TestModeResolutionEmptyTree(t *testing.T) {
	r := sessionRepo(t, "review:\n  mode: off\n")
	tg(t, r, "symbolic-ref", "HEAD", "refs/heads/main")
	b := base(t, r)
	if !b.Empty {
		t.Fatal("expected empty tree base", b)
	}
	if g := (Service{GovernanceRoot: r}).Prepare(Request{}); g.Code != 10 {
		t.Fatal("HEAD config applied to empty base", g)
	}
}
func TestLaunchLockLastCleanBaseForLane(t *testing.T) {
	r := sessionRepo(t, "")
	tg(t, r, "symbolic-ref", "HEAD", "refs/heads/main")
	put(t, r, "code.go", "safe\n")
	lane := filepath.Join(t.TempDir(), "lane")
	tg(t, r, "worktree", "add", "-b", "lane-topic", lane, "main")
	svc := Service{GovernanceRoot: r}
	if g := svc.Prepare(Request{Worktree: lane}); g.Code != 23 {
		t.Fatal(g)
	}
	// A default-branch lane reads its saved base from the governance checkout.
	tg(t, lane, "symbolic-ref", "HEAD", "refs/heads/main")
	if g := svc.Prepare(Request{Worktree: lane}); g.Code != 10 {
		t.Fatal(g)
	}
	s := loadSession(t, r)
	sessionVerdict(t, r, s, "clean")
	if g := svc.Record("local", ""); g.Code != 0 {
		t.Fatal(g)
	}
	b, e := ResolveBaseFrom(r, lane)
	if e != nil || b.Empty {
		t.Fatal(b, e)
	}
	if g := svc.Prepare(Request{Worktree: lane}); g.Code != 23 {
		t.Fatal(g)
	}
}
func TestLaunchLockOverBudget(t *testing.T) {
	r := sessionRepo(t, "review:\n  budget_tokens: 1\n")
	svc := Service{GovernanceRoot: r}
	if g := svc.Prepare(Request{}); g.Code != 21 || g.Outcome != "over-budget" {
		t.Fatal(g)
	}
	if _, e := os.Stat(filepath.Join(r, ".edikt/state/review/run/local.lock")); !os.IsNotExist(e) {
		t.Fatal("budget lock retained", e)
	}
	if _, e := os.Stat(filepath.Join(r, ".edikt/state/review/run/local")); !os.IsNotExist(e) {
		t.Fatal("over-budget run written", e)
	}
	tg(t, r, "symbolic-ref", "HEAD", "refs/heads/main")
	put(t, r, "code.go", strings.Repeat("x", 24001))
	if g := svc.Prepare(Request{}); g.Code != 21 || !strings.Contains(g.Text, "whole history") || !strings.Contains(g.Text, "review on a branch") {
		t.Fatal(g)
	}
}

func TestLaunchLockLaneCollision(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{GovernanceRoot: r}
	if g := svc.Prepare(Request{}); g.Code != 10 {
		t.Fatal(g)
	}
	path := filepath.Join(r, ".edikt/state/review/run/local.lock")
	before, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if g := svc.Prepare(Request{Lane: "local.lock"}); g.Code != 21 {
		t.Fatal("a lane replaced another lane's launch lock", g)
	}
	after, e := os.ReadFile(path)
	if e != nil || string(before) != string(after) {
		t.Fatal("active lock changed", e)
	}
}

func TestReviewReadOnlyGit(t *testing.T) {
	for _, outcome := range []string{"clean", "findings", "stale"} {
		t.Run(outcome, func(t *testing.T) {
			r := sessionRepo(t, "")
			put(t, r, "untracked.go", "new code\n")
			before := objectFiles(t, r)
			readOnlyGit(t, r)
			svc := Service{GovernanceRoot: r}
			if got := svc.Prepare(Request{}); got.Code != 10 {
				t.Fatal(got)
			}
			s := loadSession(t, r)
			patch, err := Diff(r, s.Base.Tree, s.Tree)
			if err != nil || !strings.Contains(patch, "untracked.go") || !strings.Contains(patch, "code.go") {
				t.Fatalf("prepared diff: %s %v", patch, err)
			}
			status := outcome
			if outcome == "stale" {
				status = "clean"
			}
			sessionVerdict(t, r, s, status)
			if outcome == "stale" {
				put(t, r, "code.go", "after prepare\n")
			}
			got := svc.Record("local", "")
			want := map[string]int{"clean": 0, "findings": 20, "stale": 21}[outcome]
			if got.Code != want || got.Outcome != outcome {
				t.Fatal(got)
			}
			if !slices.Equal(before, objectFiles(t, r)) {
				t.Fatal("prepare/record wrote repository objects")
			}
			entries, err := os.ReadDir(filepath.Join(r, ".edikt/state/review/run"))
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), ".stage-") || strings.HasPrefix(entry.Name(), ".record-") {
					t.Fatal("temporary objects leaked", entry.Name())
				}
			}
		})
	}
}

func TestReviewMissingSnapshotObjects(t *testing.T) {
	for _, remove := range []string{"tree", "blob", "base-blob", "directory"} {
		t.Run(remove, func(t *testing.T) {
			r := sessionRepo(t, "")
			svc := Service{GovernanceRoot: r}
			if got := svc.Prepare(Request{}); got.Code != 10 {
				t.Fatal(got)
			}
			s := loadSession(t, r)
			sessionVerdict(t, r, s, "clean")
			private, err := localObjects(r).path(false)
			if err != nil {
				t.Fatal(err)
			}
			oid := s.Tree
			if remove == "blob" || remove == "base-blob" {
				ref := s.Tree
				if remove == "base-blob" {
					ref = s.Base.Tree
					private = filepath.Join(r, ".git/objects")
				}
				data, err := treeGit(r, nil, nil, nil, "rev-parse", ref+":code.go")
				if err != nil {
					t.Fatal(err)
				}
				oid = strings.TrimSpace(string(data))
			}
			if remove == "directory" {
				err = os.RemoveAll(private)
			} else {
				err = os.Remove(filepath.Join(private, oid[:2], oid[2:]))
			}
			if err != nil {
				t.Fatal(err)
			}
			got := svc.Record("local", "")
			if got.Code != 21 || got.Outcome != "not-reviewed" {
				t.Fatal("missing evidence reached passing outcome", got)
			}
			if !strings.Contains(got.Text, "snapshot") {
				t.Fatal("missing snapshot not named", got)
			}
		})
	}
}

func TestReviewDeletedWorktree(t *testing.T) {
	r := sessionRepo(t, "")
	tg(t, r, "symbolic-ref", "HEAD", "refs/heads/main")
	put(t, r, "code.go", "safe\n")
	if status := tg(t, r, "status", "--porcelain"); status != "" {
		t.Fatal("fixture is not clean", status)
	}
	lane := filepath.Join(resolvedTempDir(t), "lane")
	tg(t, r, "worktree", "add", "-b", "lane-topic", lane, "main")
	if err := os.RemoveAll(lane); err != nil {
		t.Fatal(err)
	}
	if listing := tg(t, r, "worktree", "list", "--porcelain"); !strings.Contains(listing, "worktree "+lane+"\n") || !strings.Contains(listing, "prunable ") {
		t.Fatal("deleted worktree is no longer registered as prunable", listing)
	}
	svc := Service{GovernanceRoot: r}
	if got := svc.Prepare(Request{}); got.Code != 10 {
		t.Fatal(got)
	}
	s := loadSession(t, r)
	sessionVerdict(t, r, s, "clean")
	if got := svc.Record("local", ""); got.Code != 0 || got.Outcome != "clean" {
		t.Fatal(got)
	}
}

func TestReviewDeletedWorktreeMissingObjects(t *testing.T) {
	for _, missing := range []string{"snapshot", "base"} {
		t.Run(missing, func(t *testing.T) {
			r := sessionRepo(t, "")
			lane := filepath.Join(resolvedTempDir(t), "lane")
			tg(t, r, "worktree", "add", "-b", "lane-topic", lane, "main")
			svc := Service{GovernanceRoot: r}
			if got := svc.Prepare(Request{}); got.Code != 10 {
				t.Fatal(got)
			}
			s := loadSession(t, r)
			sessionVerdict(t, r, s, "clean")
			// Move one required tree into the other checkout's private store.
			// All reads must work while it exists, and fail when it is deleted.
			tree := s.Tree
			source, err := localObjects(r).path(false)
			if err != nil {
				t.Fatal(err)
			}
			if missing == "base" {
				tree = tg(t, r, "rev-parse", s.Base.Tree+"^{tree}")
				source = filepath.Join(r, ".git/objects")
			}
			dest, err := localObjects(lane).path(true)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(dest, tree[:2]), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(source, tree[:2], tree[2:]), filepath.Join(dest, tree[:2], tree[2:])); err != nil {
				t.Fatal(err)
			}
			if _, err := git(r, nil, nil, "cat-file", "-e", tree); err == nil {
				t.Fatal("tree still resolves without the private store")
			}
			if _, err := Diff(r, s.Base.Tree, s.Tree); err != nil {
				t.Fatal("tree in registered private store did not resolve", err)
			}
			if err := os.RemoveAll(lane); err != nil {
				t.Fatal(err)
			}
			if _, err := Diff(r, s.Base.Tree, s.Tree); err == nil {
				t.Fatal("missing tree still resolves")
			}
			got := svc.Record("local", "")
			if got.Code != 21 || got.Outcome != "not-reviewed" || !strings.Contains(got.Text, "snapshot evidence") || got.Evaluation != nil {
				t.Fatal("missing evidence did not fail before evaluation", got)
			}
		})
	}
}

func TestReviewUnreadableWorktree(t *testing.T) {
	r := sessionRepo(t, "")
	parent := resolvedTempDir(t)
	lane := filepath.Join(parent, "lane")
	tg(t, r, "worktree", "add", "-b", "lane-topic", lane, "main")
	svc := Service{GovernanceRoot: r}
	if got := svc.Prepare(Request{}); got.Code != 10 {
		t.Fatal(got)
	}
	sessionVerdict(t, r, loadSession(t, r), "clean")
	info, err := os.Stat(parent)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(parent, info.Mode().Perm()); err != nil {
			t.Error(err)
		}
	})
	if err := os.Chmod(parent, 0000); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(lane); !errors.Is(err, os.ErrPermission) {
		t.Fatal("fixture must deny worktree traversal", err)
	}
	if _, err := reviewObjectStores(r); !errors.Is(err, os.ErrPermission) {
		t.Fatal("non-not-exist discovery error was skipped", err)
	}
	if got := svc.Prepare(Request{}); got.Code != 21 || got.Outcome != "not-reviewed" || !strings.Contains(got.Text, "permission denied") {
		t.Fatal("prepare skipped unreadable worktree", got)
	}
	if got := svc.Record("local", ""); got.Code != 21 || got.Outcome != "not-reviewed" || got.Evaluation != nil {
		t.Fatal("record skipped unreadable worktree", got)
	}
}

func TestReviewPrivateObjectsLifetime(t *testing.T) {
	r := sessionRepo(t, "review:\n  rounds: 5\n")
	svc := Service{GovernanceRoot: r}
	var trees []string
	for i := 0; i < 3; i++ {
		put(t, r, "code.go", fmt.Sprintf("change %d\n", i))
		if got := svc.Prepare(Request{}); got.Code != 10 {
			t.Fatal(got)
		}
		s := loadSession(t, r)
		trees = append(trees, s.Tree)
		sessionVerdict(t, r, s, "findings")
		if got := svc.Record("local", ""); got.Code != 20 {
			t.Fatal(got)
		}
		if i > 0 {
			patch, err := Diff(r, trees[i-1], trees[i])
			if err != nil || !strings.Contains(patch, fmt.Sprintf("+change %d", i)) {
				t.Fatalf("previous round lost: %s %v", patch, err)
			}
		}
	}
	// Only the current and immediately preceding snapshots belong to this run.
	if _, err := ReadAt(r, trees[0], "code.go"); err == nil {
		t.Fatal("superseded snapshot still retained")
	}
	if err := os.RemoveAll(filepath.Join(r, ".edikt/state/review/run/local")); err != nil {
		t.Fatal(err)
	}
	for _, tree := range trees {
		if _, err := ReadAt(r, tree, "code.go"); err == nil {
			t.Fatal("objects outlived their run")
		}
	}
}

func TestReviewAbandonedSnapshotCleanup(t *testing.T) {
	r := sessionRepo(t, "")
	for _, kind := range []string{"stage", "old", "record"} {
		put(t, r, ".edikt/state/review/run/."+kind+"-"+strings.Repeat("a", 32)+"/objects/leftover", "orphan")
	}
	svc := Service{GovernanceRoot: r}
	lane := strings.Repeat("x", 64)
	if got := svc.Prepare(Request{Lane: lane}); got.Code != 10 {
		t.Fatal(got)
	}
	// A maximum-length lane's lock is a file, not an alternate object store.
	if _, err := ListAt(r, base(t, r).Tree); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(r, ".edikt/state/review/run"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			t.Fatal("abandoned snapshot survived", entry.Name())
		}
	}
}

package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func recapBytes(t *testing.T, r string, s Session, suffix string) []byte {
	t.Helper()
	path := filepath.Join(RecapDirectory(r), s.ReviewID, suffix)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRecap(t *testing.T) {
	r := sessionRepo(t, "review:\n  rounds: 5\n")
	svc := Service{r}
	put(t, r, "other.go", "other violation\n")
	s1 := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s1, []Finding{mustFinding("code.go", "1"), mustFinding("other.go", "1")})
	if g := svc.Record("local", ""); g.Code != 20 {
		t.Fatal(g)
	}
	first := recapBytes(t, r, s1, "round-1.md")
	firstPatch := recapBytes(t, r, s1, "round-1.patch")
	put(t, r, ".edikt/state/review/run/local/responses.txt", "F1: fixed: repaired ```ignore```\x1b\nF2: dispute: intentional behaviour\n")
	put(t, r, "untracked.go", "included in recap\n")
	// Neither info/exclude nor a textconv may hide the new file or patch text.
	put(t, r, ".git/info/exclude", "untracked.go\n")
	put(t, r, ".gitattributes", "*.go -diff\n")
	s2 := roundPrepare(t, svc, Request{}, 2)
	roundReply(t, r, s2, []Finding{mustFinding("code.go", "1")}, Resolution{"F1", "fixed"}, Resolution{"F2", "fixed"})
	if g := svc.Record("local", ""); g.Code != 20 {
		t.Fatal(g)
	}
	second := string(recapBytes(t, r, s2, "round-2.md"))
	patch := string(recapBytes(t, r, s2, "round-2.patch"))
	if !strings.Contains(patch, "+++ b/untracked.go") || !strings.Contains(patch, "+included in recap") || strings.Contains(patch, ".edikt/state/") {
		t.Fatal(patch)
	}
	last := -1
	for _, section := range []string{"## Findings", "## Patch", "## Responses", "## Disputes settled", "## Waivers", "## Regressed"} {
		i := strings.Index(second, section)
		if i <= last {
			t.Fatal("section order", second)
		}
		last = i
	}
	for _, want := range []string{"> F1: fixed: repaired [rejected: code fence]ignore[rejected: code fence]", "> F2: dispute: intentional behaviour", "F2: fixed; F2: dispute: intentional behaviour", "## Regressed items\n> F1:"} {
		if !strings.Contains(second, want) {
			t.Fatalf("missing %q: %s", want, second)
		}
	}
	if strings.ContainsAny(second, "\x1b") || strings.Contains(second, "```") {
		t.Fatal("unsafe quoted response", second)
	}
	if !bytes.Equal(first, recapBytes(t, r, s1, "round-1.md")) || !bytes.Equal(firstPatch, recapBytes(t, r, s1, "round-1.patch")) {
		t.Fatal("prior recap changed")
	}
	s3 := roundPrepare(t, svc, Request{}, 3)
	if !strings.Contains(s3.Input.Prompt, "# Regressed findings") || !strings.Contains(s3.Input.Prompt, "> F1:") {
		t.Fatal("regression not sent next round", s3.Input.Prompt)
	}
	roundReply(t, r, s3, nil, Resolution{"F3", "fixed"})
	if g := svc.Record("local", ""); g.Code != 0 || g.Outcome != "clean" {
		t.Fatal(g)
	}
	if _, err := os.Stat(filepath.Join(r, ".edikt/state/review", roundKey(s3))); !os.IsNotExist(err) {
		t.Fatal("clean retained round", err)
	}
	if err := os.RemoveAll(filepath.Join(r, ".edikt/state/review/rounds")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, recapBytes(t, r, s1, "round-1.md")) || second != string(recapBytes(t, r, s2, "round-2.md")) {
		t.Fatal("clean removed recaps")
	}
	ignored := tg(t, r, "check-ignore", filepath.Join(RecapDirectory(r), s1.ReviewID, "round-1.md"))
	if !strings.Contains(ignored, "round-1.md") {
		t.Fatal("recap not ignored")
	}
	es := recordedEvents(t)
	if len(es) != 3 || es[1].Fixed != 1 || es[1].Disputed != 1 || es[2].Fixed != 1 {
		t.Fatal(es)
	}
}

func TestRecapUnmeasuredAndWriteOnce(t *testing.T) {
	r := sessionRepo(t, "")
	s := roundPrepare(t, Service{r}, Request{}, 1)
	state, err := openState(r)
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	s.Tree = "unavailable"
	if err := writeRecap(state, s, failure(os.ErrNotExist), roundReport{}); err != nil {
		t.Fatal(err)
	}
	name := "round-1.attempt-" + s.RunID
	first := recapBytes(t, r, s, name+".md")
	firstPatch := recapBytes(t, r, s, name+".patch")
	if !strings.Contains(string(first), "unmeasured: snapshot diff unavailable") || !strings.Contains(string(first), "unmeasured: no validated round evaluation") {
		t.Fatal(string(first))
	}
	if err := writeRecap(state, s, result(0, "clean", ""), roundReport{}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, recapBytes(t, r, s, name+".md")) || !bytes.Equal(firstPatch, recapBytes(t, r, s, name+".patch")) {
		t.Fatal("recap rewritten")
	}
	if !strings.Contains(string(first), "see "+name+".patch") {
		t.Fatal("attempt links the wrong patch", string(first))
	}
	if _, err := os.Stat(filepath.Join(RecapDirectory(r), s.ReviewID, "round-1.md")); !os.IsNotExist(err) {
		t.Fatal("attempt reserved the completed round's name", err)
	}
	out := result(0, "clean", "")
	out.Evaluation = &Evaluation{}
	if err := writeRecap(state, s, out, roundReport{Completed: true}); err != nil {
		t.Fatal(err)
	}
	completed := recapBytes(t, r, s, "round-1.md")
	completedPatch := recapBytes(t, r, s, "round-1.patch")
	if !strings.Contains(string(completed), "Outcome: clean") {
		t.Fatal(string(completed))
	}
	if err := writeRecap(state, s, failure(os.ErrNotExist), roundReport{Completed: true}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(completed, recapBytes(t, r, s, "round-1.md")) || !bytes.Equal(completedPatch, recapBytes(t, r, s, "round-1.patch")) {
		t.Fatal("completed recap rewritten")
	}
}

func TestRecapRetry(t *testing.T) {
	for _, outcome := range []string{"stale", "not-reviewed", "incomplete", "no-grounded-findings"} {
		t.Run(outcome, func(t *testing.T) {
			r := sessionRepo(t, "review:\n  rounds: 5\n")
			svc := Service{r}
			put(t, r, "other.go", "other violation\n")
			s1 := roundPrepare(t, svc, Request{}, 1)
			roundReply(t, r, s1, []Finding{mustFinding("code.go", "1"), mustFinding("other.go", "1")})
			if got := svc.Record("local", ""); got.Code != 20 {
				t.Fatal(got)
			}
			first := recapBytes(t, r, s1, "round-1.md")
			firstPatch := recapBytes(t, r, s1, "round-1.patch")
			put(t, r, ".edikt/state/review/run/local/responses.txt", "F1: fixed: repaired\nF2: dispute: intentional behaviour\n")
			attempt := roundPrepare(t, svc, Request{}, 2)
			resolutions := []Resolution{{"F1", "fixed"}, {"F2", "fixed"}}
			roundReply(t, r, attempt, nil, resolutions...)
			var got Result
			switch outcome {
			case "stale":
				put(t, r, "late.go", "added during the failed attempt\n")
				got = svc.Record("local", "")
			case "not-reviewed":
				got = svc.RecordData("local", "", nil, fmt.Errorf("dispatch exited 1"))
			case "incomplete":
				var v Verdict
				data, err := os.ReadFile(filepath.Join(r, ".edikt/state/review/run/local/verdict.json"))
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(data, &v); err != nil {
					t.Fatal(err)
				}
				v.PartsRead = []string{"not-the-issued-nonce"}
				data, err = json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				got = svc.RecordData("local", "", data, nil)
			case "no-grounded-findings":
				f := mustFinding("code.go", "1")
				f.Sentence = "S999"
				roundReply(t, r, attempt, []Finding{f}, resolutions...)
				got = svc.Record("local", "")
			}
			if got.Outcome != outcome {
				t.Fatal(got)
			}
			name := "round-2.attempt-" + attempt.RunID
			failed := recapBytes(t, r, attempt, name+".md")
			failedPatch := recapBytes(t, r, attempt, name+".patch")
			if !strings.Contains(string(failed), "Outcome: "+outcome) || !strings.Contains(string(failed), "see "+name+".patch") {
				t.Fatal(string(failed))
			}
			if _, err := os.Stat(filepath.Join(RecapDirectory(r), attempt.ReviewID, "round-2.md")); !os.IsNotExist(err) {
				t.Fatal("failed attempt took the round's name", err)
			}
			retry := roundPrepare(t, svc, Request{}, 2)
			if retry.ReviewID != attempt.ReviewID || retry.RunID == attempt.RunID {
				t.Fatal("retry identity", attempt, retry)
			}
			want := "findings"
			findings := []Finding{mustFinding("code.go", "1")}
			if outcome == "not-reviewed" {
				want, findings = "clean", nil
			}
			roundReply(t, r, retry, findings, resolutions...)
			if got := svc.Record("local", ""); got.Outcome != want {
				t.Fatal(got)
			}
			second := recapBytes(t, r, retry, "round-2.md")
			secondPatch := recapBytes(t, r, retry, "round-2.patch")
			for _, text := range []string{"Outcome: " + want, "F2: fixed; F2: dispute: intentional behaviour"} {
				if !strings.Contains(string(second), text) {
					t.Fatalf("missing %q: %s", text, second)
				}
			}
			if outcome == "stale" && !strings.Contains(string(secondPatch), "+++ b/late.go") {
				t.Fatal("retry patch lost the edit made during the stale attempt", string(secondPatch))
			}
			if want == "findings" {
				if !strings.Contains(string(second), "## Regressed items\n> F1:") {
					t.Fatal("retry lost regression", string(second))
				}
				next := roundPrepare(t, svc, Request{}, 3)
				if !strings.Contains(next.Input.Prompt, "# Regressed findings") || !strings.Contains(next.Input.Prompt, "> F1:") {
					t.Fatal("retry lost next-round regression", next.Input.Prompt)
				}
				roundReply(t, r, next, nil, Resolution{"F3", "fixed"})
				if got := svc.Record("local", ""); got.Outcome != "clean" {
					t.Fatal(got)
				}
			}
			if err := os.RemoveAll(filepath.Join(r, ".edikt/state/review/rounds")); err != nil {
				t.Fatal(err)
			}
			for _, artifact := range []struct {
				name string
				data []byte
			}{
				{"round-1.md", first}, {"round-1.patch", firstPatch},
				{name + ".md", failed}, {name + ".patch", failedPatch},
				{"round-2.md", second}, {"round-2.patch", secondPatch},
			} {
				if !bytes.Equal(artifact.data, recapBytes(t, r, retry, artifact.name)) {
					t.Fatal("recap changed or disappeared", artifact.name)
				}
			}
		})
	}
}

func TestRecapEarlyRoundReturnIsAttempt(t *testing.T) {
	r := sessionRepo(t, "")
	s := roundPrepare(t, Service{r}, Request{}, 1)
	state, err := openState(r)
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	e := Evaluation{Reason: "evaluation unavailable"}
	var report roundReport
	out, err := finishRound(state, s, Verdict{Status: "clean"}, &e, &report)
	if err != nil {
		t.Fatal(err)
	}
	out.Evaluation = &e
	if err := writeRecap(state, s, out, report); err != nil {
		t.Fatal(err)
	}
	recapBytes(t, r, s, "round-1.attempt-"+s.RunID+".md")
	if _, err := os.Stat(filepath.Join(RecapDirectory(r), s.ReviewID, "round-1.md")); !os.IsNotExist(err) {
		t.Fatal("early return reserved the completed round's name", err)
	}
}

func TestRecapConfirmedRegression(t *testing.T) {
	r := sessionRepo(t, "review:\n  rounds: 5\n")
	svc := Service{r}
	put(t, r, "other.go", "another finding\n")
	s := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1"), mustFinding("other.go", "1")})
	if got := svc.Record("local", ""); got.Code != 20 {
		t.Fatal(got)
	}
	s = roundPrepare(t, svc, Request{}, 2)
	roundReply(t, r, s, nil, Resolution{"F1", "fixed"}, Resolution{"F2", "persists"})
	if got := svc.Record("local", ""); got.Code != 20 {
		t.Fatal(got)
	}
	s = roundPrepare(t, svc, Request{}, 3)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1")}, Resolution{"F2", "fixed"})
	if got := svc.Record("local", ""); got.Code != 20 {
		t.Fatal(got)
	}
	if text := string(recapBytes(t, r, s, "round-3.md")); !strings.Contains(text, "## Regressed items\n> F1:") {
		t.Fatal(text)
	}
	s = roundPrepare(t, svc, Request{}, 4)
	if !strings.Contains(s.Input.Prompt, "# Regressed findings") || !strings.Contains(s.Input.Prompt, "> F1:") {
		t.Fatal(s.Input.Prompt)
	}
	roundReply(t, r, s, nil, Resolution{"F3", "fixed"})
	if got := svc.Record("local", ""); got.Code != 0 {
		t.Fatal(got)
	}
}

func TestRecapWaivers(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(map[bool]string{false: "applied", true: "expired"}[expired], func(t *testing.T) {
			r, svc := waiverFixture(t, false)
			save(t, r, tg(t, r, "rev-parse", "HEAD"))
			tg(t, r, "update-ref", "refs/heads/main", tg(t, r, "rev-parse", "HEAD"))
			code := strings.Repeat("padding\n", 9) + "bad one\nbad two\nbad three\n" + "changed tree\n"
			if expired {
				code = strings.Repeat("padding\n", 9) + "new one\nnew two\nnew three\n"
			}
			put(t, r, "code.go", code)
			s := roundPrepare(t, svc, Request{}, 1)
			roundReply(t, r, s, []Finding{mustFinding("code.go", "10-12")})
			got := svc.Record("local", "")
			want := "waived F1"
			if expired {
				want = "expired waiver F1"
			}
			if !strings.Contains(string(recapBytes(t, r, s, "round-1.md")), want) {
				t.Fatal(got)
			}
			es := recordedEvents(t)
			last := es[len(es)-1]
			if len(last.Findings) != 1 {
				t.Fatal(last)
			}
			if !expired && (last.Findings[0].Outcome != "waived" || got.Code != 0) {
				t.Fatal(last, got)
			}
			if expired && got.Code != 22 {
				t.Fatal(got)
			}
		})
	}
}

func TestRecapUnconfirmedFix(t *testing.T) {
	r := sessionRepo(t, "review:\n  rounds: 5\n")
	svc := Service{r}
	s := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1")})
	if got := svc.Record("local", ""); got.Code != 20 {
		t.Fatal(got)
	}
	put(t, r, ".edikt/state/review/run/local/responses.txt", "F1: fixed: repaired\n")
	s = roundPrepare(t, svc, Request{}, 2)
	roundReply(t, r, s, nil)
	if got := svc.Record("local", ""); got.Code != 20 {
		t.Fatal(got)
	}
	text := string(recapBytes(t, r, s, "round-2.md"))
	if !strings.Contains(text, "## Regressed items\nnone\n") {
		t.Fatal("retained evidence misreported as a new regression", text)
	}
	if es := recordedEvents(t); es[len(es)-1].Fixed != 0 {
		t.Fatal("unconfirmed fix counted", es)
	}
}

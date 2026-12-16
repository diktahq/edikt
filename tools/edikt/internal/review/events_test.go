package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func recordedEvents(t *testing.T) []Event {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("EDIKT_ROOT"), "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var events []Event
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var e Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}
	return events
}

func TestEventShape(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{r}
	s := roundPrepare(t, svc, Request{Trigger: "phase-end"}, 1)
	sessionVerdict(t, r, s, "findings")
	if got := svc.Record("local", "measured-model"); got.Code != 20 {
		t.Fatal(got)
	}
	events := recordedEvents(t)
	if len(events) != 1 {
		t.Fatal(events)
	}
	e := events[0]
	if e.Type != "review" || e.ProjectRoot != r || e.DiffRoot != r || e.ReviewID != s.ReviewID || e.Trigger != "phase-end" || e.Mode != "standard" || e.Round != 1 || e.Base != s.Base.Tree || e.Tree != s.Tree || e.DurationMS < 0 || e.Model != "measured-model" || e.Outcome != "findings" || len(e.RecordsRead) == 0 || e.InputTokens != s.Input.InputBytes/4 || e.TokenEstimate != "estimated (bytes/4)" {
		t.Fatalf("incorrect event: %+v", e)
	}
	if len(e.Findings) != 1 || !e.Findings[0].Grounded || e.Findings[0].Force != "must" || e.Findings[0].Outcome != "findings" || e.Findings[0].SentenceHash == "" {
		t.Fatal(e.Findings)
	}
	data, _ := json.Marshal(e)
	var fields map[string]json.RawMessage
	json.Unmarshal(data, &fields)
	for _, key := range []string{"event", "timestamp", "project_root", "review_id", "trigger", "mode", "round", "base", "tree", "records_read", "findings", "outcome", "duration_ms", "model", "input_tokens", "input_tokens_measurement", "cost"} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("missing %s", key)
		}
	}
	var findings []map[string]json.RawMessage
	json.Unmarshal(fields["findings"], &findings)
	for _, key := range []string{"record", "sentence_hash", "rule_id", "grounded", "force", "outcome"} {
		if _, ok := findings[0][key]; !ok {
			t.Fatalf("missing finding %s", key)
		}
	}
	if got := svc.Record("local", ""); got.Code != 21 || len(recordedEvents(t)) != 1 {
		t.Fatal("consumed record emitted another event", got)
	}
}

func TestUnmeasuredCost(t *testing.T) {
	isolate(t)
	for _, cost := range []any{nil, float64(0), "", "guessed"} {
		if err := AppendEvent(Event{Cost: cost}); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range recordedEvents(t) {
		if e.Cost != "unmeasured" {
			t.Fatal(e.Cost)
		}
	}
}

func TestUnknownModel(t *testing.T) {
	r := sessionRepo(t, "")
	s := roundPrepare(t, Service{r}, Request{}, 1)
	sessionVerdict(t, r, s, "clean")
	if got := (Service{r}).Record("local", ""); got.Code != 0 {
		t.Fatal(got)
	}
	if e := recordedEvents(t)[0]; e.Model != "unknown" || e.Cost != "unmeasured" {
		t.Fatal(e)
	}
	if got := (Service{r}).Prepare(Request{}); got.Code != 0 || len(recordedEvents(t)) != 1 {
		t.Fatal("cached result emitted another event", got)
	}
}

func TestEventFailuresAndPrepareOutcomes(t *testing.T) {
	for _, kind := range []string{"off", "nothing", "over-budget", "invalid", "stale", "incomplete"} {
		t.Run(kind, func(t *testing.T) {
			config := ""
			if kind == "off" {
				config = "review:\n  mode: off\n"
			}
			if kind == "over-budget" {
				config = "review:\n  budget_tokens: 1\n"
			}
			r := sessionRepo(t, config)
			if kind == "nothing" {
				put(t, r, "code.go", "safe\n")
			}
			svc := Service{r}
			got := svc.Prepare(Request{})
			if got.Code == 10 {
				s := loadSession(t, r)
				sessionVerdict(t, r, s, "clean")
				if kind == "invalid" {
					put(t, r, ".edikt/state/review/run/local/verdict.json", "invalid")
				}
				if kind == "stale" {
					put(t, r, "code.go", "stale tree\n")
				}
				if kind == "incomplete" {
					roundReply(t, r, s, nil)
					data, _ := os.ReadFile(filepath.Join(r, ".edikt/state/review/run/local/verdict.json"))
					var v Verdict
					json.Unmarshal(data, &v)
					v.PartsRead = []string{}
					data, _ = json.Marshal(v)
					put(t, r, ".edikt/state/review/run/local/verdict.json", string(data))
				}
				got = svc.Record("local", "")
			}
			es := recordedEvents(t)
			if len(es) != 1 || es[0].Outcome != outcomeWord(got.Outcome) || es[0].Model != "unknown" {
				t.Fatal(got, es)
			}
		})
	}
}

func TestEventConcurrentAppend(t *testing.T) {
	isolate(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Go(func() {
			if err := AppendEvent(Event{Outcome: "clean"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(recordedEvents(t)) != 20 {
		t.Fatal("lost event")
	}
}

func TestSummaryLine(t *testing.T) {
	isolate(t)
	project := resolvedTempDir(t)
	now := time.Now().UTC()
	line, err := SummaryLine(project, now)
	if err != nil || !strings.Contains(line, "none were recorded") || !strings.Contains(line, "not reviewed 0;") || !strings.Contains(line, "incomplete 0;") || !strings.Contains(line, "stale 0;") {
		t.Fatal(line, err)
	}
	for _, word := range outcomeWords {
		if err := AppendEvent(Event{ProjectRoot: project, Timestamp: now, Outcome: word, Fixed: 2, Disputed: 1, DurationMS: 1000, Cost: float64(0.25)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []Event{
		{ProjectRoot: project, Timestamp: now.Add(-12*time.Hour - time.Second), Outcome: "clean", Fixed: 99},
		{ProjectRoot: project, Timestamp: now.Add(time.Second), Outcome: "clean"},
		{ProjectRoot: resolvedTempDir(t), Timestamp: now, Outcome: "clean"},
	} {
		if err := AppendEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	line, err = SummaryLine(project, now)
	if err != nil || strings.Contains(line, "\n") {
		t.Fatal(line, err)
	}
	for _, word := range outcomeWords {
		if !strings.Contains(line, word+" 1;") {
			t.Fatalf("%s missing: %s", word, line)
		}
	}
	for _, want := range []string{"findings fixed 22;", "findings disputed 11;", "time 11s;", "cost 2.7500;", "recaps " + RecapDirectory(project)} {
		if !strings.Contains(line, want) {
			t.Fatalf("missing %q: %s", want, line)
		}
	}
	if err := AppendEvent(Event{ProjectRoot: project, Timestamp: now, Outcome: "findings", Incomplete: true, Findings: []EventFinding{{Outcome: "waived"}}}); err != nil {
		t.Fatal(err)
	}
	line, err = SummaryLine(project, now)
	if err != nil || !strings.Contains(line, "cost n/a;") || !strings.Contains(line, "incomplete 2;") || !strings.Contains(line, "waived 2;") {
		t.Fatal(line, err)
	}
}

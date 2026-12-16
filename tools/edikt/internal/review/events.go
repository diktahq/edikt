package review

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/ediktpaths"
)

type EventFinding struct {
	Record       string  `json:"record"`
	SentenceHash string  `json:"sentence_hash"`
	RuleID       *string `json:"rule_id"`
	Grounded     bool    `json:"grounded"`
	Force        string  `json:"force"`
	Outcome      string  `json:"outcome"`
}

// Event records only measurements available to the binary. Token counts are
// estimates; neither a model nor a monetary charge can be inferred from them.
type Event struct {
	Type          string          `json:"event"`
	Timestamp     time.Time       `json:"timestamp"`
	ProjectRoot   string          `json:"project_root"`
	DiffRoot      string          `json:"diff_root"`
	ReviewID      string          `json:"review_id"`
	RunID         string          `json:"run_id"`
	Trigger       string          `json:"trigger"`
	Mode          string          `json:"mode"`
	Round         int             `json:"round"`
	Base          string          `json:"base"`
	Tree          string          `json:"tree"`
	RecordsRead   []RecordReceipt `json:"records_read"`
	Findings      []EventFinding  `json:"findings"`
	Outcome       string          `json:"outcome"`
	Incomplete    bool            `json:"incomplete"`
	DurationMS    int64           `json:"duration_ms"`
	Model         string          `json:"model"`
	InputTokens   int             `json:"input_tokens"`
	TokenEstimate string          `json:"input_tokens_measurement"`
	Cost          any             `json:"cost"`
	Fixed         int             `json:"findings_fixed"`
	Disputed      int             `json:"findings_disputed"`
}

func outcomeWord(word string) string {
	switch word {
	case "not-reviewed", "not_reviewed":
		return "not reviewed"
	case "over-budget":
		return "incomplete"
	case "nothing-to-review":
		return "nothing to review"
	case "no-grounded-findings":
		return "no grounded findings"
	}
	return word
}

func reviewEvent(project string, s Session, out Result, report roundReport, model string, now time.Time) Event {
	if resolved, err := resolvedPath(project); err == nil {
		project = resolved
	}
	e := Event{Type: "review", Timestamp: now.UTC(), ProjectRoot: project, DiffRoot: s.DiffRoot,
		ReviewID: s.ReviewID, RunID: s.RunID, Trigger: s.Trigger, Mode: s.Config.Mode,
		Round: s.Round, Base: s.Base.Tree, Tree: s.Tree, Outcome: outcomeWord(out.Outcome),
		RecordsRead: []RecordReceipt{}, Findings: []EventFinding{}, Model: model,
		DurationMS: max(0, now.Sub(s.CreatedAt).Milliseconds()), TokenEstimate: "estimated (bytes/4)", Cost: "unmeasured",
		Fixed: len(report.Fixed), Disputed: disputedResponses(s.Responses)}
	if s.Input != nil {
		e.InputTokens = s.Input.InputBytes / 4
	}
	if out.Evaluation != nil {
		e.RecordsRead = append(e.RecordsRead, out.Evaluation.RecordsRead...)
		e.Incomplete = out.Evaluation.Incomplete
		for _, f := range out.Evaluation.Findings {
			word := "ungrounded"
			if f.Grounded {
				word = e.Outcome
				if f.Force == "should" {
					word = "surfaced"
				}
			}
			e.Findings = append(e.Findings, EventFinding{f.Record, f.SentenceHash, f.RuleID, f.Grounded, f.Force, word})
		}
	}
	for _, f := range report.Waived {
		e.Findings = append(e.Findings, EventFinding{f.Record, f.SentenceHash, f.RuleID, f.Grounded, f.Force, "waived"})
	}
	return e
}

// AppendEvent serializes a whole JSON line in one append, with an advisory
// lock for concurrent review writers sharing the active installation's log.
func AppendEvent(e Event) error {
	root, err := ediktpaths.ResolveEdiktRoot()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	e.Type = "review"
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}
	if e.Model == "" {
		e.Model = "unknown"
	}
	e.TokenEstimate = "estimated (bytes/4)"
	if _, ok := measuredCost(e.Cost); !ok {
		e.Cost = "unmeasured"
	}
	e.Outcome = outcomeWord(e.Outcome)
	if e.RecordsRead == nil {
		e.RecordsRead = []RecordReceipt{}
	}
	if e.Findings == nil {
		e.Findings = []EventFinding{}
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(root, "events.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	return errors.Join(err, f.Sync())
}

func measuredCost(value any) (float64, bool) {
	n, ok := value.(float64)
	return n, ok && n > 0 && !math.IsInf(n, 0) && !math.IsNaN(n)
}

func disputedResponses(responses []string) int {
	seen := map[string]bool{}
	for _, line := range responses {
		if id, _, ok := strings.Cut(line, ": dispute: "); ok {
			seen[id] = true
		}
	}
	return len(seen)
}

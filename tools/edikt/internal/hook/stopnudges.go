package hook

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
)

const (
	stopNudgeCompletionAsk = "check this phase's acceptance criteria against the work before you say it is done"
	stopNudgeDocGapAsk     = "update the documentation this change left stale before you finish"
	stopNudgeSubject       = `[A-Za-z0-9._/:\- ]{1,80}`
)

var (
	stopNudgeSubjectRe = regexp.MustCompile(`^` + stopNudgeSubject + `$`)
	// Revalidate queued text at the file boundary: only the two fixed asks,
	// an allowlisted subject, and a fingerprint may reach prompt context.
	stopNudgeLineRe = regexp.MustCompile(`^edikt noticed (completion-claim for ` + stopNudgeSubject + `: ` +
		regexp.QuoteMeta(stopNudgeCompletionAsk) + `|doc-gap for ` + stopNudgeSubject + `: ` +
		regexp.QuoteMeta(stopNudgeDocGapAsk) + `) \[[a-f0-9]{16}\]$`)
)

func stopHookModelNudge(signal typedSignal, fingerprint string) string {
	if !stopNudgeSubjectRe.MatchString(signal.subject) {
		return ""
	}
	var ask string
	switch signal.kind {
	case "completion-claim":
		ask = stopNudgeCompletionAsk
	case "doc-gap":
		ask = stopNudgeDocGapAsk
	default:
		return ""
	}
	return fmt.Sprintf("edikt noticed %s for %s: %s [%s]", signal.kind, signal.subject, ask, fingerprint)
}

func stopHookReadNudges(path string) ([]string, error) {
	// A queue left by an attended Stop must not reach an unattended prompt.
	if os.Getenv("EDIKT_UNATTENDED") == "1" {
		return nil, nil
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var lines []string
	if err := json.Unmarshal(body, &lines); err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("empty stop nudge queue")
	}
	for _, line := range lines {
		if !stopNudgeLineRe.MatchString(line) {
			return nil, fmt.Errorf("invalid stop nudge line")
		}
	}
	return lines, nil
}

// stopHookQueueNudges appends to this session's pending prompt context. A
// temporary file in the same directory keeps partial JSON out of the reader.
func stopHookQueueNudges(root, sessionID string, lines []string) error {
	if os.Getenv("EDIKT_UNATTENDED") == "1" || !adapter.ValidSessionID(sessionID) || len(lines) == 0 {
		return nil
	}
	dir := filepath.Join(root, ".edikt", "state", "stop-nudges")
	path := filepath.Join(dir, sessionID+".json")
	pending, _ := stopHookReadNudges(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".nudge-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	encodeErr := json.NewEncoder(f).Encode(append(pending, lines...))
	closeErr := f.Close()
	if encodeErr != nil {
		return encodeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

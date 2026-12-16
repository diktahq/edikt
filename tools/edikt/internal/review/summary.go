package review

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/ediktpaths"
)

var outcomeWords = []string{"clean", "findings", "surfaced", "escalated", "waived", "not reviewed", "incomplete", "stale", "nothing to review", "no grounded findings", "off"}

func RecapDirectory(project string) string {
	return filepath.Join(project, ".edikt", "state", "review", "recaps")
}

// SummaryLine filters by the invoking checkout, never by git common-dir, so
// another worktree's reviews cannot inflate this checkout's session summary.
func SummaryLine(project string, now time.Time) (string, error) {
	project, err := resolvedPath(project)
	if err != nil {
		return "", err
	}
	root, err := ediktpaths.ResolveEdiktRoot()
	if err != nil {
		return "", err
	}
	counts := map[string]int{}
	count, fixed, disputed := 0, 0, 0
	var duration int64
	cost, allMeasured := 0.0, true
	f, err := os.Open(filepath.Join(root, "events.jsonl"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 4096), 16*1024*1024)
		for scanner.Scan() {
			var e Event
			if err = json.Unmarshal(scanner.Bytes(), &e); err != nil {
				return "", fmt.Errorf("review events: %w", err)
			}
			if e.Type != "review" || e.ProjectRoot != project || e.Timestamp.Before(now.Add(-12*time.Hour)) || e.Timestamp.After(now) {
				continue
			}
			count++
			word := outcomeWord(e.Outcome)
			counts[word]++
			if e.Incomplete && word != "incomplete" {
				counts["incomplete"]++
			}
			if word != "waived" {
				for _, f := range e.Findings {
					if f.Outcome == "waived" {
						counts["waived"]++
						break
					}
				}
			}
			fixed += e.Fixed
			disputed += e.Disputed
			duration += e.DurationMS
			if n, ok := measuredCost(e.Cost); ok {
				cost += n
			} else {
				allMeasured = false
			}
		}
		if err = scanner.Err(); err != nil {
			return "", err
		}
	}
	parts := []string{"Reviews (12h):"}
	if count == 0 {
		parts = append(parts, "none were recorded;")
	}
	for _, word := range outcomeWords {
		parts = append(parts, fmt.Sprintf("%s %d;", word, counts[word]))
	}
	charge := "n/a"
	if count > 0 && allMeasured {
		charge = fmt.Sprintf("%.4f", cost)
	}
	parts = append(parts, fmt.Sprintf("findings fixed %d; findings disputed %d; time %s; cost %s; recaps %s", fixed, disputed, (time.Duration(duration)*time.Millisecond).String(), charge, safeText(RecapDirectory(project), MaxPathBytes)))
	return strings.Join(parts, " "), nil
}

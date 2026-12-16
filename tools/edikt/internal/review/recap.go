package review

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type roundReport struct {
	Completed bool
	Fixed     []string
	Disputes  []string
	Waivers   []string
	Waived    []EvaluatedFinding
	Regressed []OpenFinding
}

func roundReportFor(s Session, v Verdict, e Evaluation) roundReport {
	var report roundReport
	for _, old := range s.Previous.Open {
		for _, resolution := range v.Resolutions {
			if resolution.FindingID != old.ID {
				continue
			}
			if resolution.State == "fixed" && !slices.ContainsFunc(e.GroundedFindings, func(f EvaluatedFinding) bool { return sameFinding(old.EvaluatedFinding, f) }) {
				report.Fixed = append(report.Fixed, old.ID)
			}
			for _, response := range s.Responses {
				if strings.HasPrefix(response, old.ID+": dispute: ") {
					report.Disputes = append(report.Disputes, old.ID+": "+resolution.State+"; "+response)
				}
			}
		}
	}
	candidates := slices.Clone(s.Previous.Fixed)
	for _, old := range s.Previous.Open {
		if slices.ContainsFunc(s.Responses, func(line string) bool { return strings.HasPrefix(line, old.ID+": fixed: ") }) {
			candidates = append(candidates, old)
		}
	}
	for _, old := range candidates {
		if slices.ContainsFunc(e.GroundedFindings, func(f EvaluatedFinding) bool { return sameFinding(old.EvaluatedFinding, f) }) && !slices.ContainsFunc(report.Regressed, func(f OpenFinding) bool { return sameFinding(old.EvaluatedFinding, f.EvaluatedFinding) }) {
			report.Regressed = append(report.Regressed, old)
		}
	}
	return report
}

func recapLines(b *strings.Builder, lines []string) {
	if len(lines) == 0 {
		b.WriteString("none\n")
	}
	for _, line := range lines {
		fmt.Fprintf(b, "> %s\n", safeText(line, MaxFindingTextBytes))
	}
}

// writeOnce never replaces a prior artifact, including on a retried round.
func writeOnce(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		root.Remove(name)
	}
	return err
}

func writeRecap(root *os.Root, s Session, out Result, report roundReport) error {
	if !runIDPattern.MatchString(s.ReviewID) || s.ReviewID == "." || s.ReviewID == ".." || s.Round < 1 {
		return errors.New("recap: invalid review id or round")
	}
	dir := filepath.Join("recaps", s.ReviewID)
	if err := root.MkdirAll(dir, 0700); err != nil {
		return err
	}
	stem := fmt.Sprintf("round-%d", s.Round)
	// Failed attempts must not reserve the write-once name of a round that
	// will be retried, even when an evaluation was available.
	if !report.Completed {
		if !runIDPattern.MatchString(s.RunID) {
			return errors.New("recap: invalid attempt run id")
		}
		stem += ".attempt-" + s.RunID
	}
	name := filepath.Join(dir, stem)
	previous := s.Base.Tree
	if n := len(s.Previous.Rounds); n > 0 {
		previous = s.Previous.Rounds[n-1].Tree
	}
	patch, err := Diff(s.DiffRoot, previous, s.Tree)
	if err != nil {
		patch = "unmeasured: snapshot diff unavailable: " + safeText(err.Error(), MaxReasonBytes) + "\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Review %s, round %d\n\nOutcome: %s\n\n## Findings\n", s.ReviewID, s.Round, safeText(out.Outcome, 128))
	if out.Evaluation == nil {
		fmt.Fprintf(&b, "unmeasured: %s\n", safeText(out.Text, MaxReasonBytes))
	} else {
		findings := slices.Clone(out.Evaluation.Findings)
		slices.SortFunc(findings, func(a, c EvaluatedFinding) int {
			return strings.Compare(findingOrder(a), findingOrder(c))
		})
		if len(findings) == 0 && len(report.Waived) == 0 {
			b.WriteString("none\n")
		}
		for _, f := range findings {
			text := SendBackText(f, s.Input)
			if !f.Grounded {
				text = "ungrounded " + f.Record + " " + f.Sentence + " check=" + f.FailedCheck
			}
			recapLines(&b, []string{text})
		}
		for _, f := range report.Waived {
			recapLines(&b, []string{"waived " + SendBackText(f, s.Input)})
		}
	}
	b.WriteString("\n## Patch\n")
	fmt.Fprintf(&b, "Snapshots: %s -> %s; see %s.patch.\n", previous, s.Tree, stem)
	if err != nil {
		b.WriteString(patch)
	}
	b.WriteString("\n## Responses (quoted data)\n")
	recapLines(&b, s.Responses)
	b.WriteString("\n## Disputes settled this round\n")
	if out.Evaluation == nil {
		b.WriteString("unmeasured: no validated round evaluation\n")
	} else {
		recapLines(&b, report.Disputes)
	}
	b.WriteString("\n## Waivers applied or expired\n")
	if out.Evaluation == nil {
		b.WriteString("unmeasured: no validated round evaluation\n")
	} else {
		recapLines(&b, report.Waivers)
	}
	b.WriteString("\n## Regressed items\n")
	var regressed []string
	for _, f := range report.Regressed {
		regressed = append(regressed, f.ID+": "+f.Render)
	}
	if out.Evaluation == nil {
		b.WriteString("unmeasured: no validated round evaluation\n")
	} else {
		recapLines(&b, regressed)
	}
	if err := writeOnce(root, name+".patch", []byte(patch)); err != nil {
		return err
	}
	return writeOnce(root, name+".md", []byte(b.String()))
}

func findingOrder(f EvaluatedFinding) string {
	return strings.Join([]string{f.Record, f.SentenceHash, f.Where.File, f.Where.LineRange, f.Class, f.Problem, f.Fix}, "\x00")
}

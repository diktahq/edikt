package govrun

import (
	"fmt"
	"os"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

// reportRecordCompileHints preserves the advisory body-drift count and names
// each active record needing source review, once even when several signals fire.
func reportRecordCompileHints(opts TwoPhaseOptions, pairs []sidecar.Pair, res *TwoPhaseResult) {
	var results []sidecar.BodyDriftResult
	var lines []string
	for _, p := range pairs {
		if p.Skip || p.Sidecar == nil {
			continue
		}
		if excluded, _ := statusExcluded(p); excluded {
			continue
		}
		r := p.Sidecar.CheckBodyDriftAgainstParent(opts.ProjectRoot, os.ReadFile)
		results = append(results, r)
		var reasons []string
		if r.Verdict == sidecar.BodyDrifted {
			reasons = append(reasons, "body-drift")
		}
		if body, err := os.ReadFile(p.ParentPath); err == nil {
			if len(p.Sidecar.SourceMissingRuleIDs(string(body))) > 0 {
				reasons = append(reasons, "rule-source-missing")
			}
			if strings.TrimSpace(p.Sidecar.BodyDigest) == "" && p.Sidecar.HasShiftedQuote(string(body)) {
				reasons = append(reasons, "unmeasured-shifted")
			}
		}
		if len(reasons) > 0 {
			lines = append(lines, fmt.Sprintf("  %s — %s — run %s", p.ArtifactID, strings.Join(reasons, ", "), p.CompileCommand()))
		}
	}
	summary := sidecar.SummarizeBodyDrift(results)
	res.BodyDrift = &summary
	if opts.JSONMode && opts.CheckOnly {
		return
	}
	w := opts.Stdout
	if opts.CheckOnly || opts.JSONMode {
		w = opts.Stderr
	}
	fmt.Fprintln(w, summary.ReportLine())
	for _, line := range lines {
		fmt.Fprintln(w, line)
	}
}

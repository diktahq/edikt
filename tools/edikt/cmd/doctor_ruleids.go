package cmd

import (
	"fmt"
	"io"

	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

// runRuleIDCheck reports identity collisions and counters that would reuse IDs.
func runRuleIDCheck(root string, w io.Writer) (errs int, ran bool) {
	pairs, err := sidecar.Discover(root, govrun.GovernanceDirs(root))
	if err != nil {
		fmt.Fprintf(w, "  ERROR: rule identity scan: %v\n", err)
		return 1, true
	}
	for _, p := range pairs {
		if p.Skip || p.Sidecar == nil {
			continue
		}
		if excluded, _ := sidecar.StatusExcluded(p.Kind, p.ParentPath); excluded {
			continue
		}
		ran = true
		for _, f := range sidecar.CheckRuleIDs(p.Sidecar) {
			fmt.Fprintf(w, "  ERROR: %s — %s — run edikt gov compile\n", p.ArtifactID, f)
			errs++
		}
	}
	return errs, ran
}

package govrun

import (
	"fmt"
	"os"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/parse"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

// SupersededActiveRec is a record that still compiles although an accepted
// record says it replaces it.
type SupersededActiveRec struct {
	ArtifactID string `json:"artifact_id"`
	ReplacedBy string `json:"replaced_by"`
}

// findSupersededActive looks for replacements only one side knows about. A
// record leaves the corpus by its OWN status, so `supersedes: ADR-901` on the
// new record retires nothing, and both sets of rules compile. The contradiction
// check cannot see it: "MUST use SQLite" and "MUST use PostgreSQL" have the same
// modality. pairs must hold the active records only.
func findSupersededActive(pairs []sidecar.Pair) []SupersededActiveRec {
	active := make(map[string]bool, len(pairs))
	for _, p := range pairs {
		active[p.ArtifactID] = true
	}
	var found []SupersededActiveRec
	for _, p := range pairs {
		data, err := os.ReadFile(p.ParentPath)
		if err != nil {
			continue // compile reports an unreadable record on its own terms
		}
		for _, id := range parse.SupersededIDs(data) {
			if active[id] && id != p.ArtifactID {
				found = append(found, SupersededActiveRec{ArtifactID: id, ReplacedBy: p.ArtifactID})
			}
		}
	}
	return found
}

func supersededActiveReport(recs []SupersededActiveRec) string {
	if len(recs) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Replaced but still active — %d record(s). Their rules are compiled next to the rules that replaced them:\n", len(recs))
	for _, r := range recs {
		fmt.Fprintf(&b, "  - %s is replaced by %s — change its status to \"Superseded by %s\"\n", r.ArtifactID, r.ReplacedBy, r.ReplacedBy)
	}
	return b.String()
}

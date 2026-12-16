package grounding

import (
	"strings"
	"testing"
)

func TestLocatedGrounding_SummaryNamesNormalizedEvidence(t *testing.T) {
	summary := (&Report{}).Summary()
	if !strings.Contains(summary, "uniquely") || !strings.Contains(summary, "whitespace") || strings.Contains(summary, "at the recorded lines") {
		t.Fatalf("outdated grounding claim: %s", summary)
	}
}

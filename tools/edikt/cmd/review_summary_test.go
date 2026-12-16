package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/review"
)

func TestReviewVerbSummary(t *testing.T) {
	r := reviewFixture(t, "", "Code MUST be safe.")
	t.Setenv("EDIKT_INVOKER", "/edikt:session")
	code, text := reviewCall(t, "summary")
	if code != 0 || !strings.Contains(text, "none were recorded") || !strings.Contains(text, review.RecapDirectory(r)) || strings.Count(text, "\n") != 1 {
		t.Fatal(code, text)
	}
	if code, text = reviewCall(t, "prepare"); code != 10 {
		t.Fatal(code, text)
	}
	s := reviewIssued(t, r)
	reviewReply(t, r, s, "clean")
	if code, text = reviewCall(t, "record"); code != 0 {
		t.Fatal(code, text)
	}
	code, text = reviewCall(t, "summary")
	if code != 0 || !strings.Contains(text, "clean 1;") || !strings.Contains(text, "cost n/a;") {
		t.Fatal(code, text)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("EDIKT_ROOT"), "events.jsonl"), []byte("broken\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if code, text = reviewCall(t, "summary"); code != 21 || !strings.Contains(text, "review events") {
		t.Fatal(code, text)
	}
}

package render

import (
	"regexp"
	"strings"
	"testing"
)

func instructionBlock(t *testing.T, enabled bool) string {
	t.Helper()
	block, err := RenderAgents(AgentsView{HostDir: ".host", HooksEnabled: enabled})
	if err != nil {
		t.Fatal(err)
	}
	own, _, _ := strings.Cut(block, "### Invariants")
	return own
}

func TestBlockSentenceOnlyWhenHooksEnabled(t *testing.T) {
	block := instructionBlock(t, true)
	const sentence = "Sessions with active edikt hooks begin with a line starting `edikt: `; if none is present, tell the user edikt hooks may not be running."
	if strings.Count(block, sentence) != 1 {
		t.Fatalf("want one advisory status sentence:\n%s", block)
	}
	if strings.Contains(instructionBlock(t, false), "`edikt: `") {
		t.Fatal("status sentence present with hooks disabled")
	}
}

func TestBlockSentenceAbsentWhenDisabled(t *testing.T) {
	for _, view := range []AgentsView{{HostDir: ".host"}, {HostDir: ".host", HooksEnabled: false}} {
		block, err := RenderAgents(view)
		if err != nil {
			t.Fatal(err)
		}
		for _, unwanted := range []string{"`edikt: `", "sessions with active edikt hooks", "edikt hooks may not be running"} {
			if strings.Contains(strings.ToLower(block), unwanted) {
				t.Errorf("disabled block mentions %q", unwanted)
			}
		}
	}
}

func assertReviewInstruction(t *testing.T, text string) {
	t.Helper()
	text = strings.Join(strings.Fields(text), " ")
	for _, want := range []string{
		"Run the review when a piece of work is complete and before a pull request",
		"give the reviewer only the prepared run directory",
		"no conversation summary and no statement of your own view of the change",
		"A review that did not run is not a pass.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	for _, pattern := range []string{`(?i)\benforce(?:s|d|ment)?\b`, `/edikt:[a-z]`} {
		if regexp.MustCompile(pattern).MatchString(text) {
			t.Errorf("instruction matches forbidden pattern %q", pattern)
		}
	}
}

func TestReviewInstructionText(t *testing.T) {
	assertReviewInstruction(t, instructionBlock(t, false))
}

func TestReviewInstructionInBlockAndSkill(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		assertReviewInstruction(t, instructionBlock(t, enabled))
	}
	skill, err := RenderCodexReview("/installed/review-launch.sh")
	if err != nil {
		t.Fatal(err)
	}
	assertReviewInstruction(t, skill)
}

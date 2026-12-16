package render

import (
	"strings"
	"testing"
)

// Red before the change: topic.md.tmpl:46 renders the checklist heading.
func TestTopicFile_NoChecklistSection(t *testing.T) {
	out := mustRenderTopic(t, TopicView{Name: "testing", Verification: []string{"unique verification item"}})
	for _, unwanted := range []string{"## Verification Checklist", "unique verification item"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("topic carries verification %q", unwanted)
		}
	}
}

// Paired retention control for topic.md.tmpl:40: reminders still have a home.
func TestTopicFile_KeepsNonRestatingReminder(t *testing.T) {
	out := mustRenderTopic(t, TopicView{Name: "testing", Reminders: []string{"inspect the failure output"}})
	if !strings.Contains(out, "## Reminders") || !strings.Contains(out, "- inspect the failure output") {
		t.Fatalf("non-restating reminder missing:\n%s", out)
	}
}

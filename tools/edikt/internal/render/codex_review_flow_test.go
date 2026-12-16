package render

import (
	"strings"
	"testing"
)

func TestReviewSubagentSkillFlow(t *testing.T) {
	skill, err := RenderCodexReview("/installed/review-launch.sh")
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for _, step := range []string{
		"EDIKT_INVOKER=ci edikt review route --host codex",
		"When the route is `subagent`:",
		"EDIKT_INVOKER=ci edikt review prepare",
		`agent_type="edikt-reviewer"`,
		`fork_turns="none"`,
		"read <run>/README.md and every part; return only the verdict JSON",
		"using a file-write tool, never a shell command",
		`EDIKT_INVOKER=ci edikt review record --host codex --dispatch-out "<run>/subagent-verdict.json" --dispatch-exit 0`,
		"When the route is `launcher`",
		`bash "/installed/review-launch.sh" --host codex`,
	} {
		at := strings.Index(skill, step)
		if at <= last {
			t.Fatalf("missing or out-of-order flow step %q", step)
		}
		last = at
	}
	for _, text := range []string{
		"Dispatch only\n   on exit 10",
		"including the final newline", "exact comparison is unavailable",
		"Only after an exact match", "**unmodified**", "--dispatch-exit 1", "--unattended",
		"no conversation summary and no statement of your own view of the change",
		"cannot\n   authenticate a schema-valid edit or a dropped finding",
		"A review that did not run is not a pass.",
	} {
		if !strings.Contains(skill, text) {
			t.Errorf("missing flow contract %q", text)
		}
	}
	for _, forbidden := range []string{"/edikt:", "EDIKT_INVOKER=ci edikt review waive", "EDIKT_INVOKER=ci edikt review set-mode", "model="} {
		if strings.Contains(skill, forbidden) {
			t.Errorf("skill includes forbidden instruction %q", forbidden)
		}
	}
}

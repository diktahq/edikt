package render

import (
	"strings"
	"testing"
)

// Sensitivity: index.md.tmpl:28 formerly rendered only a passive description.
func TestTopicRoute_FileTopic(t *testing.T) {
	out := mustRenderIndex(t, IndexView{TopicIndex: []TopicIndexRow{{
		Topic: "tooling", Description: "Build tools.", Patterns: []string{"*.sh"},
		Roots: []string{"a/", "b/", "c/"}, More: 2, RulesFile: ".claude/rules/governance/tooling.md",
	}}})
	want := "- **tooling** — Build tools.\n  Before you plan, create or edit anything under `*.sh`, `a/`, `b/`, `c/` (+2 more), read `.claude/rules/governance/tooling.md`.\n"
	if !strings.Contains(out, want) {
		t.Fatalf("missing route:\n%s", out)
	}
	if !strings.Contains(out, "Scoped rules load when you read a file they cover; each line above says what to read before that.\n") {
		t.Fatal("closing instruction missing")
	}
}

// Sensitivity: index.md.tmpl:28 formerly emitted a skill marker without a path.
func TestTopicRoute_SkillTopic(t *testing.T) {
	out := mustRenderIndex(t, IndexView{TopicIndex: []TopicIndexRow{{Topic: "process", Description: "Plan work.", SkillOnly: true, SkillFile: ".claude/skills/edikt-process/SKILL.md"}}})
	want := "- **process** — Plan work.\n  Before you plan or change anything this covers, load the `edikt-process` skill (`.claude/skills/edikt-process/SKILL.md`); this topic has no rules file.\n"
	if !strings.Contains(out, want) || strings.Contains(out, "*(skill") {
		t.Fatalf("missing skill route or retired marker:\n%s", out)
	}
}

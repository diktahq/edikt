package agentsmd_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/agentsmd"
	"gopkg.in/yaml.v3"
)

func TestCodexSkillAuthoringRendered(t *testing.T) {
	root := fixture(t)
	compiled(t, root)
	path := ".agents/skills/edikt-governance-authoring/SKILL.md"
	info, err := os.Lstat(filepath.Join(root, path))
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("authoring skill must be a regular file: %v", err)
	}
	body := read(t, root, path)
	parts := strings.SplitN(body, "---\n", 3)
	if len(parts) != 3 {
		t.Fatalf("missing frontmatter: %q", body)
	}
	var front map[string]string
	if err := yaml.Unmarshal([]byte(parts[1]), &front); err != nil {
		t.Fatal(err)
	}
	if len(front) != 2 || front["name"] != "edikt-governance-authoring" {
		t.Fatalf("unexpected frontmatter: %v", front)
	}
	for _, want := range []string{"before", "suggesting", "writing", "ADR", "invariant", "guideline"} {
		if !strings.Contains(front["description"], want) {
			t.Errorf("description missing %q", want)
		}
	}
	for _, want := range []string{"<!-- edikt:generated -->", ".claude/skills/edikt-governance-authoring/SKILL.md", "apply its gates", "do not run", "write the question down", "hand it back to the human", "absent", "give no verdict"} {
		if !strings.Contains(body, want) {
			t.Errorf("skill missing %q: %s", want, body)
		}
	}
	if regexp.MustCompile(`/edikt:[a-z]`).MatchString(body) {
		t.Fatal("skill contains an executable host command")
	}
	if len(body) > 1600 {
		t.Fatal("wrapper must remain short")
	}
}

func TestCodexSkillReviewRendered(t *testing.T) {
	root := fixture(t)
	compiled(t, root)
	path := ".agents/skills/edikt-review/SKILL.md"
	info, err := os.Lstat(filepath.Join(root, path))
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("review skill must be regular: %v", err)
	}
	body := read(t, root, path)
	parts := strings.SplitN(body, "---\n", 3)
	if len(parts) != 3 {
		t.Fatal("missing frontmatter")
	}
	var front map[string]string
	if err := yaml.Unmarshal([]byte(parts[1]), &front); err != nil {
		t.Fatal(err)
	}
	if len(front) != 2 || front["name"] != "edikt-review" || front["description"] == "" {
		t.Fatal(front)
	}
	for _, want := range []string{"<!-- edikt:generated -->", "--host codex", "review-launch.sh", "0", "20", "21", "22", "23", "24", "not reviewed", "not a pass", "outside", "waive", "set-mode", "Failure mode"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if regexp.MustCompile(`/edikt:[a-z]`).MatchString(body) {
		t.Fatal("host command in skill")
	}
	if strings.Contains(body, "bash templates/") {
		t.Fatal("launcher path must resolve from a lane")
	}
}

func TestCodexSkillSetMatchesBlock(t *testing.T) {
	skills, err := agentsmd.Skills()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, skill := range skills {
		names[skill.Name] = true
	}
	if len(names) != 2 || !names["edikt-governance-authoring"] || !names["edikt-review"] {
		t.Fatalf("unexpected shipped skills: %v", skills)
	}
	block := compiled(t, fixture(t))
	for _, match := range regexp.MustCompile("`(edikt-[a-z-]+)` skill").FindAllStringSubmatch(block, -1) {
		if !names[match[1]] {
			t.Errorf("unshipped skill %s", match[1])
		}
	}
	if !strings.Contains(block, "edikt-review") {
		t.Fatal("block must name review skill")
	}
}

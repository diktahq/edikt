package agentsmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/compile"
	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
)

// TestEXP012Render is an opt-in, test-only bridge to the production renderer.
// It consumes the fixture's compiled core, never the repository's own rules.
func TestEXP012Render(t *testing.T) {
	out := os.Getenv("EXP012_RENDER_OUT")
	if out == "" {
		t.Skip("EXP012_RENDER_OUT not set")
	}
	if !filepath.IsAbs(out) || !regexp.MustCompile(`^[A-Za-z0-9_./-]+$`).MatchString(out) || strings.Contains(out, "..") {
		t.Fatal("EXP012_RENDER_OUT must be a safe absolute path without traversal")
	}
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "test/fixtures/projects/exp012/base/.claude/rules/governance.md"))
	if err != nil {
		t.Fatal(err)
	}
	core := phaseb.AmbientCore{SkillOnlyRoutes: []string{"logging"}}
	rule := regexp.MustCompile(`^- (.+) \((INV-[0-9]+)\)$`)
	for _, line := range strings.Split(string(data), "\n") {
		m := rule.FindStringSubmatch(line)
		if m != nil {
			core.Invariants = append(core.Invariants, compile.Rule{Text: m[1] + " (ref: " + m[2] + ")", Source: m[2]})
		}
	}
	if len(core.Invariants) != 2 {
		t.Fatalf("fixture core: got %d invariants, want 2", len(core.Invariants))
	}
	block, err := Render(core, 32768, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, found, err := region(block); err != nil || !found {
		t.Fatalf("rendered region: found=%v, err=%v", found, err)
	}
	encoded, err := json.Marshal(map[string]string{"agents": block})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, encoded, 0600); err != nil {
		t.Fatal(err)
	}
}

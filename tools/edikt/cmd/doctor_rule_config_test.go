package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestDrift_ProjectRuleDeclarations(t *testing.T) {
	cases := []struct {
		name          string
		config        string
		installed     []string
		unreadable    bool
		missingConfig bool
		want          string
		missing       []string
		warns         int
	}{
		{"reproduced eight declarations", "rules:\n  code-quality: { include: all }\n  testing: { include: all }\n  security: { include: all }\n  git: { include: all }\n  go: { include: all }\n  api: { include: all }\n  docs: { include: all }\n  errors: { include: all }\n", []string{"governance"}, false, false, "WARN: rule packs — 8 of 8 declared in .edikt/config.yaml are NOT installed", []string{"code-quality", "testing", "security", "git", "go", "api", "docs", "errors"}, 8},
		{"absent rules", "base: docs\n", []string{"governance"}, false, false, "OK: rule packs — no packs declared in .edikt/config.yaml", nil, 0},
		{"null rules", "rules: null\n", nil, false, false, "OK: rule packs — no packs declared in .edikt/config.yaml", nil, 0},
		{"bare rules", "rules:\n", nil, false, false, "OK: rule packs — no packs declared in .edikt/config.yaml", nil, 0},
		{"tilde rules", "rules: ~\n", nil, false, false, "OK: rule packs — no packs declared in .edikt/config.yaml", nil, 0},
		{"empty rules", "rules: {}\n", nil, false, false, "OK: rule packs — no packs declared in .edikt/config.yaml", nil, 0},
		{"partial install", "rules:\n  code-quality: { include: all }\n  security: { include: all }\n", []string{"code-quality", "governance"}, false, false, "WARN: rule packs — 1 of 2 declared in .edikt/config.yaml are NOT installed", []string{"security"}, 1},
		{"unreadable config", "", nil, true, false, "WARN: rule packs — UNMEASURED", nil, 1},
		{"missing config", "", nil, false, true, "WARN: rule packs — UNMEASURED", nil, 1},
		{"malformed config", "rules: [\n", nil, false, false, "WARN: rule packs — UNMEASURED", nil, 1},
		{"invalid pack name", "rules: {../other: {}}\n", nil, false, false, "rules: invalid pack name", nil, 1},
		{"rules is not a mapping", "rules: [code-quality]\n", nil, false, false, "WARN: rule packs — UNMEASURED", nil, 1},
		{"retired pack", "rules: {}\n", []string{"old-pack", "governance"}, false, false, "retired: old-pack", nil, 1},
		{"declared retired pack", "rules:\n  old-pack: { include: all }\n", []string{"old-pack"}, false, false, "unknown: old-pack", nil, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			project, templates := stageManifestProject(t, []string{"architect", "sidecar-extractor", "governance-verifier"}, c.installed)
			// These cases measure missing shipped packs, so stage their templates.
			if c.name == "reproduced eight declarations" || c.name == "partial install" {
				for _, name := range c.missing {
					writeFile(t, filepath.Join(templates, "rules", "base", name+".md"), "# "+name+"\n")
				}
			}
			// A retired edikt pack must carry the ownership marker used by upgrade.
			if strings.Contains(c.name, "retired pack") {
				writeFile(t, filepath.Join(project, ".claude", "rules", "old-pack.md"), "<!-- edikt:generated -->\n# Old pack\n")
			}
			configPath := filepath.Join(project, ".edikt", "config.yaml")
			if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(configPath); err != nil {
				t.Fatal(err)
			}
			if c.unreadable {
				if err := os.Mkdir(configPath, 0o755); err != nil {
					t.Fatal(err)
				}
			} else if !c.missingConfig {
				writeFile(t, configPath, c.config)
			}
			var buf bytes.Buffer
			warns, ran := runManifestDriftCheck(project, templates, &buf)
			out := buf.String()
			if !ran || warns != c.warns || !strings.Contains(out, c.want) {
				t.Fatalf("ran=%t warnings=%d; want warnings=%d and %q\n%s", ran, warns, c.warns, c.want, out)
			}
			for _, name := range c.missing {
				if !strings.Contains(out, "missing: "+name+"\n") {
					t.Errorf("missing pack %q not named:\n%s", name, out)
				}
			}
			if len(c.missing) > 0 && !strings.Contains(out, "run /edikt:upgrade to install them") {
				t.Errorf("missing remedy:\n%s", out)
			}
			if strings.Contains(out, "retired: governance") || strings.Contains(out, "missing: code-quality") && c.name == "partial install" {
				t.Errorf("installed rule reported as drift:\n%s", out)
			}
			if c.name == "declared retired pack" && strings.Contains(out, "retired: old-pack") {
				t.Errorf("declared unknown pack was also classified as retired:\n%s", out)
			}
			if c.warns > 0 && strings.Contains(out, "OK: rule packs") {
				t.Errorf("unmeasured or drifted surface reported OK:\n%s", out)
			}
		})
	}
}

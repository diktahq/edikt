package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestDrift_RulesAlias(t *testing.T) {
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
	writeFile(t, filepath.Join(project, ".edikt", "config.yaml"), "defaults: &defaults\n  testing: {}\nrules: *defaults\n")
	var buf bytes.Buffer
	warns, ran := runManifestDriftCheck(project, templates, &buf)
	if !ran || warns != 1 || !strings.Contains(buf.String(), "missing: testing\n") || strings.Contains(buf.String(), "UNMEASURED") {
		t.Fatalf("mapping alias must declare its pack; ran=%v warns=%d:\n%s", ran, warns, buf.String())
	}
}

func TestManifestDrift_BlockSequenceWarningIsOneLine(t *testing.T) {
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
	writeFile(t, filepath.Join(project, ".edikt", "config.yaml"), "rules:\n  - code-quality\n  - testing\n")
	var buf bytes.Buffer
	warns, ran := runManifestDriftCheck(project, templates, &buf)
	out := buf.String()
	if !ran || warns != 1 || !strings.Contains(out, "rule packs — UNMEASURED") {
		t.Fatalf("want one unmeasured warning; ran=%v warns=%d:\n%s", ran, warns, out)
	}
	// Header, healthy agents, and the complete diagnostic: no YAML spillover.
	if strings.Count(out, "\n") != 3 {
		t.Errorf("block sequence diagnostic must occupy one line:\n%s", out)
	}
	for _, want := range []string{"sequence", "code-quality", "testing"} {
		if !strings.Contains(out, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, out)
		}
	}
}

func TestManifestDrift_OverrideRequiresInstallation(t *testing.T) {
	for _, installed := range []bool{false, true} {
		name := "override only"
		if installed {
			name = "installed override"
		}
		t.Run(name, func(t *testing.T) {
			project, templates := stageManifestProject(t,
				[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
			writeFile(t, filepath.Join(project, ".edikt", "config.yaml"), "rules:\n  team-pack: {}\n")
			writeFile(t, filepath.Join(project, ".edikt", "rules", "team-pack.md"), "# Team rules\n")
			if installed {
				writeFile(t, filepath.Join(project, ".claude", "rules", "team-pack.md"), "<!-- edikt:generated -->\n# Team rules\n")
			}
			var buf bytes.Buffer
			warns, ran := runManifestDriftCheck(project, templates, &buf)
			out := buf.String()
			if !ran || strings.Contains(out, "unknown: team-pack") || strings.Contains(out, "retired: team-pack") {
				t.Fatalf("override must be a known pack; ran=%v warns=%d:\n%s", ran, warns, out)
			}
			if installed {
				if warns != 0 || !strings.Contains(out, "OK: rule packs — 1 of 1 declared present") {
					t.Errorf("installed override must be healthy:\n%s", out)
				}
			} else if warns != 1 || !strings.Contains(out, "missing: team-pack\n") || !strings.Contains(out, "run /edikt:upgrade to install them") || strings.Contains(out, "OK: rule packs") {
				t.Errorf("override content still needs installing; warns=%d:\n%s", warns, out)
			}
		})
	}
}

func TestManifestDrift_RuleOverridesAtSupportedLocations(t *testing.T) {
	for _, location := range []string{"rules", "templates", "both"} {
		for _, state := range []string{"declared absent", "declared installed", "undeclared installed"} {
			t.Run(location+"/"+state, func(t *testing.T) {
				project, templates := stageManifestProject(t,
					[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
				if location == "rules" || location == "both" {
					writeFile(t, filepath.Join(project, ".edikt", "rules", "team-pack.md"), "# Current override\n")
				}
				if location == "templates" || location == "both" {
					writeFile(t, filepath.Join(project, ".edikt", "templates", "team-pack.md"), "# Legacy override\n")
				}
				if state != "undeclared installed" {
					writeFile(t, filepath.Join(project, ".edikt", "config.yaml"), "rules:\n  team-pack: {}\n")
				}
				if state != "declared absent" {
					writeFile(t, filepath.Join(project, ".claude", "rules", "team-pack.md"), "<!-- edikt:generated -->\n# Installed override\n")
				}
				var buf bytes.Buffer
				warns, ran := runManifestDriftCheck(project, templates, &buf)
				out := buf.String()
				if !ran || strings.Contains(out, "unknown: team-pack") || strings.Contains(out, "retired: team-pack") {
					t.Fatalf("supported override must remain known; ran=%v warns=%d:\n%s", ran, warns, out)
				}
				wantWarnings := 0
				if state == "declared absent" {
					wantWarnings = 1
					if !strings.Contains(out, "missing: team-pack\n") {
						t.Errorf("override still needs installation:\n%s", out)
					}
				}
				if warns != wantWarnings {
					t.Errorf("want %d warnings, got %d:\n%s", wantWarnings, warns, out)
				}
			})
		}
	}
}

func TestManifestDrift_RetiredOnlyHasRemedy(t *testing.T) {
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
	writeFile(t, filepath.Join(project, ".claude", "rules", "old-pack.md"), "<!-- edikt:generated -->\n# Old pack\n")
	var buf bytes.Buffer
	warns, ran := runManifestDriftCheck(project, templates, &buf)
	out := buf.String()
	if !ran || warns != 1 || !strings.Contains(out, "retired: old-pack") {
		t.Fatalf("want only retired pack warning; ran=%v warns=%d:\n%s", ran, warns, out)
	}
	for _, want := range []string{"edikt's old", "delete", "remove", "<!-- edikt:generated -->", "keep"} {
		if !strings.Contains(out, want) {
			t.Errorf("retired-only report lacks remedy %q:\n%s", want, out)
		}
	}
}

func TestManifestDrift_UnreadableRulePreservesResults(t *testing.T) {
	for _, targetIsDir := range []bool{false, true} {
		name, reason := "dangling symlink", "no such file"
		if targetIsDir {
			name, reason = "symlink to directory", "directory"
		}
		t.Run(name, func(t *testing.T) {
			project, templates := stageManifestProject(t,
				[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
			writeFile(t, filepath.Join(project, ".edikt", "config.yaml"), "rules:\n  testing: {}\n  unknown-pack: {}\n")
			writeFile(t, filepath.Join(project, ".claude", "rules", "old-pack.md"), "<!-- edikt:generated -->\n# Old pack\n")
			target := filepath.Join(t.TempDir(), "target")
			if targetIsDir {
				if err := os.Mkdir(target, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(target, filepath.Join(project, ".claude", "rules", "unreadable.md")); err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			warns, ran := runManifestDriftCheck(project, templates, &buf)
			out := buf.String()
			if !ran || warns != 4 || strings.Contains(out, "rule packs — UNMEASURED") {
				t.Errorf("unreadable file must not discard measured results; ran=%v warns=%d:\n%s", ran, warns, out)
			}
			for _, want := range []string{"missing: testing\n", "unknown: unknown-pack\n", "retired: old-pack\n", "not inspected: .claude/rules/unreadable.md", reason} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q:\n%s", want, out)
				}
			}
		})
	}
}

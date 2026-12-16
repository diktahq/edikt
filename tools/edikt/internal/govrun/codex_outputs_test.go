package govrun

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/agentsmd"
	"github.com/diktahq/edikt/tools/edikt/model"
)

func codexOutputFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude, codex]\n")
	codexWrite(t, root, "docs/architecture/invariants/INV-001-test.md", "---\nstatus: active\n---\n\n# Rule\n\n## Statement\n\nTest rule.\n")
	codexWrite(t, root, "docs/architecture/invariants/INV-001-test.edikt.yaml", "schema_version: 2\ntopic: testing\npath: docs/architecture/invariants/INV-001-test.md\nsignals: [rule]\ndirectives:\n  - text: \"Files MUST survive. (ref: INV-001)\"\n    intent: Preserve files.\n    source_excerpts:\n      - line_start: 9\n        line_end: 9\n        quote: Test rule.\n")
	old := codexSkills
	codexSkills = func() ([]agentsmd.Skill, error) {
		return []agentsmd.Skill{{Name: "edikt-test", Description: "Use for testing: file preservation.", Body: "Keep the files.\n"}}, nil
	}
	t.Cleanup(func() { codexSkills = old })
	return root
}

func codexRead(t *testing.T, root, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func codexCheck(t *testing.T, root string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	_, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: root, CheckOnly: true, NoWait: true, OnLoss: "accept", Stdout: &out, Stderr: &out}, model.RealClock{})
	return out.String(), err
}

func codexMustCompile(t *testing.T, root string) {
	t.Helper()
	if out, err := codexCompile(t, root); err != nil {
		t.Fatalf("compile: %v\n%s", err, out)
	}
}

func TestCompileCheckSeesStaleCodexOutput(t *testing.T) {
	root := codexOutputFixture(t)
	codexMustCompile(t, root)
	if out, err := codexCheck(t, root); err != nil {
		t.Fatalf("fresh check: %v\n%s", err, out)
	}
	path := "docs/architecture/invariants/INV-001-test.edikt.yaml"
	codexWrite(t, root, path, strings.Replace(codexRead(t, root, path), "Files MUST survive", "Files MUST persist", 1))
	if out, err := codexCheck(t, root); err == nil || !strings.Contains(out+err.Error(), "AGENTS.md") {
		t.Fatalf("statement drift: %v\n%s", err, out)
	}
	codexMustCompile(t, root)
	skill := filepath.Join(root, ".agents/skills/edikt-test/SKILL.md")
	original, err := os.ReadFile(skill)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "skill.md")
	if err := os.WriteFile(target, original, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(skill); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, skill); err != nil {
		t.Fatal(err)
	}
	if out, err := codexCheck(t, root); err == nil || !strings.Contains(out+err.Error(), ".agents/skills/edikt-test/SKILL.md") {
		t.Fatalf("symlink drift: %v\n%s", err, out)
	}
	before := codexSnapshot(t, root)
	if _, err := codexCompile(t, root); err == nil {
		t.Fatal("compile accepted symlink")
	}
	if !reflect.DeepEqual(before, codexSnapshot(t, root)) {
		t.Fatal("symlink collision changed outputs")
	}
}

func TestCodexRemovedFromPlatformsRemovesOutputs(t *testing.T) {
	for _, user := range []string{"# Project\r\n\nUnicode é\x00tail", "\n\nuser notes\n"} {
		t.Run(user, func(t *testing.T) {
			root := codexOutputFixture(t)
			codexWrite(t, root, "AGENTS.md", user)
			codexMustCompile(t, root)
			codexWrite(t, root, ".agents/skills/edikt-test/notes", "user notes\n")
			codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude]\n")
			if out, err := codexCheck(t, root); err == nil || !strings.Contains(out+err.Error(), "AGENTS.md") || !strings.Contains(out, ".agents/skills/edikt-test") {
				t.Fatalf("removal not stale: %v\n%s", err, out)
			}
			codexMustCompile(t, root)
			if got := codexRead(t, root, "AGENTS.md"); got != user {
				t.Fatalf("user bytes changed: %q", got)
			}
			if _, err := os.Lstat(filepath.Join(root, ".agents/skills/edikt-test/SKILL.md")); !os.IsNotExist(err) {
				t.Fatalf("generated skill remains: %v", err)
			}
			if got := codexRead(t, root, ".agents/skills/edikt-test/notes"); got != "user notes\n" {
				t.Fatal("extra user file changed")
			}
			if out, err := codexCheck(t, root); err != nil {
				t.Fatalf("check after removal: %v\n%s", err, out)
			}
		})
	}
}

func TestUserSkillUntouched(t *testing.T) {
	t.Run("removal", func(t *testing.T) {
		root := codexOutputFixture(t)
		codexWrite(t, root, ".agents/skills/my-skill/SKILL.md", "owned\x00\r\n")
		codexWrite(t, root, ".agents/skills/my-skill/data", "user data\n")
		before := codexSnapshot(t, filepath.Join(root, ".agents/skills/my-skill"))
		codexMustCompile(t, root)
		codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude]\n")
		codexMustCompile(t, root)
		if !reflect.DeepEqual(before, codexSnapshot(t, filepath.Join(root, ".agents/skills/my-skill"))) {
			t.Fatal("user skill changed")
		}
		if _, err := os.Lstat(filepath.Join(root, ".agents/skills/edikt-test")); !os.IsNotExist(err) {
			t.Fatalf("empty generated directory remains: %v", err)
		}
	})
	t.Run("collision", func(t *testing.T) {
		root := codexOutputFixture(t)
		codexWrite(t, root, ".agents/skills/edikt-test/SKILL.md", "user owns this\n")
		before := codexSnapshot(t, root)
		out, err := codexCompile(t, root)
		if err == nil || !strings.Contains(err.Error(), ".agents/skills/edikt-test/SKILL.md") {
			t.Fatalf("collision accepted: %v\n%s", err, out)
		}
		if !reflect.DeepEqual(before, codexSnapshot(t, root)) {
			t.Fatal("collision wrote files")
		}
		codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude]\n")
		codexMustCompile(t, root)
		if got := codexRead(t, root, ".agents/skills/edikt-test/SKILL.md"); got != "user owns this\n" {
			t.Fatal("unmarked skill removed")
		}
	})
}

func TestBlockOnlyAgentsMdDeleted(t *testing.T) {
	root := codexOutputFixture(t)
	codexMustCompile(t, root)
	codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude]\n")
	codexMustCompile(t, root)
	if _, err := os.Lstat(filepath.Join(root, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("block-only file remains: %v", err)
	}
}

func TestCodexSkillDeterministic(t *testing.T) {
	root := codexOutputFixture(t)
	codexMustCompile(t, root)
	path := ".agents/skills/edikt-test/SKILL.md"
	first := codexRead(t, root, path)
	if !strings.HasPrefix(first, "---\nname: edikt-test\ndescription:") || !strings.Contains(first, "\n---\n<!-- edikt:generated -->\nKeep the files.\n") {
		t.Fatalf("invalid skill format: %q", first)
	}
	p := filepath.Join(root, path)
	old := time.Unix(1000, 0)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	codexMustCompile(t, root)
	info, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || !info.ModTime().Equal(old) || codexRead(t, root, path) != first {
		t.Fatal("unchanged skill rewritten")
	}
	codexSkills = func() ([]agentsmd.Skill, error) { return nil, nil }
	if out, err := codexCheck(t, root); err == nil || !strings.Contains(out+err.Error(), path) {
		t.Fatalf("orphan not stale: %v\n%s", err, out)
	}
	codexMustCompile(t, root)
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Fatalf("orphan not removed: %v", err)
	}
	if out, err := codexCheck(t, root); err != nil {
		t.Fatalf("orphan check: %v\n%s", err, out)
	}
}

func TestCodexOutputPreflightProtectsBothTargets(t *testing.T) {
	for _, kind := range []string{"directory", "ancestor-symlink", "marker-substring", "removal-hash"} {
		t.Run(kind, func(t *testing.T) {
			root := codexOutputFixture(t)
			codexMustCompile(t, root)
			skill := filepath.Join(root, ".agents/skills/edikt-test/SKILL.md")
			switch kind {
			case "directory":
				if err := os.Remove(skill); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(skill, 0755); err != nil {
					t.Fatal(err)
				}
			case "ancestor-symlink":
				dir := filepath.Dir(skill)
				saved := dir + "-saved"
				if err := os.Rename(dir, saved); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(saved, dir); err != nil {
					t.Fatal(err)
				}
			case "marker-substring":
				codexWrite(t, root, ".agents/skills/edikt-test/SKILL.md", "user text <!-- edikt:generated -->\n")
			case "removal-hash":
				codexWrite(t, root, "AGENTS.md", strings.Replace(codexRead(t, root, "AGENTS.md"), "hard constraints", "tampered", 1))
				codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude]\n")
			}
			block := codexRead(t, root, "AGENTS.md")
			host := codexSnapshot(t, filepath.Join(root, ".claude"))
			source := "docs/architecture/invariants/INV-001-test.edikt.yaml"
			codexWrite(t, root, source, strings.Replace(codexRead(t, root, source), "Files MUST survive", "Files MUST persist", 1))
			out, err := codexCompile(t, root)
			if err == nil {
				t.Fatalf("accepted %s: %s", kind, out)
			}
			if codexRead(t, root, "AGENTS.md") != block || !reflect.DeepEqual(host, codexSnapshot(t, filepath.Join(root, ".claude"))) {
				t.Fatal("preflight failure changed managed outputs")
			}
			if kind == "removal-hash" && !strings.Contains(err.Error(), "hash mismatch") {
				t.Fatalf("wrong failure: %v", err)
			}
			if out, err := codexCheck(t, root); err == nil || !strings.Contains(out, "AGENTS.md") || !strings.Contains(out, ".agents/skills/edikt-test") {
				t.Fatalf("check missed drift: %v\n%s", err, out)
			}
		})
	}
}

func TestCompileWithSymlinkedCodexPaths(t *testing.T) {
	for _, config := range []struct {
		name    string
		body    string
		enabled bool
	}{
		{name: "default"},
		{name: "host-only", body: "platforms: [claude]\n"},
		{name: "codex-enabled", body: "platforms: [claude, codex]\n", enabled: true},
	} {
		for _, link := range []struct {
			path   string
			target string
			file   string
		}{
			{path: "AGENTS.md", target: "CLAUDE.md", file: "CLAUDE.md"},
			{path: ".agents", target: ".claude", file: ".claude/skills/shared/SKILL.md"},
			{path: ".agents/skills", target: "../.claude/skills", file: ".claude/skills/shared/SKILL.md"},
		} {
			t.Run(config.name+"/"+link.path, func(t *testing.T) {
				root := codexOutputFixture(t)
				codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude]\n")
				codexMustCompile(t, root)
				// Marked content in the shared tree must not be considered for
				// removal through a link. A linked instruction file is user-owned too.
				user := "---\nname: shared\ndescription: User skill.\n---\n<!-- edikt:generated -->\nUser bytes.\r\n"
				codexWrite(t, root, link.file, user)
				path := filepath.Join(root, link.path)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(link.target, path); err != nil {
					t.Fatal(err)
				}
				codexWrite(t, root, ".edikt/config.yaml", config.body)
				host := codexSnapshot(t, filepath.Join(root, ".claude"))
				for _, check := range []bool{false, true} {
					var out string
					var err error
					if check {
						out, err = codexCheck(t, root)
					} else {
						out, err = codexCompile(t, root)
					}
					if config.enabled {
						if err == nil || !strings.Contains(out+err.Error(), link.path) {
							t.Errorf("check=%t: expected refusal naming %s: %v\n%s", check, link.path, err, out)
						}
						if !reflect.DeepEqual(host, codexSnapshot(t, filepath.Join(root, ".claude"))) {
							t.Fatal("refusal changed host outputs")
						}
					} else if err != nil {
						t.Errorf("check=%t: host-only project refused: %v\n%s", check, err, out)
					}
					if got, err := os.Readlink(path); err != nil || got != link.target {
						t.Fatalf("check=%t: link changed: %q, %v", check, got, err)
					}
					if got := codexRead(t, root, link.file); got != user {
						t.Fatal("shared user file changed")
					}
					if link.path != "AGENTS.md" {
						if _, err := os.Lstat(filepath.Join(root, "AGENTS.md")); !os.IsNotExist(err) {
							t.Fatalf("unexpected AGENTS.md: %v", err)
						}
					} else if _, err := os.Lstat(filepath.Join(root, ".agents")); !os.IsNotExist(err) {
						t.Fatalf("unexpected skill tree: %v", err)
					}
				}
			})
		}
	}
}

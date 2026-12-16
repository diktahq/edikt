package govrun

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/model"
)

func codexWrite(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func codexSnapshot(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out[rel] = sha256.Sum256(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func codexCompile(t *testing.T, root string) (string, error) {
	t.Helper()
	var b bytes.Buffer
	_, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: root, NoWait: true, OnLoss: "accept", Stdout: &b, Stderr: &b}, model.RealClock{})
	return b.String(), err
}

func codexCopy(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("unexpected fixture symlink: %s", p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestCodexTargetLeavesClaudeTreeUnchanged fails at twophase.go:979: Merge is
// the only output target, so enabling codex produces no AGENTS.md.
func TestCodexTargetLeavesClaudeTreeUnchanged(t *testing.T) {
	t.Setenv("EDIKT_HEADLESS", "1")
	repo := filepath.Clean("../../../../")
	var baseline map[string][32]byte
	for _, platforms := range []string{"", "platforms: [claude]\n", "platforms: [claude, codex]\n"} {
		root := t.TempDir()
		for _, dir := range []string{"docs/architecture", "docs/guidelines"} {
			codexCopy(t, filepath.Join(repo, dir), filepath.Join(root, dir))
		}
		for _, name := range []string{"config.yaml", "topics.yaml"} {
			b, err := os.ReadFile(filepath.Join(repo, ".edikt", name))
			if err != nil {
				t.Fatal(err)
			}
			codexWrite(t, root, filepath.Join(".edikt", name), string(b))
		}
		p := filepath.Join(root, ".edikt/config.yaml")
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		// The repo config is now Codex-on; each case must choose its own platforms.
		var config []string
		for _, line := range strings.Split(string(b), "\n") {
			if !strings.HasPrefix(line, "platforms:") {
				config = append(config, line)
			}
		}
		codexWrite(t, root, ".edikt/config.yaml", strings.Join(config, "\n")+"\n"+platforms)
		out, err := codexCompile(t, root)
		if err != nil {
			t.Fatalf("compile: %v\n%s", err, out)
		}
		tree := codexSnapshot(t, filepath.Join(root, ".claude"))
		if len(tree) == 0 {
			t.Fatal("no compiled tree measured")
		}
		if baseline == nil {
			baseline = tree
		} else if !reflect.DeepEqual(baseline, tree) {
			t.Fatal("host tree differs when platforms changes")
		}
		_, err = os.Stat(filepath.Join(root, "AGENTS.md"))
		if strings.Contains(platforms, "codex") {
			if err != nil {
				t.Fatalf("Codex block missing: %v", err)
			}
			block, readErr := os.ReadFile(filepath.Join(root, "AGENTS.md"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			core, readErr := os.ReadFile(filepath.Join(root, ".claude/rules/governance.md"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			t.Logf("dogfood block=%d core=%d default-cap=16384 bytes", len(block), len(core))
			// This cap governs the AGENTS.md block; the ambient core also
			// carries intents and routes and has its own token budget.
			if len(block) > 16384 || len(core) == 0 || !strings.Contains(out, fmt.Sprintf("AGENTS.md block: %d bytes of 16384 (agents_md.max_block_bytes)", len(block))) {
				t.Fatalf("default-cap dogfood mismatch: %s", out)
			}

		} else {
			if !os.IsNotExist(err) {
				t.Fatal("unexpected AGENTS.md")
			}
			if _, err := os.Stat(filepath.Join(root, ".agents")); !os.IsNotExist(err) {
				t.Fatal("unexpected .agents")
			}
			if strings.Contains(out, "AGENTS.md block:") {
				t.Fatal("new output for default target")
			}
		}
	}
}

// TestPlatformsConfigValidation fails at govrun.go:80: the loader ignores
// platforms and twophase.go:333 proceeds to the compile lock.
func TestPlatformsConfigValidation(t *testing.T) {
	for _, value := range []string{"[codex]", "[claude, cursor]", "\"claude; rm -rf /\"", "null", "{}", "[]", "[claude, 7]"} {
		t.Run(value, func(t *testing.T) {
			root := t.TempDir()
			codexWrite(t, root, ".edikt/config.yaml", "platforms: "+value+"\n")
			before := codexSnapshot(t, root)
			out, err := codexCompile(t, root)
			if err == nil {
				t.Fatalf("accepted platforms %s: %s", value, out)
			}
			if !strings.Contains(err.Error(), "platforms") || !strings.Contains(err.Error(), fmt.Sprintf("%q", strings.Trim(value, "\""))) {
				t.Fatalf("diagnostic must name key and quoted value %q: %v", value, err)
			}
			if !reflect.DeepEqual(before, codexSnapshot(t, root)) {
				t.Fatal("invalid config wrote files")
			}
		})
	}
}

// TestMaxBlockBytesValidation fails at govrun.go:80: agents_md is ignored.
func TestMaxBlockBytesValidation(t *testing.T) {
	for _, value := range []string{"0", "-1", "12k", "null", "1.5", "true", "[]"} {
		t.Run(value, func(t *testing.T) {
			root := t.TempDir()
			codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude, codex]\nagents_md:\n  max_block_bytes: "+value+"\n")
			before := codexSnapshot(t, root)
			out, err := codexCompile(t, root)
			if err == nil {
				t.Fatalf("accepted cap %s: %s", value, out)
			}
			if !strings.Contains(err.Error(), "agents_md.max_block_bytes") || !strings.Contains(err.Error(), fmt.Sprintf("%q", value)) {
				t.Fatalf("diagnostic missing quoted value: %v", err)
			}
			if !reflect.DeepEqual(before, codexSnapshot(t, root)) {
				t.Fatal("invalid config wrote files")
			}
		})
	}
}

// TestCodexCompileWritesOnlyProjectOutputs fails at twophase.go:979: no block
// is emitted; snapshots ensure the positive control cannot pass vacuously.
func TestCodexCompileWritesOnlyProjectOutputs(t *testing.T) {
	home, codexHome := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("EDIKT_HOME", filepath.Join(home, ".edikt"))
	t.Setenv("CODEX_HOME", codexHome)
	codexWrite(t, home, ".codex/config.toml", "trust = 'preserve'\n")
	codexWrite(t, codexHome, "config.toml", "preserve\n")
	root := stageContradictionCorpus(t, map[string]string{"ADR-001": "Files MUST survive. (ref: ADR-001)"})
	codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude, codex]\n")
	before, hb, cb := codexSnapshot(t, root), codexSnapshot(t, home), codexSnapshot(t, codexHome)
	out, err := codexCompile(t, root)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	after := codexSnapshot(t, root)
	if _, ok := after["AGENTS.md"]; !ok {
		t.Fatal("no Codex output measured")
	}
	for p, b := range after {
		if old, ok := before[p]; ok && old == b {
			continue
		}
		if p != "AGENTS.md" && p != ".agents/skills/edikt-governance-authoring/SKILL.md" && p != ".agents/skills/edikt-review/SKILL.md" && !strings.HasPrefix(p, ".claude/") && !strings.HasPrefix(p, ".edikt/state/") {
			t.Errorf("unexpected write %s", p)
		}
	}
	for p, b := range before {
		if after[p] != b {
			t.Errorf("input changed: %s", p)
		}
	}
	if !reflect.DeepEqual(hb, codexSnapshot(t, home)) || !reflect.DeepEqual(cb, codexSnapshot(t, codexHome)) {
		t.Fatal("user scope changed")
	}
}

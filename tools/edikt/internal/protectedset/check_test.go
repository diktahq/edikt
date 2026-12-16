package protectedset

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvedProtection(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{".claude/rules/governance", "docs/architecture/decisions", "ordinary"} {
		if err := os.MkdirAll(filepath.Join(root, path), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, ".claude/rules/governance"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		"link/missing/deep.md":                    true,
		".CLAUDE/RULES/GOVERNANCE/other.md":       true,
		".codex/hooks.json":                       true,
		".edikt/topics.yaml":                      true,
		"docs/architecture/decisions/topics.yaml": false,
		"docs/architecture/decisions/source.md":   false,
		"ordinary/SKILL.md":                       false,
		"ordinary/manifest.yaml":                  false,
	} {
		match, err := NewChecker(root).Check(path)
		if err != nil || match.Protected != want {
			t.Errorf("%s: %+v, %v; want protected=%v", path, match, err, want)
		}
	}
	managed := filepath.Join(root, "docs/architecture/decisions/legacy.md")
	if err := os.WriteFile(managed, []byte("[edikt:start]: #\nmanaged\n[edikt:end]: #\n"), 0644); err != nil {
		t.Fatal(err)
	}
	match, err := NewChecker(root).Check(managed)
	if err != nil || !match.Protected {
		t.Fatalf("managed legacy source allowed: %+v %v", match, err)
	}
}

func TestResolvePreservesSymlinkDotDot(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".claude/rules/governance/deep"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, ".claude/rules/governance/deep"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	got, err := Resolve(root, "link/../new.md")
	want := filepath.Join(root, ".claude/rules/governance/new.md")
	if err != nil || got != want {
		t.Fatalf("%s != %s: %v", got, want, err)
	}
	match, err := NewChecker(root).Check("link/../new.md")
	if err != nil || !match.Protected {
		t.Fatalf("symlink dot-dot escaped guard: %+v %v", match, err)
	}
}

func TestInvalidPathsFailBeforeLookup(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"", "\x00", "AGENTS.md\n", "\xff", "a\tb"} {
		if _, err := Resolve(root, path); err == nil {
			t.Errorf("invalid path accepted: %q", path)
		}
	}
	if err := os.Symlink("missing", filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(root, "dangling/new.md"); err == nil {
		t.Fatal("dangling ancestor silently allowed")
	}
	if err := os.Mkdir(filepath.Join(root, "invalid\nname"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("invalid\nname", filepath.Join(root, "control")); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(root, "control/new.md"); err == nil {
		t.Fatal("control character in resolved link target allowed")
	}
}

func TestCacheExpiresWithInvocation(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ordinary"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".claude/rules/governance"), 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Join(root, "ordinary"), link); err != nil {
		t.Fatal(err)
	}
	match, err := NewChecker(root).Check("link/file.md")
	if err != nil || match.Protected {
		t.Fatalf("ordinary link denied: %+v %v", match, err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, ".claude/rules/governance"), link); err != nil {
		t.Fatal(err)
	}
	match, err = NewChecker(root).Check("link/file.md")
	if err != nil || !match.Protected {
		t.Fatalf("stale cache allowed managed target: %+v %v", match, err)
	}
}

func BenchmarkGuardCachedPath(b *testing.B) {
	checker := NewChecker(b.TempDir())
	if _, err := checker.Check(HooksPath); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if _, err := checker.Check(HooksPath); err != nil {
			b.Fatal(err)
		}
	}
}

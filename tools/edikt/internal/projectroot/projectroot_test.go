package projectroot

import (
	"os"
	"path/filepath"
	"testing"
)

// Red on the base: projectroot.go:20-21 accepted the global config.
func TestFind_SkipsGlobalEdiktDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("EDIKT_HOME", "")
	config := func(root string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, ".edikt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".edikt/config.yaml"), []byte("base: docs\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	config(home)
	if err := os.Mkdir(filepath.Join(home, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := Find(filepath.Join(home, "x")); ok {
		t.Errorf("global config accepted as project: %q", got)
	}
	project := filepath.Join(home, "proj")
	config(project)
	if got, ok := Find(filepath.Join(project, "sub")); !ok || got != project {
		t.Errorf("real project under HOME: got %q,%v, want %q,true", got, ok, project)
	}
	other := t.TempDir()
	config(other)
	t.Setenv("EDIKT_HOME", filepath.Join(other, ".edikt"))
	if got, ok := Find(filepath.Join(other, "sub")); ok {
		t.Errorf("explicit global config accepted as project: %q", got)
	}
	if got, ok := Find(home); !ok || got != home {
		t.Errorf("HOME is a project when global config is elsewhere: %q,%v", got, ok)
	}
	alias := filepath.Join(t.TempDir(), "global")
	if err := os.Symlink(filepath.Join(other, ".edikt"), alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDIKT_HOME", alias)
	if got, ok := Find(other); ok {
		t.Errorf("symlink to global config accepted as project: %q", got)
	}
	nested := filepath.Join(project, "nested")
	if err := os.MkdirAll(filepath.Join(nested, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, ".edikt"), filepath.Join(nested, ".edikt")); err != nil {
		t.Fatal(err)
	}
	if got, ok := Find(filepath.Join(nested, "sub")); !ok || got != project {
		t.Errorf("global alias must be skipped while walking to parent project: %q,%v", got, ok)
	}
	// A nonexistent global path still permits a real project (clean fallback).
	t.Setenv("EDIKT_HOME", filepath.Join(other, "missing", "..", "absent"))
	t.Setenv("EDIKT_ROOT", filepath.Join(project, ".edikt"))
	if got, ok := Find(project); !ok || got != project {
		t.Errorf("unresolvable global path or EDIKT_ROOT hid the project: %q,%v", got, ok)
	}
}

func TestFind_WalksParents(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".edikt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".edikt", "config.yaml"), []byte("x: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, ok := Find(sub)
	if !ok || got != root {
		t.Fatalf("Find(%s) = %q,%v; want %q,true", sub, got, ok, root)
	}
	if _, ok := Find(t.TempDir()); ok {
		t.Fatal("found a project in a bare temp dir")
	}
}

func TestFind_BareEdiktDirIsNotAProject(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".edikt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := Find(root); ok {
		t.Fatalf("a .edikt/ with no config.yaml was accepted as a project: %q", got)
	}
	// A bare .edikt/ in a child does not shadow the real project above it.
	if err := os.WriteFile(filepath.Join(root, ".edikt", "config.yaml"), []byte("x: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(root, "child")
	if err := os.MkdirAll(filepath.Join(child, ".edikt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := Find(child); !ok || got != root {
		t.Fatalf("Find(%s) = %q,%v; want the parent project %q", child, got, ok, root)
	}
}

func TestFindFromCwd(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".edikt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".edikt", "config.yaml"), []byte("x: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	got, found, err := FindFromCwd()
	if err != nil || !found {
		t.Fatalf("FindFromCwd from %s: found=%v err=%v", sub, found, err)
	}
	// Compare resolved paths: macOS reports temp dirs through /private.
	want, _ := filepath.EvalSymlinks(root)
	gotR, _ := filepath.EvalSymlinks(got)
	if gotR != want {
		t.Fatalf("FindFromCwd = %q, want %q", gotR, want)
	}
	t.Chdir(t.TempDir())
	if _, found, err := FindFromCwd(); err != nil || found {
		t.Fatalf("FindFromCwd in a bare dir: found=%v err=%v", found, err)
	}
}

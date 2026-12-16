package review

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func isolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "EDIKT_HOME", "EDIKT_ROOT"} {
		t.Setenv(k, home)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.invalid")
}
func tg(t *testing.T, root string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = root
	b, e := c.CombinedOutput()
	if e != nil {
		t.Fatalf("git %v: %v: %s", args, e, b)
	}
	return strings.TrimSpace(string(b))
}
func put(t *testing.T, root, path, text string) {
	t.Helper()
	p := filepath.Join(root, path)
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(text), 0600); e != nil {
		t.Fatal(e)
	}
}

// resolvedTempDir matches the canonical paths returned by the review service.
func resolvedTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func repo(t *testing.T) string {
	t.Helper()
	p := resolvedTempDir(t)
	tg(t, p, "init", "-b", "main")
	return p
}

// Write fixture history with plumbing; no commit/checkout/reset/stash is invoked.
func save(t *testing.T, r string, parents ...string) string {
	t.Helper()
	tg(t, r, "add", "-A")
	tree := tg(t, r, "write-tree")
	args := []string{"commit-tree", tree, "-m", "fixture"}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	oid := tg(t, r, args...)
	tg(t, r, "update-ref", "HEAD", oid)
	return oid
}
func base(t *testing.T, r string) Base {
	t.Helper()
	b, e := ResolveBase(r)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func snap(t *testing.T, r string) string {
	t.Helper()
	s, e := SnapshotTree(r)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func read(t *testing.T, r, tree, path string) string {
	t.Helper()
	b, e := ReadAt(r, tree, path)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

// Mutation checked: returning the other tip instead of the merge-base failed
// upstream_diverged; no_remote_root_and_state stayed green. Restored afterward.
func TestDiffBase(t *testing.T) {
	isolate(t)
	t.Run("no remote root and state", func(t *testing.T) {
		r := repo(t)
		put(t, r, "root", "root\n")
		a := save(t, r)
		put(t, r, "two", "two\n")
		b := save(t, r, a)
		put(t, r, ".edikt/.gitignore", "state/\n")
		save(t, r, b)
		put(t, r, ".edikt/state/review/run/local/run.json", "state")
		got := base(t, r)
		if !got.Empty {
			t.Fatalf("want empty tree: %+v", got)
		}
		patch, e := Diff(r, got.Tree, snap(t, r))
		if e != nil || !strings.Contains(patch, "+root") {
			t.Fatalf("root omitted: %s %v", patch, e)
		}
		if got.ConfigTree != "" || got.RecordsTree != tg(t, r, "rev-parse", "HEAD") {
			t.Fatalf("tree sources: %+v", got)
		}
		h, e := HiddenFromReview(r, got.Tree, snap(t, r))
		if e != nil || len(h) != 0 {
			t.Fatalf("state reported: %v %v", h, e)
		}
	})
	t.Run("feature and detached", func(t *testing.T) {
		r := repo(t)
		put(t, r, "a", "a")
		a := save(t, r)
		tg(t, r, "symbolic-ref", "HEAD", "refs/heads/feature")
		tg(t, r, "update-ref", "HEAD", a)
		put(t, r, "b", "b")
		save(t, r, a)
		for _, detached := range []bool{false, true} {
			if detached {
				head := tg(t, r, "rev-parse", "HEAD")
				tg(t, r, "update-ref", "--no-deref", "HEAD", head)
			}
			got := base(t, r)
			if got.Tree != a || got.RecordsTree != a || got.ConfigTree != a {
				t.Fatalf("detached=%v: %+v", detached, got)
			}
		}
	})
	t.Run("upstream diverged", func(t *testing.T) {
		remote := repo(t)
		put(t, remote, "a", "a\n")
		a := save(t, remote)
		r := t.TempDir()
		tg(t, remote, "clone", "--no-hardlinks", remote, r)
		put(t, remote, "remote", "remote\n")
		save(t, remote, a)
		put(t, r, "local", "local\n")
		save(t, r, a)
		tg(t, r, "fetch", "origin")
		got := base(t, r)
		if got.Tree != a {
			t.Fatalf("want merge base %s: %+v", a, got)
		}
		p, e := Diff(r, got.Tree, snap(t, r))
		if e != nil || strings.Contains(p, "-remote") {
			t.Fatalf("unpulled commit reverted: %s %v", p, e)
		}
	})
	t.Run("recorded divergent base", func(t *testing.T) {
		r := repo(t)
		put(t, r, "a", "a")
		a := save(t, r)
		put(t, r, "b", "b")
		old := save(t, r, a)
		tg(t, r, "update-ref", "HEAD", a)
		put(t, r, "c", "c")
		save(t, r, a)
		rr, e := filepath.EvalSymlinks(r)
		if e != nil {
			t.Fatal(e)
		}
		state := LastClean{Entries: []CleanBase{{DiffRoot: rr, Branch: "main", Commit: old}}}
		b, e := json.Marshal(state)
		if e != nil {
			t.Fatal(e)
		}
		put(t, r, ".edikt/state/review/last-clean.json", string(b))
		if got := base(t, r); got.Tree != a {
			t.Fatalf("want merge base: %+v", got)
		}
	})
	t.Run("master fallback", func(t *testing.T) {
		r := repo(t)
		tg(t, r, "symbolic-ref", "HEAD", "refs/heads/master")
		put(t, r, "a", "a")
		a := save(t, r)
		if !base(t, r).Empty {
			t.Fatal("master not default")
		}
		tg(t, r, "symbolic-ref", "HEAD", "refs/heads/lane")
		tg(t, r, "update-ref", "HEAD", a)
		if base(t, r).Tree != a {
			t.Fatal("master fallback")
		}
	})
	t.Run("unborn", func(t *testing.T) {
		r := repo(t)
		if _, e := ResolveBase(r); !errors.Is(e, ErrNoCommit) {
			t.Fatalf("want ErrNoCommit: %v", e)
		}
	})
}

func TestSnapshotTree(t *testing.T) {
	isolate(t)
	r := repo(t)
	put(t, r, "a", "old\n")
	put(t, r, "gone", "gone\n")
	a := save(t, r)
	put(t, r, "a", "staged\n")
	tg(t, r, "add", "a")
	put(t, r, "a", "new\n")
	if e := os.Remove(filepath.Join(r, "gone")); e != nil {
		t.Fatal(e)
	}
	put(t, r, "space name", "untracked\n")
	put(t, r, "-option", "safe\n")
	index := tg(t, r, "rev-parse", "--git-path", "index")
	before, e := os.ReadFile(filepath.Join(r, index))
	if e != nil {
		t.Fatal(e)
	}
	cached := tg(t, r, "diff", "--cached")
	s := snap(t, r)
	after, e := os.ReadFile(filepath.Join(r, index))
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(before, after) || cached != tg(t, r, "diff", "--cached") {
		t.Fatal("real index changed")
	}
	if read(t, r, s, "a") != "new\n" || read(t, r, s, "space name") != "untracked\n" {
		t.Fatal("snapshot contents")
	}
	files, e := ChangedFiles(r, a, s)
	want := []ChangedFile{{Status: "A", Path: "-option"}, {Status: "M", Path: "a"}, {Status: "D", Path: "gone"}, {Status: "A", Path: "space name"}}
	if e != nil || !reflect.DeepEqual(files, want) {
		t.Fatalf("changed files %v %v", files, e)
	}
	put(t, r, "a", "later")
	if read(t, r, s, "a") != "new\n" {
		t.Fatal("read working tree")
	}
	listed, e := ListAt(r, s)
	if e != nil || !slices.Contains(listed, "space name") {
		t.Fatalf("list %v %v", listed, e)
	}
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	snap(t, r)
	entries, e := os.ReadDir(temp)
	if e != nil || slices.ContainsFunc(entries, func(e os.DirEntry) bool { return strings.HasPrefix(e.Name(), "review-") }) {
		t.Fatalf("temporary index leaked: %v %v", entries, e)
	}
	unborn := repo(t)
	if _, e := SnapshotTree(unborn); e == nil {
		t.Fatal("unborn snapshot accepted")
	}
	entries, e = os.ReadDir(temp)
	if e != nil || slices.ContainsFunc(entries, func(e os.DirEntry) bool { return strings.HasPrefix(e.Name(), "review-") }) {
		t.Fatalf("failed snapshot leaked: %v %v", entries, e)
	}
}

// Mutation checked: dropping --text failed attributes_text while info_exclude
// stayed green. Restored afterward.
func TestDiffIgnoresLocalGitFiles(t *testing.T) {
	isolate(t)
	r := repo(t)
	put(t, r, "a", "old\n")
	a := save(t, r)
	put(t, r, "a", "new\n")
	put(t, r, "visible", "visible\n")
	put(t, r, ".git/info/exclude", "visible\n")
	put(t, r, ".git/info/attributes", "* -diff\n")
	tg(t, r, "config", "diff.noprefix", "true")
	tg(t, r, "config", "diff.mnemonicPrefix", "true")
	tg(t, r, "config", "color.ui", "always")
	s := snap(t, r)
	t.Run("info exclude", func(t *testing.T) {
		if read(t, r, s, "visible") != "visible\n" {
			t.Fatal("info/exclude hid file")
		}
	})
	p, e := Diff(r, a, s)
	t.Run("attributes text", func(t *testing.T) {
		if e != nil || strings.Contains(p, "Binary files") || !strings.Contains(p, "-old\n+new") || !strings.Contains(p, "diff --git a/a b/a") || strings.Contains(p, "\x1b") {
			t.Fatalf("diff changed by local config: %q %v", p, e)
		}
	})
	t.Run("configured prefixes", func(t *testing.T) {
		tg(t, r, "config", "diff.srcPrefix", "SRC/")
		tg(t, r, "config", "diff.dstPrefix", "DST/")
		patch, err := Diff(r, a, s)
		if err != nil || !strings.Contains(patch, "diff --git a/a b/a\n") || !strings.Contains(patch, "--- a/a\n+++ b/a\n") {
			t.Fatalf("diff changed by configured prefixes: %q %v", patch, err)
		}
	})
	for _, kind := range []string{"configured", "xdg", "home fallback", "tilde"} {
		t.Run(kind, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
			r := repo(t)
			put(t, r, "a", "a")
			save(t, r)
			path := "xdg/git/ignore"
			switch kind {
			case "configured":
				path = "custom"
				tg(t, r, "config", "core.excludesFile", filepath.Join(home, path))
			case "home fallback":
				os.Unsetenv("XDG_CONFIG_HOME")
				path = ".config/git/ignore"
			case "tilde":
				path = "custom"
				tg(t, r, "config", "core.excludesFile", "~/custom")
			}
			put(t, home, path, ".env\n")
			put(t, r, ".env", "secret")
			s := snap(t, r)
			files, e := ListAt(r, s)
			if e != nil || slices.Contains(files, ".env") {
				t.Fatalf("global excludes: %v %v", files, e)
			}
		})
	}
}

func TestDiffRootValidation(t *testing.T) {
	isolate(t)
	r := repo(t)
	put(t, r, "a", "a")
	save(t, r)
	lane := filepath.Join(t.TempDir(), "lane")
	tg(t, r, "worktree", "add", "-b", "lane", lane)
	if e := ValidateDiffRoot(r, lane); e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(t.TempDir(), "link")
	if e := os.Symlink(lane, link); e != nil {
		t.Fatal(e)
	}
	if e := ValidateDiffRoot(r, link); e != nil {
		t.Fatal(e)
	}
	sub := filepath.Join(r, "sub")
	if e := os.Mkdir(sub, 0700); e != nil {
		t.Fatal(e)
	}
	if e := ValidateDiffRoot(r, sub); e == nil || !strings.Contains(e.Error(), "registered worktree") {
		t.Fatalf("subdir accepted: %v", e)
	}
	other := repo(t)
	put(t, other, "a", "a")
	save(t, other)
	otherLane := filepath.Join(t.TempDir(), "other")
	tg(t, other, "worktree", "add", "-b", "other", otherLane)
	if e := ValidateDiffRoot(r, otherLane); e == nil || !strings.Contains(e.Error(), "git-common-dir") {
		t.Fatalf("foreign worktree: %v", e)
	}
	if e := ValidateDiffRoot(r, filepath.Join(r, "absent")); e == nil || !strings.Contains(e.Error(), "EvalSymlinks") {
		t.Fatalf("missing path: %v", e)
	}
}

func TestNoBaseFlag(t *testing.T) {
	isolate(t)
	typ := reflect.TypeOf(PrepareOptions{})
	for _, f := range reflect.VisibleFields(typ) {
		if strings.Contains(strings.ToLower(f.Name), "base") {
			t.Fatalf("base option: %s", f.Name)
		}
	}
}

// Mutation checked: requiring base-tracked candidates failed src/new/x.go while
// retired.go stayed green. Restored afterward.
// Mutation checked: listing ignored candidates against the real index failed
// force_staged_main and force_staged_feature; src/new/x.go stayed green.
// Restored afterward.
func TestHiddenFromReview(t *testing.T) {
	isolate(t)
	r := repo(t)
	put(t, r, ".gitignore", "build/\n")
	put(t, r, "retired.go", "tracked\n")
	a := save(t, r)
	tg(t, r, "rm", "--cached", "retired.go")
	put(t, r, ".gitignore", "build/\nretired.go\nsrc/new/\n")
	tree := tg(t, r, "write-tree")
	head := tg(t, r, "commit-tree", tree, "-p", a, "-m", "untrack")
	tg(t, r, "update-ref", "HEAD", head)
	put(t, r, "src/new/x.go", "new code\n")
	put(t, r, "build/old", "ignored since base")
	put(t, r, ".edikt/state/private", "state")
	put(t, r, ".gitignore", "build/\nretired.go\nsrc/new/\n.edikt/state/\n")
	got, e := HiddenFromReview(r, a, snap(t, r))
	want := []string{"retired.go", "src/new/x.go"}
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		path   string
		hidden bool
	}{{"retired.go", true}, {"src/new/x.go", true}, {"build/old", false}, {".edikt/state/private", false}} {
		t.Run(tc.path, func(t *testing.T) {
			if slices.Contains(got, tc.path) != tc.hidden {
				t.Fatalf("hidden paths %v, want %s hidden=%v", got, tc.path, tc.hidden)
			}
		})
	}
	// Both sides use Git's negation and nested-ignore semantics.
	put(t, r, ".gitignore", "build/\nretired.go\nsrc/new/*\n!src/new/keep.go\n")
	put(t, r, "src/new/keep.go", "visible")
	got, e = HiddenFromReview(r, a, snap(t, r))
	if e != nil || !slices.Equal(got, want) {
		t.Fatalf("negation %v %v", got, e)
	}
	for _, branch := range []string{"main", "feature"} {
		t.Run("force staged "+branch, func(t *testing.T) {
			r := repo(t)
			put(t, r, "a", "base\n")
			a := save(t, r)
			if branch == "feature" {
				tg(t, r, "symbolic-ref", "HEAD", "refs/heads/feature")
				tg(t, r, "update-ref", "HEAD", a)
			}
			put(t, r, ".gitignore", "src/new/\n")
			if branch == "feature" {
				save(t, r, a)
			}
			put(t, r, "src/new/x.go", "new code\n")
			tg(t, r, "add", "-f", "src/new/x.go")
			b := base(t, r)
			if branch == "main" && !b.Empty {
				t.Fatalf("want empty-tree base on main: %+v", b)
			}
			if branch == "feature" && (b.Empty || b.Tree != a) {
				t.Fatalf("want feature merge-base %s: %+v", a, b)
			}
			s := snap(t, r)
			files, err := ListAt(r, s)
			if err != nil || slices.Contains(files, "src/new/x.go") {
				t.Fatalf("force-staged ignored file in snapshot: %v %v", files, err)
			}
			hidden, err := HiddenFromReview(r, b.Tree, s)
			if err != nil || !slices.Equal(hidden, []string{"src/new/x.go"}) {
				t.Fatalf("src/new/x.go neither reviewed nor reported hidden: %v %v", hidden, err)
			}
		})
	}
}

// readOnlyGit exercises the same filesystem boundary as workspace-write: both
// the object store and its parents reject writes, while review state is writable.
func readOnlyGit(t *testing.T, r string) {
	t.Helper()
	var dirs []string
	var modes []os.FileMode
	err := filepath.WalkDir(filepath.Join(r, ".git"), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			dirs = append(dirs, p)
			modes = append(modes, info.Mode().Perm())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i, p := range dirs {
			if err := os.Chmod(p, modes[i]); err != nil {
				t.Error(err)
			}
		}
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chmod(dirs[i], 0500); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Join(r, ".git/probe"), filepath.Join(r, ".git/objects/probe")} {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			f.Close()
			os.Remove(p)
			t.Fatal("read-only boundary did not reject a write")
		}
		if !os.IsPermission(err) {
			t.Fatalf("unexpected write probe failure: %v", err)
		}
	}
}

func objectFiles(t *testing.T, r string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(filepath.Join(r, ".git/objects"), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestSnapshotPrivateObjects(t *testing.T) {
	isolate(t)
	// Use ordinary Git as the independent oracle for the expected tree id.
	normal := repo(t)
	put(t, normal, "tracked", "old\n")
	save(t, normal)
	put(t, normal, "tracked", "new\n")
	put(t, normal, "untracked", "added\n")
	tg(t, normal, "add", "-A")
	expected := tg(t, normal, "write-tree")
	for _, readonly := range []bool{false, true} {
		t.Run(map[bool]string{false: "writable", true: "read-only"}[readonly], func(t *testing.T) {
			r := repo(t)
			put(t, r, "tracked", "old\n")
			save(t, r)
			base := tg(t, r, "rev-parse", "HEAD^{tree}")
			put(t, r, "tracked", "new\n")
			put(t, r, "untracked", "added\n")
			before := objectFiles(t, r)
			if readonly {
				readOnlyGit(t, r)
			}
			// An inherited override must neither receive writes nor supply reads.
			ambient := t.TempDir()
			t.Setenv("GIT_OBJECT_DIRECTORY", filepath.Join(ambient, "absent"))
			t.Setenv("GIT_ALTERNATE_OBJECT_DIRECTORIES", filepath.Join(ambient, "other-absent"))
			tree := snap(t, r)
			if tree != expected {
				t.Fatalf("snapshot tree %s, ordinary Git %s", tree, expected)
			}
			if !slices.Equal(before, objectFiles(t, r)) {
				t.Fatal("snapshot wrote repository objects")
			}
			private, err := localObjects(r).path(false)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(private)
			if err != nil || info.Mode().Perm() != 0700 {
				t.Fatalf("private mode: %v %v", info, err)
			}
			if _, err := os.Stat(filepath.Join(private, tree[:2], tree[2:])); err != nil {
				t.Fatal("snapshot tree not in private store", err)
			}
			patch, err := Diff(r, base, tree)
			if err != nil || !strings.Contains(patch, "diff --git a/tracked b/tracked") || !strings.Contains(patch, "diff --git a/untracked b/untracked") {
				t.Fatalf("diff: %s %v", patch, err)
			}
			files, err := ChangedFiles(r, base, tree)
			if err != nil || !reflect.DeepEqual(files, []ChangedFile{{"M", "tracked"}, {"A", "untracked"}}) {
				t.Fatalf("files: %v %v", files, err)
			}
			if read(t, r, tree, "untracked") != "added\n" {
				t.Fatal("private blob unavailable")
			}
			listed, err := ListAt(r, tree)
			if err != nil || !slices.Equal(listed, []string{"tracked", "untracked"}) {
				t.Fatalf("ls-tree: %v %v", listed, err)
			}
			// A private-only prior tree can serve as the base as well as a repository tree.
			put(t, r, "tracked", "later\n")
			next := snap(t, r)
			patch, err = Diff(r, tree, next)
			if err != nil || !strings.Contains(patch, "-new\n+later") {
				t.Fatalf("private base: %s %v", patch, err)
			}
			entries, err := os.ReadDir(ambient)
			if err != nil || len(entries) != 0 {
				t.Fatalf("ambient store used: %v %v", entries, err)
			}
		})
	}
}

func TestSnapshotPrivateSymlinksRefused(t *testing.T) {
	for _, path := range []string{".edikt", ".edikt/state", ".edikt/state/review", ".edikt/state/review/run", ".edikt/state/review/run/local", ".edikt/state/review/run/local/objects", ".edikt/state/review/run/local/objects/aa"} {
		t.Run(path, func(t *testing.T) {
			isolate(t)
			r := repo(t)
			put(t, r, "tracked", "old")
			save(t, r)
			outside := t.TempDir()
			if err := os.MkdirAll(filepath.Dir(filepath.Join(r, path)), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(r, path)); err != nil {
				t.Fatal(err)
			}
			if _, err := SnapshotTree(r); err == nil {
				t.Fatal("symlinked private store accepted")
			}
			if _, err := ListAt(r, strings.Repeat("a", 40)); err == nil {
				t.Fatal("reader accepted symlinked store")
			}
			entries, err := os.ReadDir(outside)
			if err != nil || len(entries) != 0 {
				t.Fatalf("symlink target modified: %v %v", entries, err)
			}
		})
	}
}

func TestDiffBasePrivateLastClean(t *testing.T) {
	isolate(t)
	r := repo(t)
	put(t, r, "a", "initial\n")
	first := save(t, r)
	put(t, r, "a", "private base\n")
	tree := snap(t, r)
	env, err := snapshotEnv(r, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	data, err := git(r, env, nil, "commit-tree", tree, "-p", first, "-m", "private base")
	if err != nil {
		t.Fatal(err)
	}
	privateCommit := strings.TrimSpace(string(data))
	// HEAD is stored in the repository while its recorded ancestor is private.
	env, err = snapshotEnv(r, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	data, err = git(r, env, nil, "commit-tree", first+"^{tree}", "-p", privateCommit, "-m", "head")
	if err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(string(data))
	if _, err = git(r, env, nil, "update-ref", "HEAD", head); err != nil {
		t.Fatal(err)
	}
	state, err := json.Marshal(LastClean{Entries: []CleanBase{{DiffRoot: r, Branch: "main", Commit: privateCommit}}})
	if err != nil {
		t.Fatal(err)
	}
	put(t, r, ".edikt/state/review/last-clean.json", string(state))
	b, err := ResolveBase(r)
	if err != nil || b.Tree != privateCommit {
		t.Fatalf("private last-clean: %+v %v", b, err)
	}
	if got := read(t, r, b.Tree, "a"); got != "private base\n" {
		t.Fatal(got)
	}
	// Removing its store must break resolution loudly, never choose a fallback.
	if err := os.RemoveAll(filepath.Join(r, ".edikt/state/review/run/local/objects")); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveBase(r); err == nil {
		t.Fatal("missing last-clean object accepted")
	}
}

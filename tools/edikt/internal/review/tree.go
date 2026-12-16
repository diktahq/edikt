package review

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var ErrNoCommit = errors.New("no commit: unborn HEAD")
var objectIDPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
var pathPattern = regexp.MustCompile(`^[^\x00]+$`)

// PrepareOptions deliberately has no caller-supplied base.
type PrepareOptions struct {
	GovernanceRoot string
	DiffRoot       string
}

type Base struct {
	Tree        string
	Empty       bool
	RecordsTree string
	ConfigTree  string // Empty means use defaults, without reading HEAD's config.
}

// LastClean is local state, keyed by resolved diff root and branch. Only a
// recorder that measured a clean snapshot equal to HEAD should write an entry.
type LastClean struct {
	Entries []CleanBase `json:"entries"`
}
type CleanBase struct {
	DiffRoot string `json:"diff_root"`
	Branch   string `json:"branch"`
	Commit   string `json:"commit"`
}

// git runs argv directly, never through a shell. Index/object overrides are scoped to
// one call; ambient repository/index overrides cannot redirect the operation.
func git(root string, env []string, input []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	for _, e := range os.Environ() {
		key, _, _ := strings.Cut(e, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS":
			continue
		}
		cmd.Env = append(cmd.Env, e)
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
	cmd.Env = append(cmd.Env, env...)
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return b, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return b, nil
}
func gitText(root string, args ...string) (string, error) {
	b, e := git(root, nil, nil, args...)
	return strings.TrimSpace(string(b)), e
}
func resolvedPath(p string) (string, error) {
	a, e := filepath.Abs(p)
	if e != nil {
		return "", fmt.Errorf("Abs: %w", e)
	}
	a, e = filepath.EvalSymlinks(a)
	if e != nil {
		return "", fmt.Errorf("EvalSymlinks: %w", e)
	}
	return a, nil
}

// ValidateDiffRoot checks both repository identity and actual registration.
func ValidateDiffRoot(governanceRoot, diffRoot string) error {
	gov, err := resolvedPath(governanceRoot)
	if err != nil {
		return fmt.Errorf("governance root %w", err)
	}
	diff, err := resolvedPath(diffRoot)
	if err != nil {
		return fmt.Errorf("diff root %w", err)
	}
	common := func(root string) (string, error) {
		p, e := gitText(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if e != nil {
			return "", e
		}
		return resolvedPath(p)
	}
	gc, err := common(gov)
	if err != nil {
		return fmt.Errorf("governance git-common-dir: %w", err)
	}
	dc, err := common(diff)
	if err != nil {
		return fmt.Errorf("diff git-common-dir: %w", err)
	}
	if gc != dc {
		return fmt.Errorf("git-common-dir equality failed: %s != %s", dc, gc)
	}
	listing, err := git(gov, nil, nil, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return fmt.Errorf("registered worktree list: %w", err)
	}
	for _, field := range strings.Split(string(listing), "\x00") {
		if p, ok := strings.CutPrefix(field, "worktree "); ok {
			p, e := resolvedPath(p)
			if e == nil && p == diff {
				return nil
			}
		}
	}
	return fmt.Errorf("registered worktree membership failed: %s", diff)
}

func object(root, ref string) (string, error) {
	data, e := treeGit(root, nil, nil, nil, "rev-parse", "--verify", "--end-of-options", ref)
	oid := strings.TrimSpace(string(data))
	if e != nil {
		return "", e
	}
	if !objectIDPattern.MatchString(oid) {
		return "", fmt.Errorf("invalid git object id")
	}
	return oid, nil
}

// ResolveBase uses this checkout as both governance and diff root.
func ResolveBase(diffRoot string) (Base, error) { return ResolveBaseFrom(diffRoot, diffRoot) }

// ResolveBaseFrom also supports a registered lane whose local review state is
// held by a different governance checkout of the same repository.
func ResolveBaseFrom(governanceRoot, diffRoot string) (Base, error) {
	if err := ValidateDiffRoot(governanceRoot, diffRoot); err != nil {
		return Base{}, err
	}
	head, err := object(diffRoot, "HEAD^{commit}")
	if err != nil {
		return Base{}, fmt.Errorf("%w: %v", ErrNoCommit, err)
	}
	defaultRef, err := gitText(diffRoot, "symbolic-ref", "refs/remotes/origin/HEAD")
	if err != nil {
		defaultRef = "refs/heads/main"
		if _, e := object(diffRoot, defaultRef); e != nil {
			defaultRef = "refs/heads/master"
		}
	}
	defaultOID, err := object(diffRoot, defaultRef)
	if err != nil {
		return Base{}, fmt.Errorf("default branch: %w", err)
	}
	defaultBranch := strings.TrimPrefix(strings.TrimPrefix(defaultRef, "refs/remotes/origin/"), "refs/heads/")
	branch, branchErr := gitText(diffRoot, "symbolic-ref", "--quiet", "--short", "HEAD")
	merge := func(other string) (Base, error) {
		data, e := treeGit(diffRoot, nil, nil, nil, "merge-base", head, other)
		oid := strings.TrimSpace(string(data))
		if e != nil {
			return Base{}, fmt.Errorf("merge-base: %w", e)
		}
		if !objectIDPattern.MatchString(oid) {
			return Base{}, errors.New("merge-base: invalid object id")
		}
		return Base{Tree: oid, RecordsTree: oid, ConfigTree: oid}, nil
	}
	if branchErr != nil || branch != defaultBranch {
		return merge(defaultOID)
	}
	if upstream, e := object(diffRoot, "@{upstream}^{commit}"); e == nil {
		return merge(upstream)
	}
	gov, err := resolvedPath(governanceRoot)
	if err != nil {
		return Base{}, err
	}
	diff, err := resolvedPath(diffRoot)
	if err != nil {
		return Base{}, err
	}
	data, err := os.ReadFile(filepath.Join(gov, ".edikt/state/review/last-clean.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Base{}, fmt.Errorf("last-clean-base: %w", err)
	}
	if err == nil {
		var state LastClean
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&state); err != nil {
			return Base{}, fmt.Errorf("last-clean-base: %w", err)
		}
		if state.Entries == nil {
			return Base{}, errors.New("last-clean-base: entries missing")
		}
		for _, entry := range state.Entries {
			if entry.DiffRoot == diff && entry.Branch == branch {
				if !objectIDPattern.MatchString(entry.Commit) {
					return Base{}, errors.New("last-clean-base: invalid commit")
				}
				oid, e := object(diffRoot, entry.Commit+"^{commit}")
				if e != nil {
					return Base{}, fmt.Errorf("last-clean-base: %w", e)
				}
				return merge(oid)
			}
		}
	}
	empty, err := gitText(diffRoot, "hash-object", "-t", "tree", os.DevNull)
	if err != nil {
		return Base{}, fmt.Errorf("empty tree: %w", err)
	}
	return Base{Tree: empty, Empty: true, RecordsTree: head}, nil
}

func globalExcludes(root string) (string, error) {
	path, err := gitText(root, "config", "--path", "--get", "core.excludesFile")
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
			return "", err
		}
	}
	if path == "" {
		dir := os.Getenv("XDG_CONFIG_HOME")
		if dir == "" {
			home, e := os.UserHomeDir()
			if e != nil {
				return "", e
			}
			dir = filepath.Join(home, ".config")
		}
		path = filepath.Join(dir, "git/ignore")
	}
	if strings.HasPrefix(path, "~/") {
		home, e := os.UserHomeDir()
		if e != nil {
			return "", e
		}
		path = filepath.Join(home, path[2:])
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	if _, e := os.Stat(path); e != nil {
		if errors.Is(e, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("global excludes: %w", e)
	}
	return path, nil
}

// snapshotObjects is derived by edikt, never from the process environment.
// Each issued run owns its objects, so replacing/removing the run removes them.
type snapshotObjects struct {
	governanceRoot string
	dir            string // relative to .edikt/state/review
	optional       bool
}

func localObjects(root string) snapshotObjects {
	return snapshotObjects{governanceRoot: root, dir: "run/local/objects", optional: true}
}

var objectPathPattern = regexp.MustCompile(`^/[^\x00\r\n]+$`)

func (store snapshotObjects) path(create bool) (string, error) {
	if !validTreePath(store.dir) || !strings.HasPrefix(store.dir, "run/") || !strings.HasSuffix(store.dir, "/objects") {
		return "", errors.New("snapshot objects: invalid state path")
	}
	gov, err := resolvedPath(store.governanceRoot)
	if err != nil {
		return "", err
	}
	path := filepath.Join(gov, ".edikt/state/review", store.dir)
	if !objectPathPattern.MatchString(path) {
		return "", errors.New("snapshot objects: invalid absolute path")
	}
	root, err := os.OpenRoot(gov)
	if err != nil {
		return "", err
	}
	defer root.Close()
	// Refuse symlinks even when they point back inside the state tree. os.Root
	// additionally confines filesystem operations while walking the ancestors.
	rel := ""
	for _, part := range strings.Split(filepath.Join(".edikt/state/review", store.dir), string(filepath.Separator)) {
		rel = filepath.Join(rel, part)
		if create {
			if err := root.Mkdir(rel, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
		}
		info, err := root.Lstat(rel)
		if err != nil {
			if !create && store.optional && errors.Is(err, os.ErrNotExist) {
				return "", nil
			}
			return "", fmt.Errorf("snapshot objects: %w", err)
		}
		if !info.IsDir() {
			return "", errors.New("snapshot objects: symlink or non-directory refused")
		}
	}
	if create {
		if err := root.Chmod(rel, 0700); err != nil {
			return "", err
		}
	}
	// Git opens object files itself; refuse links and alternate files that could
	// redirect its reads or writes outside this private directory.
	err = fs.WalkDir(root.FS(), rel, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 || p == filepath.Join(rel, "info/alternates") || p == filepath.Join(rel, "info/http-alternates") {
			return errors.New("snapshot objects: symlink or alternate file refused")
		}
		return nil
	})
	return path, err
}

// Discover only review run stores in registered checkouts of this repository.
// This lets existing tree consumers (grounding, waivers and recaps) read lane
// snapshots without ambient overrides or a process-global object-store setting.
func reviewObjectStores(diffRoot string) ([]snapshotObjects, error) {
	listing, err := git(diffRoot, nil, nil, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var stores []snapshotObjects
	for _, field := range splitNUL(listing) {
		gov, ok := strings.CutPrefix(field, "worktree ")
		if !ok {
			continue
		}
		gov, err = resolvedPath(gov)
		if errors.Is(err, os.ErrNotExist) {
			// Git keeps deleted worktrees registered until they are pruned.
			continue
		}
		if err != nil {
			return nil, err
		}
		if !objectPathPattern.MatchString(gov) {
			return nil, errors.New("snapshot objects: invalid worktree path")
		}
		root, err := os.OpenRoot(gov)
		if err != nil {
			return nil, err
		}
		entries, err := fs.ReadDir(root.FS(), ".edikt/state/review/run")
		root.Close()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				if err := ValidateLane(entry.Name()); err != nil {
					return nil, err
				}
				stores = append(stores, snapshotObjects{governanceRoot: gov, dir: "run/" + entry.Name() + "/objects", optional: true})
			}
		}
	}
	return stores, nil
}

func snapshotEnv(diffRoot string, stores []snapshotObjects, write bool) ([]string, error) {
	if len(stores) == 0 {
		if write {
			stores = []snapshotObjects{localObjects(diffRoot)}
		} else {
			var err error
			stores, err = reviewObjectStores(diffRoot)
			if err != nil {
				return nil, err
			}
		}
	}
	var paths []string
	for i, store := range stores {
		path, err := store.path(write && i == 0)
		if err != nil {
			return nil, err
		}
		if path != "" {
			paths = append(paths, path)
		}
	}
	var env []string
	if write {
		real, err := gitText(diffRoot, "rev-parse", "--path-format=absolute", "--git-path", "objects")
		if err != nil {
			return nil, err
		}
		real, err = resolvedPath(real)
		if err != nil {
			return nil, err
		}
		if !objectPathPattern.MatchString(real) {
			return nil, errors.New("snapshot objects: invalid repository object path")
		}
		env = append(env, "GIT_OBJECT_DIRECTORY="+paths[0])
		paths = append(paths[1:], real)
	}
	// Git's alternate-list syntax accepts C-quoted paths. Quoting prevents a
	// path separator or whitespace from introducing another object directory.
	for i := range paths {
		paths[i] = strconv.Quote(paths[i])
	}
	if len(paths) > 0 {
		env = append(env, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+strings.Join(paths, string(os.PathListSeparator)))
	}
	return env, nil
}

func treeGit(root string, stores []snapshotObjects, env []string, input []byte, args ...string) ([]byte, error) {
	objects, err := snapshotEnv(root, stores, false)
	if err != nil {
		return nil, err
	}
	return git(root, append(objects, env...), input, args...)
}

// Retain the base and immediately preceding snapshot's private objects. Git's
// --local omits the repository objects supplied as alternates. Only reachable
// private objects move forward, so old snapshots cannot accumulate in the pack.
func retainTrees(diffRoot string, trees []string, source, dest snapshotObjects) error {
	for _, tree := range trees {
		if !objectIDPattern.MatchString(tree) {
			return errors.New("retain snapshot: invalid tree")
		}
	}
	path, err := source.path(false)
	if err != nil {
		return err
	}
	if path == "" {
		return nil
	} // Legacy runs kept every object in the repository.
	env, err := snapshotEnv(diffRoot, []snapshotObjects{source}, true)
	if err != nil {
		return err
	}
	pack, err := git(diffRoot, env, []byte(strings.Join(trees, "\n")+"\n"), "pack-objects", "--stdout", "--revs", "--local")
	if err != nil {
		return err
	}
	env, err = snapshotEnv(diffRoot, []snapshotObjects{dest}, true)
	if err != nil {
		return err
	}
	_, err = git(diffRoot, env, pack, "index-pack", "--stdin")
	return err
}

func verifySnapshot(diffRoot, tree string, stores ...snapshotObjects) error {
	if !objectIDPattern.MatchString(tree) {
		return errors.New("snapshot evidence: invalid tree")
	}
	resolved, err := treeGit(diffRoot, stores, nil, nil, "rev-parse", "--verify", "--end-of-options", tree+"^{tree}")
	if err != nil {
		return fmt.Errorf("snapshot evidence: %w", err)
	}
	tree = strings.TrimSpace(string(resolved))
	if !objectIDPattern.MatchString(tree) {
		return errors.New("snapshot evidence: invalid resolved tree")
	}
	ids, err := treeGit(diffRoot, stores, nil, nil, "rev-list", "--objects", "--no-object-names", tree)
	if err != nil {
		return fmt.Errorf("snapshot evidence: %w", err)
	}
	if len(bytes.TrimSpace(ids)) == 0 {
		return errors.New("snapshot evidence: no objects measured")
	}
	objects, err := treeGit(diffRoot, stores, nil, ids, "cat-file", "--batch-check")
	if err != nil {
		return fmt.Errorf("snapshot evidence: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(objects)), "\n")
	if len(lines) != len(strings.Fields(string(ids))) {
		return errors.New("snapshot evidence: incomplete object check")
	}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) != 3 || !objectIDPattern.MatchString(fields[0]) || !slices.Contains([]string{"tree", "blob", "commit", "tag"}, fields[1]) {
			return fmt.Errorf("snapshot evidence: missing or invalid object: %s", line)
		}
	}
	return nil
}

// SnapshotTree stages into a disposable index and a run-owned private object
// directory. Neither the real index nor the repository objects are written.
func SnapshotTree(diffRoot string, stores ...snapshotObjects) (string, error) {
	tmp, err := os.MkdirTemp("", "review-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	env, err := snapshotEnv(diffRoot, stores, true)
	if err != nil {
		return "", err
	}
	env = append(env, "GIT_INDEX_FILE="+filepath.Join(tmp, "index"), "GIT_LITERAL_PATHSPECS=1")
	if _, err := git(diffRoot, env, nil, "read-tree", "HEAD"); err != nil {
		return "", err
	}
	if _, err := git(diffRoot, env, nil, "add", "-u"); err != nil {
		return "", err
	}
	args := []string{"ls-files", "-o", "-z", "--exclude-per-directory=.gitignore"}
	excludes, err := globalExcludes(diffRoot)
	if err != nil {
		return "", err
	}
	if excludes != "" {
		args = append(args, "--exclude-from="+excludes)
	}
	paths, err := git(diffRoot, env, nil, args...)
	if err != nil {
		return "", err
	}
	// Review state is local bookkeeping, even without a project ignore rule.
	var visible []byte
	for _, path := range splitNUL(paths) {
		if strings.HasPrefix(path, ".edikt/state/") {
			continue
		}
		visible = append(visible, path...)
		visible = append(visible, 0)
	}
	paths = visible
	if len(paths) > 0 {
		if _, err := git(diffRoot, env, paths, "add", "-f", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return "", err
		}
	}
	tree, err := git(diffRoot, env, nil, "write-tree")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(tree)), nil
}

var diffOptions = []string{"-c", "diff.noprefix=false", "-c", "diff.mnemonicPrefix=false", "-c", "color.ui=false", "-c", "core.quotePath=true", "-c", "diff.orderFile="}

func diffArgs(base, tree string) ([]string, error) {
	if !objectIDPattern.MatchString(base) || !objectIDPattern.MatchString(tree) {
		return nil, errors.New("diff: invalid tree id")
	}
	// The explicit empty ordering file also works on Git versions that try to
	// open an empty diff.orderFile config value as a filename.
	return append(slices.Clone(diffOptions), "diff", "-O"+os.DevNull, "--text", "--no-textconv", "--no-ext-diff", "--no-renames", "--no-color", "--src-prefix=a/", "--dst-prefix=b/"), nil
}
func Diff(diffRoot, base, tree string, stores ...snapshotObjects) (string, error) {
	args, e := diffArgs(base, tree)
	if e != nil {
		return "", e
	}
	b, e := treeGit(diffRoot, stores, nil, nil, append(args, base, tree, "--")...)
	return string(b), e
}

type ChangedFile struct {
	Status string
	Path   string
}

func ChangedFiles(diffRoot, base, tree string, stores ...snapshotObjects) ([]ChangedFile, error) {
	args, err := diffArgs(base, tree)
	if err != nil {
		return nil, err
	}
	args = append(args, "--name-status", "--no-renames", "-z", base, tree, "--")
	b, err := treeGit(diffRoot, stores, nil, nil, args...)
	if err != nil {
		return nil, err
	}
	fields := strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
	files := []ChangedFile{}
	if len(b) == 0 {
		return files, nil
	}
	if len(fields)%2 != 0 {
		return nil, errors.New("name-status: missing path")
	}
	for i := 0; i < len(fields); i += 2 {
		status := fields[i]
		if status == "T" {
			status = "M"
		}
		if !slices.Contains([]string{"A", "M", "D"}, status) || !validTreePath(fields[i+1]) {
			return nil, errors.New("name-status: invalid entry")
		}
		files = append(files, ChangedFile{Status: status, Path: fields[i+1]})
	}
	return files, nil
}
func validTreePath(p string) bool {
	if !pathPattern.MatchString(p) || strings.HasPrefix(p, "/") {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}
func ReadAt(root, tree, path string, stores ...snapshotObjects) ([]byte, error) {
	if !objectIDPattern.MatchString(tree) || !validTreePath(path) {
		return nil, errors.New("ReadAt: invalid tree or path")
	}
	return treeGit(root, stores, nil, nil, "cat-file", "blob", tree+":"+path)
}
func ListAt(root, tree string, stores ...snapshotObjects) ([]string, error) {
	if !objectIDPattern.MatchString(tree) {
		return nil, errors.New("ListAt: invalid tree")
	}
	b, e := treeGit(root, stores, nil, nil, "ls-tree", "-r", "--name-only", "-z", tree)
	if e != nil {
		return nil, e
	}
	if len(b) == 0 {
		return []string{}, nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00"), nil
}

// HiddenFromReview asks Git to match ignores on each side. The scratch repo
// contains only base ignore files; local excludes and attributes have no say.
func HiddenFromReview(diffRoot, base, tree string, stores ...snapshotObjects) ([]string, error) {
	if !objectIDPattern.MatchString(base) || !objectIDPattern.MatchString(tree) {
		return nil, errors.New("hidden-from-review: invalid tree")
	}
	empty, err := gitText(diffRoot, "hash-object", "-t", "tree", os.DevNull)
	if err != nil {
		return nil, err
	}
	if base == empty {
		base, err = object(diffRoot, "HEAD^{tree}")
		if err != nil {
			return nil, err
		}
	}
	oldFiles, err := ListAt(diffRoot, base, stores...)
	if err != nil {
		return nil, err
	}
	newFiles, err := ListAt(diffRoot, tree, stores...)
	if err != nil {
		return nil, err
	}
	scratch, err := os.MkdirTemp("", "review-ignores-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	if _, err := git(scratch, nil, nil, "-c", "init.templateDir=", "init", "--quiet"); err != nil {
		return nil, err
	}
	for _, p := range oldFiles {
		if filepath.Base(p) != ".gitignore" {
			continue
		}
		if !validTreePath(p) {
			return nil, errors.New("hidden-from-review: invalid ignore path")
		}
		b, e := ReadAt(diffRoot, base, p, stores...)
		if e != nil {
			return nil, e
		}
		dest := filepath.Join(scratch, p)
		if e := os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
			return nil, e
		}
		if e := os.WriteFile(dest, b, 0600); e != nil {
			return nil, e
		}
	}
	indexDir, err := os.MkdirTemp("", "review-hidden-index-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(indexDir)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(indexDir, "index")}
	if _, err := treeGit(diffRoot, stores, env, nil, "read-tree", tree); err != nil {
		return nil, err
	}
	ignored, err := git(diffRoot, env, nil, "ls-files", "-o", "-i", "-z", "--exclude-per-directory=.gitignore")
	if err != nil {
		return nil, err
	}
	candidates := splitNUL(ignored)
	present := make(map[string]bool, len(newFiles))
	for _, p := range newFiles {
		present[p] = true
	}
	staged, err := git(diffRoot, nil, nil, "ls-files", "--cached", "-z")
	if err != nil {
		return nil, err
	}
	stagedOmitted := map[string]bool{}
	for _, p := range splitNUL(staged) {
		if !present[p] {
			// A real deletion is absent on disk too. Only a still-present indexed
			// path can have been omitted by the snapshot's ignore rules.
			if _, err := os.Lstat(filepath.Join(diffRoot, p)); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return nil, err
			}
			stagedOmitted[p] = true
			candidates = append(candidates, p)
		}
	}
	for _, p := range oldFiles {
		if present[p] {
			continue
		}
		if !validTreePath(p) {
			return nil, errors.New("hidden-from-review: invalid base path")
		}
		if _, e := os.Lstat(filepath.Join(diffRoot, p)); e == nil {
			candidates = append(candidates, p)
		} else if !errors.Is(e, os.ErrNotExist) {
			return nil, e
		}
	}
	slices.Sort(candidates)
	candidates = slices.Compact(candidates)
	if len(candidates) == 0 {
		return []string{}, nil
	}
	// info/exclude is intentionally not part of current-ignore matching either.
	currentScratch, err := os.MkdirTemp("", "review-current-ignores-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(currentScratch)
	if _, err := git(currentScratch, nil, nil, "-c", "init.templateDir=", "init", "--quiet"); err != nil {
		return nil, err
	}
	// Git lists the current .gitignore files, including untracked and ignored ones.
	all, err := git(diffRoot, nil, nil, "ls-files", "--cached", "--others", "-z")
	if err != nil {
		return nil, err
	}
	for _, p := range splitNUL(all) {
		if filepath.Base(p) != ".gitignore" {
			continue
		}
		if !validTreePath(p) {
			return nil, errors.New("hidden-from-review: invalid current ignore path")
		}
		src := filepath.Join(diffRoot, p)
		st, e := os.Lstat(src)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return nil, e
		}
		if !st.Mode().IsRegular() {
			continue
		}
		b, e := os.ReadFile(src)
		if e != nil {
			return nil, e
		}
		dest := filepath.Join(currentScratch, p)
		if e := os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
			return nil, e
		}
		if e := os.WriteFile(dest, b, 0600); e != nil {
			return nil, e
		}
	}
	matches := func(root string) (map[string]bool, error) {
		input := []byte(strings.Join(candidates, "\x00") + "\x00")
		b, e := git(root, nil, input, "-c", "core.excludesFile="+os.DevNull, "check-ignore", "--no-index", "-z", "--stdin")
		if e != nil {
			if exit, ok := errors.AsType[*exec.ExitError](e); !ok || exit.ExitCode() != 1 {
				return nil, e
			}
		}
		m := map[string]bool{}
		for _, p := range splitNUL(b) {
			m[p] = true
		}
		return m, nil
	}
	now, err := matches(currentScratch)
	if err != nil {
		return nil, err
	}
	then, err := matches(scratch)
	if err != nil {
		return nil, err
	}
	tracked := make(map[string]bool, len(oldFiles))
	for _, p := range oldFiles {
		tracked[p] = true
	}
	hidden := []string{}
	for _, p := range candidates {
		if strings.HasPrefix(p, ".edikt/state/") {
			continue
		}
		if stagedOmitted[p] || now[p] && (!then[p] || tracked[p]) {
			hidden = append(hidden, p)
		}
	}
	return hidden, nil
}
func splitNUL(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
}

// GovernanceRoot resolves the current checkout using the same isolated Git
// environment as snapshot and base resolution.
func GovernanceRoot() (string, error) {
	data, err := git(".", nil, nil, "rev-parse", "--show-toplevel")
	return strings.TrimSuffix(string(data), "\n"), err
}

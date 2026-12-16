package codexhooks

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// OwnershipError means that existing output cannot safely be overwritten or
// removed. Path and Reason identify the artifact and failed ownership check.
type OwnershipError struct {
	Path   string
	Reason string
}

func (e *OwnershipError) Error() string {
	return fmt.Sprintf("%s: ownership not verified: %s; refusing to overwrite or remove", e.Path, e.Reason)
}

type fileChange struct {
	path   string
	before []byte
	after  []byte // nil means remove, including a stale sibling marker
	exists bool
	mode   os.FileMode
}

func (f fileChange) stale() bool {
	if f.after == nil {
		return f.exists
	}
	return !f.exists || !bytes.Equal(f.before, f.after)
}

// Compile writes the fixed definition when enabled, or removes owned output
// when disabled. The caller supplies the resolved conjunction of the selected
// platform and hooks option. Root must be an existing absolute project path.
// Neither configuration nor process environment supplies registration values.
// Callers must serialize reconciliation of the two files, as gov compile does.
func Compile(root string, enabled bool) error {
	project, err := openProject(root)
	if err != nil {
		return err
	}
	defer project.Close()
	changes, err := prepare(project, enabled)
	if err != nil {
		return err
	}
	var pending []fileChange
	for _, f := range changes {
		if f.stale() {
			pending = append(pending, f)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if !enabled {
		for _, f := range pending {
			if err := project.Remove(f.path); err != nil {
				return fmt.Errorf("remove %s: %w", f.path, err)
			}
		}
		return nil
	}
	if err := project.MkdirAll(".codex", 0755); err != nil {
		return fmt.Errorf("create project hooks directory: %w", err)
	}
	// Stage both before replacing either. Each rename is atomic. An interrupted
	// pair update can leave a hash mismatch, which the next call refuses rather
	// than treating an unverifiable file as owned.
	var staged []string
	defer func() {
		for _, name := range staged {
			project.Remove(name)
		}
	}()
	for _, f := range pending {
		name, err := stage(project, f)
		if err != nil {
			return err
		}
		staged = append(staged, name)
	}
	for i, f := range pending {
		if err := project.Rename(staged[i], f.path); err != nil {
			return fmt.Errorf("replace %s: %w", f.path, err)
		}
	}
	return nil
}

// Check reports whether Compile would write or remove output, without creating
// directories, locks, or other state. Ownership and IO failures are errors,
// not repairable drift; callers must treat either an error or drift as nonzero.
func Check(root string, enabled bool) (drift bool, err error) {
	project, err := openProject(root)
	if err != nil {
		return false, err
	}
	defer project.Close()
	changes, err := prepare(project, enabled)
	if err != nil {
		return false, err
	}
	for _, f := range changes {
		if f.stale() {
			return true, nil
		}
	}
	return false, nil
}

func openProject(root string) (*os.Root, error) {
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("invalid project root %q: must be absolute", root)
	}
	if filepath.Clean(root) != root {
		return nil, fmt.Errorf("invalid project root %q: must be clean", root)
	}
	if strings.ContainsRune(root, '\x00') {
		return nil, fmt.Errorf("invalid project root %q: must not contain NUL", root)
	}
	// Project names never enter a command string; os.Root confines file access.
	project, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("open project root: %w", err)
	}
	return project, nil
}

func prepare(project *os.Root, enabled bool) ([]fileChange, error) {
	info, err := project.Lstat(".codex")
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("inspect project hooks directory: %w", err)
	}
	if err == nil && !info.IsDir() {
		if !enabled {
			return nil, nil
		}
		return nil, &OwnershipError{HooksPath, ".codex must be a regular directory"}
	}
	if !enabled {
		// Only a regular marker establishes ownership for removal. Leave
		// every other user-owned registration untouched without reading it.
		marker, err := project.Lstat(MarkerPath)
		if os.IsNotExist(err) || err == nil && !marker.Mode().IsRegular() {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("inspect %s: %w", MarkerPath, err)
		}
	}
	hooks, err := readFile(project, HooksPath)
	if err != nil {
		return nil, err
	}
	marker, err := readFile(project, MarkerPath)
	if err != nil {
		return nil, err
	}
	if hooks.exists && !marker.exists {
		if !enabled {
			// Disabled reconciliation leaves user-owned registrations alone.
			return nil, nil
		}
		return nil, &OwnershipError{HooksPath, "missing " + MarkerPath}
	}
	if marker.exists {
		if err := verifyMarker(marker.before, hooks); err != nil {
			return nil, err
		}
	}
	if enabled {
		hooks.after, err = Render()
		if err != nil {
			return nil, err
		}
		marker.after, err = renderMarker(hooks.after)
		if err != nil {
			return nil, err
		}
	}
	return []fileChange{hooks, marker}, nil
}

func readFile(project *os.Root, name string) (fileChange, error) {
	f := fileChange{path: name, mode: 0644}
	info, err := project.Lstat(name)
	if os.IsNotExist(err) {
		return f, nil
	}
	if err != nil {
		return f, fmt.Errorf("inspect %s: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return f, &OwnershipError{HooksPath, name + " must be a regular file"}
	}
	f.before, err = project.ReadFile(name)
	if err != nil {
		return f, fmt.Errorf("read %s: %w", name, err)
	}
	f.exists, f.mode = true, info.Mode().Perm()
	return f, nil
}

func verifyMarker(data []byte, hooks fileChange) error {
	bad := func(reason string) error { return &OwnershipError{HooksPath, MarkerPath + ": " + reason} }
	var marker ownershipMarker
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&marker); err != nil {
		return bad("invalid marker JSON")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return bad("trailing marker data")
	}
	if marker.Owner != "edikt" {
		return bad("owner is not edikt")
	}
	if !hashPattern.MatchString(marker.SHA256) {
		return bad("invalid sha256")
	}
	if hooks.exists && marker.SHA256 != contentHash(hooks.before) {
		return bad("content hash mismatch")
	}
	// A valid orphan marker owns only itself; recreating a missing hooks file
	// never overwrites user bytes. Disabling may likewise remove that marker.
	return nil
}

func stage(project *os.Root, f fileChange) (string, error) {
	name := ".codex/.edikt-hooks-" + rand.Text()
	tmp, err := project.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, f.mode)
	if err != nil {
		return "", fmt.Errorf("stage %s: %w", f.path, err)
	}
	ok := false
	defer func() {
		if !ok {
			project.Remove(name)
		}
	}()
	if err := tmp.Chmod(f.mode); err != nil {
		tmp.Close()
		return "", fmt.Errorf("chmod %s: %w", f.path, err)
	}
	if _, err := tmp.Write(f.after); err != nil {
		tmp.Close()
		return "", fmt.Errorf("write %s: %w", f.path, err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close %s: %w", f.path, err)
	}
	ok = true
	return name, nil
}

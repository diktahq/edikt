package codexhooks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
	"github.com/diktahq/edikt/tools/edikt/internal/render"
)

const integritySchema = 1

type integrityRecord struct {
	SchemaVersion int               `json:"schema_version"`
	Files         map[string]string `json:"files"`
}

var relativePattern = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,512}$`)

func validRelative(path string) bool {
	return relativePattern.MatchString(path) && !filepath.IsAbs(path) && filepath.ToSlash(filepath.Clean(path)) == path && path != "." && path != ".." && !strings.HasPrefix(path, "../")
}

// IntegrityPath identifies one project's record by the digest of its absolute,
// symlink-resolved root. Separate records avoid cross-project update races.
func IntegrityPath(root string) (string, error) {
	project, err := openProject(root)
	if err != nil {
		return "", err
	}
	project.Close()
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	state, err := hookmatch.StateDirOutsideProject(canonical)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(state, "protected-generated", contentHash([]byte(canonical))+".json")
	resolved, err := hookmatch.StatePathOutsideProject(canonical, dest)
	if err != nil {
		return "", fmt.Errorf("integrity record must be outside the project")
	}
	return resolved, nil
}

// WriteIntegrity records the actual output bytes after a successful compile.
// paths comes from the compiler's resolved output set, not a directory scan.
// Each complete snapshot atomically replaces that project's previous record.
func WriteIntegrity(root string, paths []string) error {
	dest, err := IntegrityPath(root)
	if err != nil {
		return err
	}
	project, err := openProject(root)
	if err != nil {
		return err
	}
	defer project.Close()
	record := integrityRecord{SchemaVersion: integritySchema, Files: make(map[string]string, len(paths))}
	for _, path := range paths {
		if !validRelative(path) {
			return fmt.Errorf("invalid protected output path")
		}
		data, err := regularBytes(project, path)
		if err != nil {
			return fmt.Errorf("hash protected output %s: %w", path, err)
		}
		hash, err := protectedHash(path, data)
		if err != nil {
			return fmt.Errorf("hash protected output %s: %w", path, err)
		}
		record.Files[path] = hash
	}
	if len(record.Files) == 0 || record.Files[HooksPath] == "" {
		return fmt.Errorf("protected output set is missing hooks registration")
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".integrity-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return err
	}
	return nil
}

var agentsBlockPattern = regexp.MustCompile(`(?ms)^\[edikt:agents:start\]: #\r?\n\[edikt:agents:sha256\]: # ([0-9a-f]{64})\r?\n(.*?)^\[edikt:agents:end\]: #\r?$`)
var agentsMarkerPattern = regexp.MustCompile(`(?m)^\[edikt:agents:(?:start|end)\]: #\r?$|^\[edikt:agents:sha256\]: #[^\n]*`)

// protectedHash excludes user-owned text around the root instruction block.
// Verify the block's own anchor, then hash the complete managed span so edits
// that also replace the anchor still differ from the external snapshot.
func protectedHash(path string, data []byte) (string, error) {
	if path != "AGENTS.md" {
		return contentHash(data), nil
	}
	block := agentsBlockPattern.FindSubmatch(data)
	if len(block) != 3 || len(agentsMarkerPattern.FindAll(data, -1)) != 3 {
		return "", fmt.Errorf("missing or malformed managed instruction block")
	}
	if render.RegionSHA(string(block[2])) != string(block[1]) {
		return "", fmt.Errorf("managed instruction block hash mismatch")
	}
	return contentHash(block[0]), nil
}

// regularBytes refuses symlinks at every component, including links within
// the project. A link replacing a generated file is itself an integrity fault.
func regularBytes(project *os.Root, path string) ([]byte, error) {
	parts := strings.Split(path, "/")
	for i := range parts {
		info, err := project.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil {
			return nil, err
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				return nil, fmt.Errorf("non-directory ancestor")
			}
		} else if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("not a regular file")
		}
	}
	return project.ReadFile(path)
}

// CheckIntegrity reports a typed outcome and sorted repository-relative paths.
// An absent record is unmeasured; a malformed record is an internal failure.
func CheckIntegrity(root string) (hookmatch.SessionOutcome, []string) {
	dest, err := IntegrityPath(root)
	if err != nil {
		return hookmatch.SessionInternalError, nil
	}
	info, err := os.Lstat(dest)
	if os.IsNotExist(err) {
		return hookmatch.SessionIntegrityRecordMissing, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return hookmatch.SessionInternalError, nil
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		return hookmatch.SessionInternalError, nil
	}
	var record integrityRecord
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&record) != nil || d.Decode(new(any)) != io.EOF || record.SchemaVersion != integritySchema || len(record.Files) == 0 || record.Files[HooksPath] == "" {
		return hookmatch.SessionInternalError, nil
	}
	project, err := openProject(root)
	if err != nil {
		return hookmatch.SessionInternalError, nil
	}
	defer project.Close()
	var changed []string
	for path, hash := range record.Files {
		if !validRelative(path) || !hashPattern.MatchString(hash) {
			return hookmatch.SessionInternalError, nil
		}
		current, err := regularBytes(project, path)
		if err != nil {
			changed = append(changed, path)
			continue
		}
		currentHash, err := protectedHash(path, current)
		if err != nil || currentHash != hash {
			changed = append(changed, path)
		}
	}
	slices.Sort(changed)
	if len(changed) > 0 {
		return hookmatch.SessionProtectedFileChanged, changed
	}
	return hookmatch.SessionRan, nil
}

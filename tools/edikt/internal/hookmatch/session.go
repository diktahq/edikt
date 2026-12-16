package hookmatch

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// SessionOutcome is closed over the session check's typed results. Callers
// cannot supply runtime strings as reasons; journal replay must parse them.
type SessionOutcome uint8

const (
	SessionRan SessionOutcome = iota
	SessionHooksFileStale
	SessionVersionMismatch
	SessionProtectedFileChanged
	SessionIntegrityRecordMissing
	SessionInternalError
)

var sessionOutcomes = [...]string{
	"hook-ran", "hooks-file-stale", "version-mismatch", "protected-file-changed",
	"integrity-record-missing", "internal-error",
}

func (o SessionOutcome) String() string {
	if int(o) >= len(sessionOutcomes) {
		return sessionOutcomes[SessionInternalError]
	}
	return sessionOutcomes[o]
}

// ParseSessionOutcome validates persisted data before any visible replay.
func ParseSessionOutcome(raw string) (SessionOutcome, bool) {
	for i, s := range sessionOutcomes {
		if s == raw {
			return SessionOutcome(i), true
		}
	}
	return SessionInternalError, false
}

// SessionMetadata travels through the dispatcher's one invocation record.
type SessionMetadata struct {
	Event           string              `json:"event,omitempty"`
	EdiktVersion    string              `json:"edikt_version,omitempty"`
	CodexVersion    string              `json:"codex_version,omitempty"`
	HooksFileHash   string              `json:"hooks_file_hash,omitempty"`
	Nonce           string              `json:"nonce,omitempty"`
	ProtectedPaths  []string            `json:"protected_paths,omitempty"`
	ProjectRootHash string              `json:"project_root_hash,omitempty"`
	Lookup          *SessionLookupStats `json:"session_lookup,omitempty"`
}

// StateDirOutsideProject uses the journal's user-state resolution, never a
// repository-local fallback. Resolve links before asserting the boundary.
// It does not create directories, so diagnostics can use it read-only.
func StateDirOutsideProject(root string) (string, error) {
	home, err := ediktHome()
	if err != nil {
		return "", err
	}
	if !absoluteStatePathPattern.MatchString(home) {
		return "", fmt.Errorf("state root must be an absolute printable path")
	}
	return StatePathOutsideProject(root, filepath.Join(home, "state"))
}

// StatePathOutsideProject resolves the complete path, including any existing
// descendant links, and returns only an outcome outside the canonical project.
func StatePathOutsideProject(root, path string) (string, error) {
	if !absoluteStatePathPattern.MatchString(path) || !absoluteStatePathPattern.MatchString(root) {
		return "", fmt.Errorf("state and project roots must be absolute printable paths")
	}
	state := resolveExisting(path)
	project := resolveExisting(root)
	rel, err := filepath.Rel(project, state)
	if err != nil {
		return "", fmt.Errorf("resolve user state boundary: %w", err)
	}
	if rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("user state must be outside the project")
	}
	return state, nil
}

var absoluteStatePathPattern = regexp.MustCompile(`^/[\pL\pN\pP\pS /]*$`)

// AppendSession stores the first heartbeat for a project/session and returns
// its nonce on subsequent starts (compact and resume keep the session id).
// Checks still run on every start; the journal holds one initial snapshot.
// A rebuildable index retains the initial snapshots across journal rotation.
func AppendSession(root string, record Record) (Record, error) {
	state, err := StateDirOutsideProject(root)
	if err != nil {
		return record, err
	}
	for _, rel := range []string{"hook-journal.jsonl", "session-journal.lock", ArchiveDirName} {
		if _, err := StatePathOutsideProject(root, filepath.Join(state, rel)); err != nil {
			return record, fmt.Errorf("session journal must be outside the project")
		}
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return record, err
	}
	record.ProjectRootHash = fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))
	if record.SessionID == "" {
		return record, fmt.Errorf("session id is missing")
	}
	if err := os.MkdirAll(state, 0700); err != nil {
		return record, err
	}
	guard, err := os.OpenFile(filepath.Join(state, "session-journal.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return record, err
	}
	defer guard.Close()
	if err := syscall.Flock(int(guard.Fd()), syscall.LOCK_EX); err != nil {
		return record, err
	}
	defer syscall.Flock(int(guard.Fd()), syscall.LOCK_UN)
	return appendIndexedSession(root, state, record)
}

var sessionArchivePattern = regexp.MustCompile(`^hook-journal-[0-9TZ-]+\.jsonl(?:\.gz)?$`)

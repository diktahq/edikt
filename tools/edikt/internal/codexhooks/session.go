package codexhooks

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
	"gopkg.in/yaml.v3"
)

var versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[A-Za-z0-9.-]+)?$`)
var noncePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)

const ShellCoverageLabel = "shell coverage: detection only (ADR-078)" // edikt-guard:allow -- exact diagnostic label required by the shell-coverage contract.

// SessionStatus is the typed result, before the host adapter serializes it.
type SessionStatus struct {
	Outcome  hookmatch.SessionOutcome
	Metadata hookmatch.SessionMetadata
	Detail   string
}

// InvocationMetadata reads the same project identity and registration bytes
// for both lifecycle events. Missing inputs leave incomplete evidence and an
// error; no journal writer belongs here.
func InvocationMetadata(root, version, event string) (hookmatch.SessionMetadata, error) {
	metadata := hookmatch.SessionMetadata{Event: event, EdiktVersion: strings.TrimPrefix(version, "v")}
	project, err := openProject(root)
	if err != nil {
		return metadata, err
	}
	defer project.Close()
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return metadata, err
	}
	metadata.ProjectRootHash = contentHash([]byte(canonical))
	hooks, err := regularBytes(project, HooksPath)
	if err != nil {
		return metadata, err
	}
	metadata.HooksFileHash = contentHash(hooks)
	return metadata, nil
}

// SessionStart checks the stored baseline before render currency. This keeps
// shell rewrites distinct from a registration made by an older renderer.
func SessionStart(root, version, transcriptPath string) SessionStatus {
	status := SessionStatus{Outcome: hookmatch.SessionInternalError}
	status.Metadata, _ = InvocationMetadata(root, version, "SessionStart")
	if measured, err := readSessionCodexVersion(transcriptPath); err != nil {
		status.Detail = "codex-version-unknown: " + err.Error()
	} else {
		status.Metadata.CodexVersion = measured
	}
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return status
	}
	status.Metadata.Nonce = base64.RawURLEncoding.EncodeToString(nonce[:])
	project, err := openProject(root)
	if err != nil {
		return status
	}
	defer project.Close()
	if len(status.Metadata.EdiktVersion) > 128 || !versionPattern.MatchString(status.Metadata.EdiktVersion) {
		return status
	}
	outcome, paths := CheckIntegrity(root)
	if outcome != hookmatch.SessionRan {
		status.Outcome = outcome
		status.Metadata.ProtectedPaths = paths
		return status
	}
	data, err := regularBytes(project, ".edikt/config.yaml")
	if err != nil {
		return status
	}
	var cfg struct {
		Version string `yaml:"edikt_version"`
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return status
	}
	pin := strings.TrimPrefix(cfg.Version, "v")
	if !versionPattern.MatchString(pin) || pin != status.Metadata.EdiktVersion {
		status.Outcome = hookmatch.SessionVersionMismatch
		return status
	}
	hooks, err := regularBytes(project, HooksPath)
	if err != nil {
		status.Outcome = hookmatch.SessionHooksFileStale
		return status
	}
	want, err := Render()
	if err != nil {
		return status
	}
	if !bytes.Equal(hooks, want) {
		status.Outcome = hookmatch.SessionHooksFileStale
		return status
	}
	if _, err := prepare(project, true); err != nil {
		status.Outcome = hookmatch.SessionHooksFileStale
		return status
	}
	status.Outcome = hookmatch.SessionRan
	return status
}

func (s SessionStatus) Line() string {
	return ReplayStatus(hookmatch.Record{Outcome: s.Outcome.String(), SessionMetadata: s.Metadata})
}

// ReplayStatus never replays Detail or file contents. All visible tokens pass
// enum and scalar validation, including persisted records supplied by others.
func ReplayStatus(record hookmatch.Record) string {
	const failure = "edikt: DEGRADED (internal-error)"
	outcome, ok := hookmatch.ParseSessionOutcome(record.Outcome)
	if !ok {
		return failure
	}
	if outcome == hookmatch.SessionRan {
		if len(record.EdiktVersion) > 128 || !versionPattern.MatchString(record.EdiktVersion) || !noncePattern.MatchString(record.Nonce) {
			return failure
		}
		return fmt.Sprintf("edikt: session hook ran (edikt v%s, %s)", record.EdiktVersion, record.Nonce)
	}
	line := "edikt: DEGRADED (" + outcome.String() + ")"
	if outcome == hookmatch.SessionProtectedFileChanged {
		if len(record.ProtectedPaths) == 0 {
			return failure
		}
		for _, path := range record.ProtectedPaths {
			if !validRelative(path) {
				return failure
			}
		}
		const omitted = " (additional paths omitted)"
		for i, path := range record.ProtectedPaths {
			separator := ", "
			if i == 0 {
				separator = ": "
			}
			if len(line)+len(separator)+len(path)+len(omitted) > 1200 {
				return line + omitted
			}
			line += separator + path
		}
	}
	if len(line) > 1200 {
		return failure
	}
	return line
}

package codexhooks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"
)

const sessionMetaLimit = 64 << 10

var sessionAbsolutePath = regexp.MustCompile(`^/[\pL\pN\pP\pS /]*$`)

// Only the first rollout line is version evidence. Root-relative access keeps
// a concurrently replaced link confined; links in the supplied path are refused.
func readSessionCodexVersion(path string) (string, error) {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("home unavailable")
		}
		home = filepath.Join(user, ".codex")
	}
	if !sessionAbsolutePath.MatchString(home) || !sessionAbsolutePath.MatchString(path) || filepath.Clean(path) != path {
		return "", fmt.Errorf("invalid transcript or Codex home path")
	}
	// Resolve the home first (temporary directories themselves may be links).
	resolvedHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return "", fmt.Errorf("Codex home unavailable")
	}
	rel, err := filepath.Rel(filepath.Clean(home), path)
	if err == nil && !strings.HasPrefix(rel, "sessions"+string(filepath.Separator)) {
		rel, err = filepath.Rel(resolvedHome, path)
	}
	if err != nil || !strings.HasPrefix(rel, "sessions"+string(filepath.Separator)) {
		return "", fmt.Errorf("transcript outside Codex sessions")
	}
	root, err := os.OpenRoot(resolvedHome)
	if err != nil {
		return "", fmt.Errorf("Codex home unavailable")
	}
	defer func() { root.Close() }()
	parts := strings.Split(rel, string(filepath.Separator))
	for i, name := range parts {
		info, err := root.Lstat(name)
		if err != nil {
			return "", fmt.Errorf("transcript unavailable")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("transcript path contains a symlink")
		}
		if i == len(parts)-1 {
			break
		}
		child, err := root.OpenRoot(name)
		if err != nil {
			return "", fmt.Errorf("transcript directory unavailable")
		}
		opened, err := child.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			child.Close()
			return "", fmt.Errorf("transcript directory changed during lookup")
		}
		root.Close()
		root = child
	}
	// NONBLOCK prevents special files from hanging before the regular-file check.
	f, err := root.OpenFile(parts[len(parts)-1], os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", fmt.Errorf("transcript unavailable")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("transcript is not a regular file")
	}
	return decodeSessionCodexVersion(f)
}

func decodeSessionCodexVersion(r io.Reader) (string, error) {
	// Read through the newline without buffering any later transcript content.
	line := make([]byte, 0, 4096)
	var next [1]byte
	for len(line) < sessionMetaLimit {
		if _, err := io.ReadFull(r, next[:]); err != nil {
			break
		}
		line = append(line, next[0])
		if next[0] == '\n' {
			break
		}
	}
	if len(line) == 0 || line[len(line)-1] != '\n' {
		return "", fmt.Errorf("session metadata line missing newline or exceeds 64 KiB")
	}
	if !utf8.Valid(line) {
		return "", fmt.Errorf("invalid session metadata JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(line))
	if err := uniqueJSONValue(decoder, 0); err != nil {
		return "", fmt.Errorf("invalid session metadata JSON")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return "", fmt.Errorf("trailing session metadata JSON")
	}
	var meta struct {
		Timestamp string                     `json:"timestamp"`
		Ordinal   json.RawMessage            `json:"ordinal"`
		Type      string                     `json:"type"`
		Payload   map[string]json.RawMessage `json:"payload"`
	}
	decoder = json.NewDecoder(bytes.NewReader(line))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&meta); err != nil || meta.Type != "session_meta" || meta.Payload == nil {
		return "", fmt.Errorf("first line is not valid session_meta")
	}
	var version string
	if err := json.Unmarshal(meta.Payload["cli_version"], &version); err != nil || len(version) > 128 || !versionPattern.MatchString(version) {
		return "", fmt.Errorf("cli_version missing or invalid")
	}
	return version, nil
}

// encoding/json accepts duplicate names by default. Refuse ambiguity in the
// whole metadata object, including payload fields we do not otherwise consume.
func uniqueJSONValue(d *json.Decoder, depth int) error {
	if depth > 64 {
		return fmt.Errorf("JSON nesting too deep")
	}
	token, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	for d.More() {
		if delim == '{' {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			if !ok || seen[name] {
				return fmt.Errorf("duplicate or invalid JSON key")
			}
			if depth == 0 {
				switch name {
				case "timestamp", "ordinal", "type", "payload":
				default:
					return fmt.Errorf("unknown session metadata key")
				}
			}
			seen[name] = true
		}
		if err := uniqueJSONValue(d, depth+1); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

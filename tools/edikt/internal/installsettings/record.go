package installsettings

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// No legacy fields appear at the top level: binaries with the single-entry
// integrity check reject this shape before considering target identity.
type managedSidecarFile struct {
	Version int                        `json:"version"`
	Entries map[string]json.RawMessage `json:"entries"`
}

func validManagedEntry(record managedSidecar) bool {
	hash, err := hex.DecodeString(record.ManagedHash)
	return err == nil && len(hash) == 32 && len(record.ManagedKeys) == 1 &&
		record.ManagedKeys[0] == "permissions" && record.SentinelVersion == 1 && record.SettingsPath != ""
}

// readManagedSidecar loads every target before any entry is replaced. Missing
// state is bootstrap; present but invalid state must never become an empty map.
func readManagedSidecar(path string) (managedSidecarFile, error) {
	state := managedSidecarFile{Version: 2, Entries: make(map[string]json.RawMessage)}
	if path == "" {
		return state, nil // project repair has no user-global record
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return state, nil
	}
	if err != nil {
		return state, fmt.Errorf("reading managed record %s: %w; move it aside before retrying", path, err)
	}
	invalid := func() (managedSidecarFile, error) {
		return state, fmt.Errorf("invalid managed record %s: expected version 2 entries or a valid legacy permissions record; move it aside before retrying", path)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return state, fmt.Errorf("invalid managed record %s: %w; move it aside before retrying", path, err)
	}
	if fields["version"] != nil || fields["entries"] != nil {
		if len(fields) != 2 || json.Unmarshal(raw, &state) != nil || state.Version != 2 || len(state.Entries) == 0 {
			return invalid()
		}
		for key, raw := range state.Entries {
			var record managedSidecar
			if !validStoredPath(key) || json.Unmarshal(raw, &record) != nil || record.SettingsPath != key || !validManagedEntry(record) {
				return invalid()
			}
		}
		return state, nil
	}
	var legacy managedSidecar
	if json.Unmarshal(raw, &legacy) != nil || !validManagedEntry(legacy) {
		return invalid()
	}
	// Older package callers could record a relative path. Normalize it just
	// as the old reader did, then validate before read-only alias resolution.
	key, err := filepath.Abs(legacy.SettingsPath)
	if err != nil || !validStoredPath(key) {
		return invalid()
	}
	if resolved, err := filepath.EvalSymlinks(key); err == nil {
		key = resolved
	}
	if key != legacy.SettingsPath {
		fields["settings_path"], err = json.Marshal(key)
		if err != nil {
			return invalid()
		}
		raw, err = json.Marshal(fields)
		if err != nil {
			return invalid()
		}
	}
	state.Entries[key] = raw
	return state, nil
}

func validStoredPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path
}

// matchingKeys only resolves validated absolute, clean keys for comparison.
// They never supply a write destination or form a command. A key which no
// longer resolves is left alone; it is not proof of identity with this target.
func (state managedSidecarFile) matchingKeys(target string) []string {
	var keys []string
	for key := range state.Entries {
		resolved, err := filepath.EvalSymlinks(key)
		if key == target || (err == nil && resolved == target) {
			keys = append(keys, key)
		}
	}
	return keys
}

func (state managedSidecarFile) matches(keys []string, data map[string]interface{}) (bool, error) {
	for _, key := range keys {
		var record managedSidecar
		if err := json.Unmarshal(state.Entries[key], &record); err != nil {
			return false, fmt.Errorf("decoding validated managed entry %q: %w", key, err)
		}
		matched, err := recordMatches(&record, data)
		if err != nil || matched {
			return matched, err
		}
	}
	return false, nil
}

// encode preserves other targets' raw entry bytes, including whitespace and
// extension fields. MarshalIndent on the whole map would normalize those bytes.
// Keys and new entries are serialized by encoding/json; existing entries have
// already been parsed and validated by readManagedSidecar.
func (state managedSidecarFile) encode() ([]byte, error) {
	var out bytes.Buffer
	out.WriteString("{\n  \"version\": 2,\n  \"entries\": {")
	for i, key := range slices.Sorted(maps.Keys(state.Entries)) {
		encoded, err := json.Marshal(key)
		if err != nil {
			return nil, fmt.Errorf("encoding managed entry key: %w", err)
		}
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString("\n    ")
		out.Write(encoded)
		out.WriteString(": ")
		out.Write(state.Entries[key])
	}
	out.WriteString("\n  }\n}\n")
	return out.Bytes(), nil
}

// resolvedSettingsPath canonicalizes the operator-selected target.
// Resolve existing parents too: a first install can create a
// file below a symlinked directory, and its key must stay the same after creation.
func resolvedSettingsPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("cannot resolve an empty settings path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving settings path %s: %w", path, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err == nil {
		return resolved, nil
	}
	if !os.IsNotExist(err) {
		return "", fmt.Errorf("resolving settings path %s: %w", path, err)
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		return "", err
	}
	resolved, err = resolvedSettingsPath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, filepath.Base(abs)), nil
}

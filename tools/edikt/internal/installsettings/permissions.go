package installsettings

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
)

// PermissionsEditedError is a refusal before any settings, backup or record
// write. Entries describe differences from the replacement template: the
// historical record holds a hash, not a copy from which a historical diff
// could be reconstructed.
type PermissionsEditedError struct {
	Unmanaged bool
	Path      string
	Entries   []string
}

func (e *PermissionsEditedError) Error() string {
	reason := "permissions differ from the recorded managed hash"
	if e.Unmanaged {
		reason = "existing user permissions have no managed record and differ from the template"
	}
	return fmt.Sprintf("%s: %s.\n%s\nNothing was changed.\nTo replace it anyway: edikt install settings --overwrite-permissions",
		e.Path, reason, strings.Join(e.Entries, "\n"))
}

func recordMatches(record *managedSidecar, data map[string]interface{}) (bool, error) {
	if record == nil {
		return false, nil
	}
	hash, err := permissionsHash(data)
	if err != nil || strings.EqualFold(hash, record.ManagedHash) {
		return err == nil, err
	}
	// Before the Go writer, the installer hashed Python's sorted UTF-8 JSON
	// with default separators (a space after each comma and colon). Accept
	// that exact representation too; a mismatch still means user edits.
	hash, err = legacyPermissionsHash(data)
	return strings.EqualFold(hash, record.ManagedHash), err
}

func legacyPermissionsHash(data map[string]interface{}) (string, error) {
	managed := map[string]interface{}{}
	if perms, ok := data["permissions"]; ok {
		managed["permissions"] = perms
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(managed); err != nil {
		return "", fmt.Errorf("canonicalizing legacy managed keys: %w", err)
	}
	compact := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	var canonical bytes.Buffer
	inString := false
	for i := 0; i < len(compact); i++ {
		b := compact[i]
		if inString && b == '\\' {
			// Python ensure_ascii=False also leaves U+2028/U+2029 raw.
			// Consume escapes together so a literal \\u2028 stays literal.
			if bytes.HasPrefix(compact[i:], []byte(`\u2028`)) || bytes.HasPrefix(compact[i:], []byte(`\u2029`)) {
				canonical.WriteRune('\u2028' + rune(compact[i+5]-'8'))
				i += 5
				continue
			}
			canonical.WriteByte(b)
			i++
			canonical.WriteByte(compact[i])
			continue
		}
		if b == '"' {
			inString = !inString
		}
		canonical.WriteByte(b)
		if !inString && (b == ',' || b == ':') {
			canonical.WriteByte(' ')
		}
	}
	sum := sha256.Sum256(canonical.Bytes())
	return hex.EncodeToString(sum[:]), nil
}

func checkPermissionsIntegrity(opts Options, replacement map[string]interface{}, state managedSidecarFile, keys []string) error {
	// A missing destination is a fresh install, including recreation of a
	// deleted settings file. There is no live managed block to replace.
	if _, err := os.Stat(opts.SettingsPath); os.IsNotExist(err) {
		return nil
	}
	if len(keys) == 0 && !opts.UserScope {
		return nil // existing project bootstrap behavior
	}
	raw, err := os.ReadFile(opts.SettingsPath)
	if err != nil {
		return fmt.Errorf("reading %s: %w", opts.SettingsPath, err)
	}
	var current map[string]interface{}
	if err := json.Unmarshal(raw, &current); err != nil {
		return fmt.Errorf("cannot verify permissions in %s: %w; nothing was changed", opts.SettingsPath, err)
	}
	if len(keys) == 0 {
		// A pre-existing user profile has no managed hash on the first run.
		// Absence of a receipt is not consent to replace personal permissions.
		if perms, exists := current["permissions"]; exists && !reflect.DeepEqual(perms, replacement["permissions"]) {
			return &PermissionsEditedError{Unmanaged: true, Path: opts.SettingsPath, Entries: permissionsDifferences(current, replacement)}
		}
		return nil
	}
	matched, err := state.matches(keys, current)
	if err != nil || matched {
		return err
	}
	return &PermissionsEditedError{Path: opts.SettingsPath, Entries: permissionsDifferences(current, replacement)}
}

func permissionsDifferences(current, replacement map[string]interface{}) []string {
	// These are display labels only. The recorded hash above decides refusal,
	// including changes to keys absent from the current template.
	entries := func(data map[string]interface{}) map[string]bool {
		out := map[string]bool{}
		perms, ok := data["permissions"].(map[string]interface{})
		if !ok {
			encoded, _ := json.Marshal(data["permissions"])
			out["permissions: "+string(encoded)] = true
			return out
		}
		for key, value := range perms {
			if list, ok := value.([]interface{}); ok && len(list) > 0 {
				for _, entry := range list {
					encoded, _ := json.Marshal(entry)
					out["permissions."+key+": "+string(encoded)] = true
				}
				continue
			}
			encoded, _ := json.Marshal(value)
			out["permissions."+key+": "+string(encoded)] = true
		}
		return out
	}
	live, target := entries(current), entries(replacement)
	var differences []string
	for entry := range live {
		if !target[entry] {
			differences = append(differences, "  user's current entry (differs from replacement): "+entry)
		}
	}
	for entry := range target {
		if !live[entry] {
			differences = append(differences, "  replacement entry absent from current block: "+entry)
		}
	}
	// Order and duplicate edits also change the hash even if the displayed
	// entry sets coincide. Show the entire differing block in that case.
	if len(differences) == 0 {
		encoded, _ := json.Marshal(current["permissions"])
		differences = append(differences, "  user's current permissions (recorded content unavailable): "+string(encoded))
	}
	sort.Strings(differences)
	return differences
}

// repairPermissions removes only the exact rejected values from the known
// fields. Every other permission value and list order survives.
func repairPermissions(parsed map[string]interface{}) []string {
	perms, _ := parsed["permissions"].(map[string]interface{})
	var changes []string
	if perms["defaultMode"] == "askBeforeAllow" {
		perms["defaultMode"] = "default"
		changes = append(changes, "changed permissions.defaultMode from askBeforeAllow to default")
	}
	for _, rule := range []struct{ key, value string }{{"deny", "WebFetch(http://**)"}, {"allow", "WebFetch(https://**)"}} {
		list, ok := perms[rule.key].([]interface{})
		if !ok {
			continue
		}
		kept := make([]interface{}, 0, len(list))
		for _, entry := range list {
			if value, ok := entry.(string); ok && value == rule.value {
				changes = append(changes, "removed "+rule.value+" from permissions."+rule.key)
				continue
			}
			kept = append(kept, entry)
		}
		perms[rule.key] = kept
	}
	return changes
}

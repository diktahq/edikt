package installsettings

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Installing another target must not discard an existing target's baseline.
func TestWrite_RecordPerTargetRefusesEdits(t *testing.T) {
	for _, order := range [][2]string{{"A", "B"}, {"B", "A"}} {
		t.Run(order[0]+"-then-"+order[1], func(t *testing.T) {
			dir := t.TempDir()
			opts := Options{
				TemplatePath: writeTestTemplate(t, t.TempDir()),
				SidecarPath:  filepath.Join(dir, "state", "settings-managed.json"),
				HookDir:      "/opt/edikt/hooks",
				BackupHome:   t.TempDir(),
			}
			for _, target := range order {
				opts.SettingsPath = filepath.Join(dir, target, "settings.json")
				if skipped, err := Write(opts); err != nil || skipped {
					t.Fatalf("install %s: skipped=%v, err=%v", target, skipped, err)
				}
			}
			opts.SettingsPath = filepath.Join(dir, order[0], "settings.json")
			raw, err := os.ReadFile(opts.SettingsPath)
			if err != nil {
				t.Fatal(err)
			}
			edited := bytes.Replace(raw, []byte(`"Read(**)"`), []byte(`"Read(**)", "Bash(my-custom-command)"`), 1)
			if bytes.Equal(raw, edited) {
				t.Fatal("fixture did not edit permissions")
			}
			if err := os.WriteFile(opts.SettingsPath, edited, 0o644); err != nil {
				t.Fatal(err)
			}
			record, err := os.ReadFile(opts.SidecarPath)
			if err != nil {
				t.Fatal(err)
			}
			_, err = Write(opts)
			var refusal *PermissionsEditedError
			if !errors.As(err, &refusal) {
				t.Fatalf("edited %s accepted after installing %s: got %v, want PermissionsEditedError", order[0], order[1], err)
			}
			if after, err := os.ReadFile(opts.SettingsPath); err != nil || !bytes.Equal(edited, after) {
				t.Fatalf("refusal changed settings: %s, %v", after, err)
			}
			if after, err := os.ReadFile(opts.SidecarPath); err != nil || !bytes.Equal(record, after) {
				t.Fatalf("refusal changed record: %s, %v", after, err)
			}
		})
	}
}

// Decode the published shape independently of the implementation's types.
func targetRecords(t *testing.T, path string) map[string]json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Version int                        `json:"version"`
		Entries map[string]json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(raw, &state); err != nil || state.Version != 2 || len(state.Entries) == 0 {
		t.Fatalf("want version 2 per-target record, got %s: %v", raw, err)
	}
	return state.Entries
}

func resolvedTestPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestWrite_RecordMigrationPreservesTargets(t *testing.T) {
	a := writeSettings(t, `{"permissions":{"allow":["Read(**)"]}}`)
	original, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	// Literal legacy shape and independently computed compact hash.
	sum := sha256.Sum256(original)
	legacy, err := json.Marshal(map[string]any{
		"settings_path": a, "managed_keys": []string{"permissions"},
		"managed_hash": hex.EncodeToString(sum[:]), "sentinel_version": 1,
		"installed_at": "2026-11-01T00:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	sidecar := filepath.Join(t.TempDir(), "record.json")
	if err := os.WriteFile(sidecar, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	edited := []byte(`{"permissions":{"allow":["Bash(custom)"]}}`)
	if err := os.WriteFile(a, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{SettingsPath: a, SidecarPath: sidecar, TemplatePath: writeTestTemplate(t, t.TempDir()), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}
	if _, err := Write(opts); err == nil {
		t.Fatal("edited legacy target accepted")
	} else if _, ok := errors.AsType[*PermissionsEditedError](err); !ok {
		t.Fatalf("want PermissionsEditedError, got %v", err)
	}
	if after, err := os.ReadFile(sidecar); err != nil || !bytes.Equal(after, legacy) {
		t.Fatalf("refusal changed legacy record: %s, %v", after, err)
	}
	if after, err := os.ReadFile(a); err != nil || !bytes.Equal(after, edited) {
		t.Fatalf("refusal changed legacy target: %s, %v", after, err)
	}
	// Writing a different target must migrate and retain the old baseline.
	opts.SettingsPath = filepath.Join(t.TempDir(), "B.json")
	if _, err := Write(opts); err != nil {
		t.Fatal(err)
	}
	entries := targetRecords(t, sidecar)
	var migrated map[string]any
	if err := json.Unmarshal(entries[resolvedTestPath(t, a)], &migrated); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || migrated["managed_hash"] != hex.EncodeToString(sum[:]) || migrated["installed_at"] != "2026-11-01T00:00:00Z" {
		t.Fatalf("legacy baseline lost in migration: %s", entries)
	}
	b := resolvedTestPath(t, opts.SettingsPath)
	opts.SettingsPath = a
	if _, err := Write(opts); err == nil {
		t.Fatal("migration forgot the edited legacy baseline")
	}
	opts.OverwritePermissions = true
	if _, err := Write(opts); err != nil {
		t.Fatal(err)
	}
	after := targetRecords(t, sidecar)
	if len(after) != 2 || !bytes.Equal(entries[b], after[b]) {
		t.Fatal("permitted overwrite lost or changed B's entry")
	}
}

func TestRepair_RecordPerTargetPreservesOtherEntry(t *testing.T) {
	tmpl := filepath.Join(t.TempDir(), "template.json")
	if err := os.WriteFile(tmpl, []byte(oldPermissions), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{TemplatePath: tmpl, SidecarPath: filepath.Join(t.TempDir(), "record.json"), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}
	a, b := filepath.Join(t.TempDir(), "A.json"), filepath.Join(t.TempDir(), "B.json")
	for _, path := range []string{a, b} {
		opts.SettingsPath = path
		if _, err := Write(opts); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(opts.SidecarPath)
	if err != nil {
		t.Fatal(err)
	}
	opts.SettingsPath = a
	if rep, err := Repair(opts); err != nil || len(rep.Permissions) != 3 {
		t.Fatalf("repair A: %+v, %v", rep, err)
	}
	after := targetRecords(t, opts.SidecarPath)
	var prior struct {
		Entries map[string]json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(before, &prior); err != nil {
		t.Fatal(err)
	}
	if len(after) != 2 || !bytes.Equal(prior.Entries[resolvedTestPath(t, b)], after[resolvedTestPath(t, b)]) {
		t.Fatal("repair changed B's entry bytes")
	}
	// A subsequent full install must accept the repaired A hash.
	opts.TemplatePath = writeTestTemplate(t, t.TempDir())
	if _, err := Write(opts); err != nil {
		t.Fatalf("repaired A's baseline did not advance: %v", err)
	}
}

func TestWrite_RecordSymlinkTarget(t *testing.T) {
	real := writeSettings(t, `{}`)
	link := filepath.Join(t.TempDir(), "settings.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	opts := Options{SettingsPath: link, SidecarPath: filepath.Join(t.TempDir(), "record.json"), TemplatePath: writeTestTemplate(t, t.TempDir()), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}
	for _, path := range []string{link, real} {
		opts.SettingsPath = path
		if _, err := Write(opts); err != nil {
			t.Fatal(err)
		}
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("install replaced settings symlink: %v, %v", info, err)
	}
	entries := targetRecords(t, opts.SidecarPath)
	if len(entries) != 1 || entries[resolvedTestPath(t, real)] == nil {
		t.Fatalf("aliases did not share one resolved key: %s", entries)
	}
	raw, err := os.ReadFile(real)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(`"Read(**)"`), []byte(`"Bash(custom)"`), 1)
	if err := os.WriteFile(real, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, real} {
		opts.SettingsPath = path
		if _, err := Write(opts); err == nil {
			t.Fatalf("edited symlink target accepted through %s", path)
		}
	}
}

func TestRepair_RecordLegacyMigration(t *testing.T) {
	p := writeSettings(t, oldPermissions)
	var managed map[string]any
	if err := json.Unmarshal([]byte(oldPermissions), &managed); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(managed)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(canonical)
	record, err := json.Marshal(managedSidecar{SettingsPath: p, ManagedKeys: []string{"permissions"}, ManagedHash: hex.EncodeToString(sum[:]), SentinelVersion: 1, InstalledAt: "2026-11-01T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	sidecar := filepath.Join(t.TempDir(), "record.json")
	if err := os.WriteFile(sidecar, record, 0o600); err != nil {
		t.Fatal(err)
	}
	if rep, err := Repair(Options{SettingsPath: p, SidecarPath: sidecar}); err != nil || len(rep.Permissions) != 3 {
		t.Fatalf("repair legacy target: %+v, %v", rep, err)
	}
	entries := targetRecords(t, sidecar)
	if len(entries) != 1 || entries[resolvedTestPath(t, p)] == nil {
		t.Fatalf("repair lost legacy target: %s", entries)
	}
	if _, err := Write(Options{SettingsPath: p, SidecarPath: sidecar, TemplatePath: writeTestTemplate(t, t.TempDir()), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}); err != nil {
		t.Fatalf("migrated repair hash did not match: %v", err)
	}
}

func TestWrite_RecordLegacyRelativeMigration(t *testing.T) {
	p := writeSettings(t, `{"permissions":{"allow":["Read(**)"]}}`)
	t.Chdir(filepath.Dir(p))
	sum := sha256.Sum256([]byte(`{"permissions":{"allow":["Read(**)"]}}`))
	legacy, err := json.Marshal(map[string]any{
		"settings_path": filepath.Base(p), "managed_keys": []string{"permissions"},
		"managed_hash": hex.EncodeToString(sum[:]), "sentinel_version": 1,
		"installed_at": "2026-11-01T00:00:00Z", "extra": "preserved",
	})
	if err != nil {
		t.Fatal(err)
	}
	sidecar := filepath.Join(t.TempDir(), "record.json")
	if err := os.WriteFile(sidecar, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	// Installing another file migrates the legacy path without losing data.
	opts := Options{SettingsPath: filepath.Join(t.TempDir(), "B.json"), SidecarPath: sidecar, TemplatePath: writeTestTemplate(t, t.TempDir()), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}
	if _, err := Write(opts); err != nil {
		t.Fatal(err)
	}
	entries := targetRecords(t, sidecar)
	var migrated map[string]any
	if err := json.Unmarshal(entries[resolvedTestPath(t, p)], &migrated); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || migrated["extra"] != "preserved" || migrated["managed_hash"] != hex.EncodeToString(sum[:]) || migrated["installed_at"] != "2026-11-01T00:00:00Z" {
		t.Fatalf("legacy fields lost: %s", entries)
	}
	if err := os.WriteFile(p, []byte(`{"permissions":{"allow":["Bash(custom)"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.SettingsPath = p
	if _, err := Write(opts); err == nil {
		t.Fatal("migrated legacy path lost its protection")
	} else if _, ok := errors.AsType[*PermissionsEditedError](err); !ok {
		t.Fatalf("want permissions refusal, got %v", err)
	}
}

func TestWrite_RecordSymlinkParentFirstInstall(t *testing.T) {
	realDir := t.TempDir()
	link := filepath.Join(t.TempDir(), "profile")
	if err := os.Symlink(realDir, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(link))
	opts := Options{SettingsPath: filepath.Join("profile", "nested", "settings.json"), SidecarPath: filepath.Join(t.TempDir(), "record.json"), TemplatePath: writeTestTemplate(t, t.TempDir()), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}
	if _, err := Write(opts); err != nil {
		t.Fatal(err)
	}
	entries := targetRecords(t, opts.SidecarPath)
	real := resolvedTestPath(t, filepath.Join(realDir, "nested", "settings.json"))
	if len(entries) != 1 || entries[real] == nil {
		t.Fatalf("first install recorded an unresolved parent or relative key: %s", entries)
	}
	opts.SettingsPath = real
	if _, err := Write(opts); err != nil {
		t.Fatal(err)
	}
	if entries := targetRecords(t, opts.SidecarPath); len(entries) != 1 {
		t.Fatalf("second install created an alias entry: %s", entries)
	}
}

func TestWrite_RecordInvalidEnvelopeRefused(t *testing.T) {
	for _, body := range []string{
		`null`, `{"version":2}`, `{"entries":{}}`,
		`{"version":2,"entries":{}}`, `{"version":2,"entries":null}`,
		`{"version":3,"entries":{}}`,
		`{"version":2,"entries":{"relative":{}}}`,
		`{"version":2,"entries":{"/other/settings.json":{"settings_path":"/other/settings.json","managed_keys":["permissions"],"managed_hash":"` + strings.Repeat("0", 64) + `","sentinel_version":2}}}`,
	} {
		t.Run(body, func(t *testing.T) {
			p := writeSettings(t, oldPermissions)
			sidecar := filepath.Join(t.TempDir(), "record.json")
			if err := os.WriteFile(sidecar, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			opts := Options{SettingsPath: p, SidecarPath: sidecar, TemplatePath: writeTestTemplate(t, t.TempDir()), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}
			for _, operation := range []func() error{
				func() error { _, err := Write(opts); return err },
				func() error { _, err := Repair(opts); return err },
			} {
				if err := operation(); err == nil || !strings.Contains(err.Error(), sidecar) {
					t.Fatalf("invalid record was not refused with its path: %v", err)
				}
				if after, err := os.ReadFile(p); err != nil || string(after) != oldPermissions {
					t.Fatalf("invalid record changed settings: %s, %v", after, err)
				}
				if after, err := os.ReadFile(sidecar); err != nil || string(after) != body {
					t.Fatalf("invalid record changed itself: %s, %v", after, err)
				}
			}
		})
	}
}

func TestWrite_RecordNoEntryBootstraps(t *testing.T) {
	opts := Options{SidecarPath: filepath.Join(t.TempDir(), "record.json"), TemplatePath: writeTestTemplate(t, t.TempDir()), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}
	for i := range 2 {
		opts.SettingsPath = writeSettings(t, fmt.Sprintf(`{"permissions":{"allow":["Bash(custom-%d)"]}}`, i))
		if _, err := Write(opts); err != nil {
			t.Fatalf("no-entry bootstrap: %v", err)
		}
		if raw, err := os.ReadFile(opts.SettingsPath); err != nil || bytes.Contains(raw, []byte("custom-")) {
			t.Fatalf("no-entry bootstrap no longer overwrites permissions: %s, %v", raw, err)
		}
	}
	if entries := targetRecords(t, opts.SidecarPath); len(entries) != 2 {
		t.Fatalf("bootstrap forgot another target: %s", entries)
	}
}

// A path recorded before a dotfiles move must still protect the same file.
func TestWrite_RecordSymlinkTransition(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run(fmt.Sprintf("reverse=%v", reverse), func(t *testing.T) {
			plain := writeSettings(t, `{}`)
			alias := filepath.Join(t.TempDir(), "settings.json")
			if reverse {
				if err := os.Symlink(plain, alias); err != nil {
					t.Fatal(err)
				}
			}
			opts := Options{SettingsPath: plain, SidecarPath: filepath.Join(t.TempDir(), "record.json"), TemplatePath: writeTestTemplate(t, t.TempDir()), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}
			if reverse {
				opts.SettingsPath = alias
			}
			if _, err := Write(opts); err != nil {
				t.Fatal(err)
			}
			if reverse {
				if err := os.Remove(alias); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Rename(plain, alias); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(alias, plain); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(alias)
			if err != nil {
				t.Fatal(err)
			}
			edited := bytes.Replace(raw, []byte(`"Read(**)"`), []byte(`"Bash(custom)"`), 1)
			if bytes.Equal(raw, edited) {
				t.Fatal("fixture did not edit permissions")
			}
			if err := os.WriteFile(alias, edited, 0o644); err != nil {
				t.Fatal(err)
			}
			record, err := os.ReadFile(opts.SidecarPath)
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{plain, alias} {
				opts.SettingsPath = path
				if _, err := Write(opts); err == nil {
					t.Errorf("edited file accepted after move through %s", path)
				} else if _, ok := errors.AsType[*PermissionsEditedError](err); !ok {
					t.Errorf("want permissions refusal, got %v", err)
				}
				if after, err := os.ReadFile(alias); err != nil || !bytes.Equal(edited, after) {
					t.Errorf("refusal changed settings: %s, %v", after, err)
				}
				if after, err := os.ReadFile(opts.SidecarPath); err != nil || !bytes.Equal(record, after) {
					t.Errorf("refusal changed record: %s, %v", after, err)
				}
			}
			// A permitted write collapses the former key into the resolved key.
			opts.OverwritePermissions = true
			if _, err := Write(opts); err != nil {
				t.Fatal(err)
			}
			entries := targetRecords(t, opts.SidecarPath)
			if len(entries) != 1 || entries[resolvedTestPath(t, alias)] == nil {
				t.Fatalf("move left an alias entry: %s", entries)
			}
		})
	}
}

func TestWrite_RecordInvalidBeforeAnyWrite(t *testing.T) {
	for _, kind := range []string{"invalid", "unreadable"} {
		for _, operation := range []string{"install", "overwrite", "missing", "repair"} {
			t.Run(kind+"/"+operation, func(t *testing.T) {
				p := writeSettings(t, oldPermissions)
				sidecar := filepath.Join(t.TempDir(), "record.json")
				if kind == "unreadable" {
					if err := os.Mkdir(sidecar, 0o700); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(sidecar, []byte(`{"version":2,"entries":null}`), 0o600); err != nil {
					t.Fatal(err)
				}
				opts := Options{SettingsPath: p, SidecarPath: sidecar, TemplatePath: writeTestTemplate(t, t.TempDir()), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir(), OverwritePermissions: operation == "overwrite"}
				if operation == "missing" {
					if err := os.Remove(p); err != nil {
						t.Fatal(err)
					}
				}
				var err error
				if operation == "repair" {
					_, err = Repair(opts)
				} else {
					_, err = Write(opts)
				}
				if err == nil || !strings.Contains(err.Error(), sidecar) || !strings.Contains(err.Error(), "aside") {
					t.Errorf("want record path and move-aside remedy, got %v", err)
				}
				after, readErr := os.ReadFile(p)
				if operation == "missing" {
					if !os.IsNotExist(readErr) {
						t.Errorf("created settings on invalid record: %s, %v", after, readErr)
					}
				} else if readErr != nil || string(after) != oldPermissions {
					t.Errorf("invalid record changed settings: %s, %v", after, readErr)
				}
				if _, err := os.Stat(filepath.Join(opts.BackupHome, ".edikt")); !os.IsNotExist(err) {
					t.Errorf("invalid record created backup: %v", err)
				}
				if kind == "invalid" {
					if after, err := os.ReadFile(sidecar); err != nil || string(after) != `{"version":2,"entries":null}` {
						t.Errorf("invalid record changed itself: %s, %v", after, err)
					}
				} else if entries, err := os.ReadDir(sidecar); err != nil || len(entries) != 0 {
					t.Errorf("unreadable record changed: %v, %v", entries, err)
				}
			})
		}
	}
}

func TestWrite_RecordAliasesMatchAnyHash(t *testing.T) {
	for _, operation := range []string{"install", "repair", "edited"} {
		for _, matchingKey := range []string{"direct", "alias"} {
			t.Run(operation+"/"+matchingKey, func(t *testing.T) {
				tmpl := writeSettings(t, oldPermissions)
				a := writeSettings(t, `{}`)
				b := writeSettings(t, `{}`)
				opts := Options{SettingsPath: a, TemplatePath: tmpl, SidecarPath: filepath.Join(t.TempDir(), "record.json"), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}
				for _, path := range []string{a, b} {
					opts.SettingsPath = path
					if _, err := Write(opts); err != nil {
						t.Fatal(err)
					}
				}
				a, b = resolvedTestPath(t, a), resolvedTestPath(t, b)
				alias := filepath.Join(resolvedTestPath(t, t.TempDir()), "alias.json")
				if err := os.Symlink(a, alias); err != nil {
					t.Fatal(err)
				}
				entries := targetRecords(t, opts.SidecarPath)
				var original map[string]any
				if err := json.Unmarshal(entries[a], &original); err != nil {
					t.Fatal(err)
				}
				// Keep a nonstandard serialization and an extra field for B.
				var untouched bytes.Buffer
				if err := json.Compact(&untouched, entries[b]); err != nil {
					t.Fatal(err)
				}
				entries[b] = append(bytes.TrimSuffix(untouched.Bytes(), []byte("}")), []byte(",  \"extra\" : [1,  2]}")...)
				// An unresolvable key is also another target and must survive.
				unresolved := filepath.Join(resolvedTestPath(t, t.TempDir()), "loop.json")
				if err := os.Symlink(unresolved, unresolved); err != nil {
					t.Fatal(err)
				}
				for _, path := range []string{a, alias, unresolved} {
					entry := make(map[string]any)
					for key, value := range original {
						entry[key] = value
					}
					entry["settings_path"] = path
					if (path == a && matchingKey == "alias") || (path == alias && matchingKey == "direct") {
						entry["managed_hash"] = strings.Repeat("0", 64)
					}
					raw, err := json.Marshal(entry)
					if err != nil {
						t.Fatal(err)
					}
					entries[path] = raw
				}
				// Assemble the fixture without normalizing its raw entry bytes.
				var fixture bytes.Buffer
				fixture.WriteString(`{"version":2,"entries":{`)
				separator := ""
				for path, raw := range entries {
					key, err := json.Marshal(path)
					if err != nil {
						t.Fatal(err)
					}
					fixture.WriteString(separator)
					fixture.Write(key)
					fixture.WriteByte(':')
					fixture.Write(raw)
					separator = ","
				}
				fixture.WriteString("}}")
				if err := os.WriteFile(opts.SidecarPath, fixture.Bytes(), 0o600); err != nil {
					t.Fatal(err)
				}
				opts.SettingsPath = alias
				opts.TemplatePath = writeTestTemplate(t, t.TempDir())
				if operation == "edited" {
					if err := os.WriteFile(a, []byte(`{"permissions":{"allow":["Bash(custom)"]}}`), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				var err error
				if operation == "repair" {
					_, err = Repair(opts)
				} else {
					_, err = Write(opts)
				}
				if operation == "edited" {
					if _, ok := errors.AsType[*PermissionsEditedError](err); !ok {
						t.Fatalf("all hashes mismatch: want refusal, got %v", err)
					}
					if raw, err := os.ReadFile(opts.SidecarPath); err != nil || !bytes.Equal(raw, fixture.Bytes()) {
						t.Fatalf("refusal changed record: %s, %v", raw, err)
					}
					return
				}
				if err != nil {
					t.Fatalf("matching %s entry was ignored: %v", matchingKey, err)
				}
				after := targetRecords(t, opts.SidecarPath)
				if len(after) != 3 || after[a] == nil || after[alias] != nil {
					t.Fatalf("aliases did not collapse: %s", after)
				}
				for _, path := range []string{b, unresolved} {
					if !bytes.Equal(entries[path], after[path]) {
						t.Errorf("changed another target's bytes at %s: before %s, after %s", path, entries[path], after[path])
					}
				}
				// In particular, repair must have advanced the selected baseline.
				if _, err := Write(opts); err != nil {
					t.Fatalf("baseline did not advance: %v", err)
				}
			})
		}
	}
}

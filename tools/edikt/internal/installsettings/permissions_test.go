package installsettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const oldPermissions = `{"permissions":{"defaultMode":"askBeforeAllow","deny":["WebFetch(http://**)","Bash(sudo **)","WebFetch(domain:example.com)"],"allow":["Read(**)","WebFetch(https://**)"]}}`

func TestWrite_LegacyPermissionsRecord(t *testing.T) {
	// Hashes measured independently with Python's historical installer form:
	// sha256(json.dumps(managed, sort_keys=True, ensure_ascii=False).encode()).
	for _, fixture := range []struct{ name, body, hash string }{
		{"old", oldPermissions, "12b1869d912203a3cd912b5052c3a2a6d2e250fcebd6401353c36cdbcdf18ac1"},
		{"unicode", `{"permissions":{"defaultMode":"default","allow":["Read(é/<&>)","Bash(echo a,b:c \"quoted\" \\u2028)","Read(\u2028\u2029)"]}}`, "3bb4bce56a2363f667060d389b6fb2ffef40d21cc28bf9986b82a5552522a3ef"},
	} {
		for _, repair := range []bool{false, true} {
			for _, edited := range []bool{false, true} {
				name := fmt.Sprintf("%s/repair=%t/edited=%t", fixture.name, repair, edited)
				t.Run(name, func(t *testing.T) {
					p := writeSettings(t, fixture.body)
					sidecar := filepath.Join(t.TempDir(), "record.json")
					record, err := json.Marshal(managedSidecar{SettingsPath: p, ManagedKeys: []string{"permissions"}, ManagedHash: fixture.hash, SentinelVersion: 1})
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(sidecar, record, 0o600); err != nil {
						t.Fatal(err)
					}
					if edited {
						body := strings.Replace(fixture.body, `"allow":[`, `"allow":["Bash(my-custom-command)",`, 1)
						if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
							t.Fatal(err)
						}
					}
					opts := Options{SettingsPath: p, SidecarPath: sidecar, HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}
					if repair {
						if _, err := Repair(opts); err != nil {
							t.Fatal(err)
						}
					}
					before, err := os.ReadFile(p)
					if err != nil {
						t.Fatal(err)
					}
					if edited {
						if after, err := os.ReadFile(sidecar); err != nil || !bytes.Equal(after, record) {
							t.Fatalf("repair changed an edited block's legacy record: %s, %v", after, err)
						}
					}
					opts.TemplatePath = filepath.Join(t.TempDir(), "template.json")
					if err := os.WriteFile(opts.TemplatePath, []byte(`{"permissions":{"defaultMode":"default","allow":["Read(**)"]}}`), 0o644); err != nil {
						t.Fatal(err)
					}
					_, err = Write(opts)
					if !edited {
						if err != nil {
							t.Fatalf("unedited legacy block refused: %v", err)
						}
						return
					}
					var refusal *PermissionsEditedError
					if !errors.As(err, &refusal) {
						t.Fatalf("edited legacy block must refuse: %v", err)
					}
					if after, err := os.ReadFile(p); err != nil || !bytes.Equal(before, after) {
						t.Fatalf("refusal changed file: %s, %v", after, err)
					}
				})
			}
		}
	}
}

func TestRepair_RejectedPermissionValues(t *testing.T) {
	body := strings.Replace(oldPermissions, `"Read(**)"`, `"Bash(my-custom-command)","Read(**)","WebFetch(domain:example.com)"`, 1)
	body = strings.TrimSuffix(body, "}") + `,"custom":{"keep":"bytes","number":42},"statusLine":{"type":"command","command":"x"}}`
	p := writeSettings(t, body)
	if rep, err := Repair(Options{SettingsPath: p}); err != nil || rep.Empty() {
		t.Fatalf("repair must report rejected permission values: %+v, %v", rep, err)
	}
	want := strings.ReplaceAll(body, `"askBeforeAllow"`, `"default"`)
	want = strings.ReplaceAll(want, `"WebFetch(http://**)",`, "")
	want = strings.ReplaceAll(want, `,"WebFetch(https://**)"`, "")
	var expected map[string]any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	// The existing repair normalizes JSON with two-space indentation and a
	// final newline. Compare every byte after that same documented convention.
	wantBytes, _ := json.MarshalIndent(expected, "", "  ")
	wantBytes = append(wantBytes, '\n')
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, wantBytes) {
		t.Fatalf("repair changed unrelated content or left old values:\n%s\nwant:\n%s", got, wantBytes)
	}
	if rep, err := Repair(Options{SettingsPath: p}); err != nil || !rep.Empty() {
		t.Fatalf("second repair: %+v, %v", rep, err)
	}
	after, _ := os.ReadFile(p)
	if !bytes.Equal(got, after) {
		t.Fatal("second repair rewrote the file")
	}
}

func TestRepair_ValidPermissionMode(t *testing.T) {
	for _, mode := range []string{"plan", "default", "acceptEdits"} {
		t.Run(mode, func(t *testing.T) {
			body := `{"permissions":{"defaultMode":"` + mode + `","allow":["WebFetch(domain:example.com)"]}}` + "\n"
			p := writeSettings(t, body)
			if rep, err := Repair(Options{SettingsPath: p}); err != nil || !rep.Empty() {
				t.Fatalf("valid mode: %+v, %v", rep, err)
			}
			if got, _ := os.ReadFile(p); string(got) != body {
				t.Fatalf("valid mode rewritten: %s", got)
			}
		})
	}
	p := writeSettings(t, strings.Replace(oldPermissions, "askBeforeAllow", "plan", 1))
	if _, err := Repair(Options{SettingsPath: p}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if !bytes.Contains(got, []byte(`"defaultMode": "plan"`)) || bytes.Contains(got, []byte("WebFetch(http://**)")) {
		t.Fatalf("repair must remove rejected rules while keeping plan mode: %s", got)
	}
}

func TestRepair_PermissionsRecordIntegrity(t *testing.T) {
	for _, edited := range []bool{false, true} {
		t.Run(map[bool]string{false: "unedited", true: "edited"}[edited], func(t *testing.T) {
			body := strings.TrimSuffix(oldPermissions, "}") + `,"statusLine":{"command":"x"}}`
			p := writeSettings(t, body)
			sidecar := filepath.Join(t.TempDir(), "settings-managed.json")
			var original map[string]any
			if err := json.Unmarshal([]byte(oldPermissions), &original); err != nil {
				t.Fatal(err)
			}
			if err := writeManagedSidecar(p, sidecar, original); err != nil {
				t.Fatal(err)
			}
			recordBefore, _ := os.ReadFile(sidecar)
			if edited {
				editedBody := strings.Replace(body, `"Read(**)"`, `"Read(**)","Bash(my-custom-command)"`, 1)
				if err := os.WriteFile(p, []byte(editedBody), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Repair(Options{SettingsPath: p, SidecarPath: sidecar}); err != nil {
				t.Fatal(err)
			}
			repaired, _ := os.ReadFile(p)
			if !edited && bytes.Contains(repaired, []byte("askBeforeAllow")) {
				t.Error("unedited block still carries rejected permissions")
			}
			recordAfter, _ := os.ReadFile(sidecar)
			if edited && !bytes.Equal(recordBefore, recordAfter) {
				t.Fatal("repair replaced the record of an already edited block")
			}
			tmpl := filepath.Join(t.TempDir(), "template.json")
			if err := os.WriteFile(tmpl, []byte(`{"permissions":{"defaultMode":"default","allow":["Read(**)"],"deny":["Bash(sudo **)","WebFetch(domain:example.com)"]}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := Write(Options{SettingsPath: p, SidecarPath: sidecar, TemplatePath: tmpl, HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()})
			if edited && err == nil {
				t.Fatal("full install accepted user edits after repair")
			}
			if !edited && err != nil {
				t.Fatalf("an unedited repaired block was refused: %v", err)
			}
		})
	}
}

func TestWrite_PermissionsGuardUsesRecordedHash(t *testing.T) {
	for _, change := range []string{"hash", "empty-record", "invalid-record", "missing-permissions", "reordered"} {
		t.Run(change, func(t *testing.T) {
			p := writeSettings(t, `{"permissions":{"allow":["Read(**)","Grep"],"defaultMode":"default"}}`)
			raw, _ := os.ReadFile(p)
			tmpl := filepath.Join(t.TempDir(), "template.json")
			if err := os.WriteFile(tmpl, raw, 0o644); err != nil {
				t.Fatal(err)
			}
			sidecar := filepath.Join(t.TempDir(), "record.json")
			var data map[string]any
			if err := json.Unmarshal(raw, &data); err != nil {
				t.Fatal(err)
			}
			if err := writeManagedSidecar(p, sidecar, data); err != nil {
				t.Fatal(err)
			}
			record, _ := os.ReadFile(sidecar)
			switch change {
			case "hash":
				var state map[string]any
				if err := json.Unmarshal(record, &state); err != nil {
					t.Fatal(err)
				}
				entries := state["entries"].(map[string]any)
				entries[resolvedTestPath(t, p)].(map[string]any)["managed_hash"] = strings.Repeat("0", 64)
				record, _ = json.Marshal(state)
			case "empty-record":
				record = nil
			case "invalid-record":
				record = []byte(`{}`)
			case "missing-permissions":
				raw = []byte(`{}`)
			case "reordered":
				raw = bytes.Replace(raw, []byte(`"Read(**)","Grep"`), []byte(`"Grep","Read(**)"`), 1)
			}
			if err := os.WriteFile(sidecar, record, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, raw, 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Write(Options{SettingsPath: p, SidecarPath: sidecar, TemplatePath: tmpl, HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}); err == nil {
				t.Fatal("recorded integrity mismatch was accepted")
			}
			if after, _ := os.ReadFile(p); !bytes.Equal(raw, after) {
				t.Fatal("refused write changed settings")
			}
		})
	}
}

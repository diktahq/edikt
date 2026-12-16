package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallSettings_SharedRecordTargets(t *testing.T) {
	for _, repair := range []bool{false, true} {
		t.Run(map[bool]string{false: "install", true: "repair"}[repair], func(t *testing.T) {
			home, user, sidecar := isolateSettingsEnv(t)
			root := filepath.Join(home, "payload")
			if err := os.MkdirAll(filepath.Join(root, "templates"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "templates/settings.json.tmpl"), []byte(`{"permissions":{"defaultMode":"default","allow":["Read(**)"]}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("EDIKT_ROOT", root)
			oldRepair, oldProject, oldForce, oldOverwrite := installSettingsRepair, installSettingsProject, installSettingsForce, installSettingsOverwritePermissions
			installSettingsRepair, installSettingsProject, installSettingsForce, installSettingsOverwritePermissions = false, false, false, false
			t.Cleanup(func() {
				installSettingsRepair, installSettingsProject, installSettingsForce, installSettingsOverwritePermissions = oldRepair, oldProject, oldForce, oldOverwrite
			})
			project := settingsProject(t, `{}`)
			// install.sh --project selects its target through CLAUDE_HOME,
			// not through the repair-only --project flag.
			t.Setenv("CLAUDE_HOME", filepath.Join(project, ".claude"))
			if err := installSettingsCmd.RunE(installSettingsCmd, nil); err != nil {
				t.Fatalf("first project install: %v", err)
			}
			if !repair {
				second := settingsProject(t, `{}`)
				t.Setenv("CLAUDE_HOME", filepath.Join(second, ".claude"))
				if err := installSettingsCmd.RunE(installSettingsCmd, nil); err != nil {
					t.Fatalf("second project install: %v", err)
				}
				got, err := os.ReadFile(filepath.Join(second, ".claude", "settings.json"))
				if err != nil || !bytes.Contains(got, []byte(`"Read(**)"`)) {
					t.Fatalf("second project settings not written: %s, %v", got, err)
				}
			}
			record, err := os.ReadFile(sidecar)
			if err != nil {
				t.Fatal(err)
			}
			var projectRecord struct {
				Version int                        `json:"version"`
				Entries map[string]json.RawMessage `json:"entries"`
			}
			projectPath, err := filepath.EvalSymlinks(filepath.Join(os.Getenv("CLAUDE_HOME"), "settings.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(record, &projectRecord); err != nil || projectRecord.Version != 2 || projectRecord.Entries[projectPath] == nil {
				t.Fatalf("project record not seeded for target: %s, %v", record, err)
			}
			if err := os.WriteFile(user, []byte(`{"permissions":{"defaultMode":"askBeforeAllow","allow":["WebFetch(https://**)"]}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CLAUDE_HOME", filepath.Dir(user))
			installSettingsRepair = repair
			installSettingsOverwritePermissions = !repair
			if err := installSettingsCmd.RunE(installSettingsCmd, nil); err != nil {
				t.Fatalf("user target after project install: %v", err)
			}
			got, err := os.ReadFile(user)
			if err != nil || !bytes.Contains(got, []byte(`"defaultMode": "default"`)) || bytes.Contains(got, []byte("WebFetch(https://**)")) {
				t.Fatalf("user target not written/repaired: %s, %v", got, err)
			}
			after, err := os.ReadFile(sidecar)
			if err != nil {
				t.Fatal(err)
			}
			if repair {
				if !bytes.Equal(record, after) {
					t.Fatal("repair changed another target's record")
				}
				return
			}
			var state struct {
				Version int                        `json:"version"`
				Entries map[string]json.RawMessage `json:"entries"`
			}
			userPath, err := filepath.EvalSymlinks(user)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(after, &state); err != nil || state.Version != 2 || state.Entries[userPath] == nil || len(state.Entries) != len(projectRecord.Entries)+1 {
				t.Fatalf("full write did not add user target to record: %s, %v", after, err)
			}
			for path, entry := range projectRecord.Entries {
				if !bytes.Equal(entry, state.Entries[path]) {
					t.Fatalf("full write changed project entry %s", path)
				}
			}
		})
	}
}

func TestInstallSettings_PermissionsOverwrite(t *testing.T) {
	for _, edited := range []bool{false, true} {
		t.Run(map[bool]string{false: "unedited", true: "edited"}[edited], func(t *testing.T) {
			home, settings, sidecar := isolateSettingsEnv(t)
			root := filepath.Join(home, "payload")
			if err := os.MkdirAll(filepath.Join(root, "templates"), 0o755); err != nil {
				t.Fatal(err)
			}
			template := `{"permissions":{"defaultMode":"default","allow":["Read(**)"]}}`
			if err := os.WriteFile(filepath.Join(root, "templates/settings.json.tmpl"), []byte(template), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("EDIKT_ROOT", root)
			if err := os.WriteFile(settings, []byte(`{"permissions":{"allow":["Bash(bootstrap-custom-command)"]}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			oldRepair, oldProject, oldForce := installSettingsRepair, installSettingsProject, installSettingsForce
			installSettingsRepair, installSettingsProject, installSettingsForce = false, false, false
			t.Cleanup(func() {
				installSettingsRepair, installSettingsProject, installSettingsForce = oldRepair, oldProject, oldForce
				if f := installSettingsCmd.Flags().Lookup("overwrite-permissions"); f != nil {
					_ = f.Value.Set("false")
				}
			})
			write := func() error { return installSettingsCmd.RunE(installSettingsCmd, nil) }
			// A first user write needs consent before replacing custom permissions.
			if err := write(); err == nil || !strings.Contains(err.Error(), "no managed record") {
				t.Fatalf("expected refusal: %v", err)
			}
			if raw, _ := os.ReadFile(settings); !bytes.Contains(raw, []byte("bootstrap-custom-command")) {
				t.Fatal("user permissions changed without consent")
			}
			installSettingsOverwritePermissions = true
			if err := write(); err != nil {
				t.Fatalf("bootstrap: %v", err)
			}
			installSettingsOverwritePermissions = false
			if raw, _ := os.ReadFile(settings); bytes.Contains(raw, []byte("bootstrap-custom-command")) {
				t.Fatal("explicit replacement did not update permissions")
			}
			if edited {
				raw, _ := os.ReadFile(settings)
				raw = bytes.Replace(raw, []byte(`"Read(**)"`), []byte(`"Read(**)", "Bash(my-custom-command)"`), 1)
				if err := os.WriteFile(settings, raw, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(settings)
			record, _ := os.ReadFile(sidecar)
			err := write()
			if !edited {
				if err != nil {
					t.Fatalf("unedited block refused: %v", err)
				}
				return
			}
			var ec *exitCodeError
			if !errors.As(err, &ec) || ec.code == 0 {
				t.Fatalf("edited block must refuse with non-zero exit: %v", err)
			}
			for _, text := range []string{settings, "Bash(my-custom-command)", "Nothing was changed.", "edikt install settings --overwrite-permissions"} {
				if !strings.Contains(err.Error(), text) {
					t.Errorf("refusal missing %q: %v", text, err)
				}
			}
			if after, _ := os.ReadFile(settings); !bytes.Equal(before, after) {
				t.Fatal("refused install changed settings")
			}
			if after, _ := os.ReadFile(sidecar); !bytes.Equal(record, after) {
				t.Fatal("refused install changed the record")
			}
			// --force authorizes replacement of non-template hooks only.
			installSettingsForce = true
			if err := write(); err == nil {
				t.Fatal("--force bypassed permissions integrity")
			}
			installSettingsForce = false
			if err := installSettingsCmd.Flags().Set("overwrite-permissions", "true"); err != nil {
				t.Fatal(err)
			}
			if err := write(); err != nil {
				t.Fatalf("intentional overwrite refused: %v", err)
			}
			if after, _ := os.ReadFile(settings); bytes.Contains(after, []byte("my-custom-command")) {
				t.Fatal("intentional overwrite did not replace the edited block")
			}
		})
	}
}

func TestInstallSettingsRepair_ProjectPermissionValues(t *testing.T) {
	_, user, _ := isolateSettingsEnv(t)
	before, _ := os.ReadFile(user)
	proj := settingsProject(t, `{"permissions":{"defaultMode":"askBeforeAllow","deny":["WebFetch(http://**)"],"allow":["WebFetch(https://**)","Bash(my-custom-command)"]}}`)
	if err := os.MkdirAll(filepath.Join(proj, ".edikt"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(proj)
	// No hook substitution is needed for permissions-only repairs.
	t.Setenv("EDIKT_HOOK_DIR", "")
	if err := runInstallSettingsRepair(true); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(proj, ".claude/settings.json"))
	if strings.Contains(string(got), "askBeforeAllow") || strings.Contains(string(got), "WebFetch(") || !strings.Contains(string(got), "my-custom-command") {
		t.Fatalf("project permission values not repaired: %s", got)
	}
	if after, _ := os.ReadFile(user); !bytes.Equal(before, after) {
		t.Fatal("project repair modified user settings")
	}
}

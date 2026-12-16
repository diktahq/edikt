package installsettings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testTemplate = `{
  "permissions": {
    "defaultMode": "default",
    "deny": [
      "Bash(sudo **)"
    ],
    "allow": [
      "Read(**)"
    ]
  },
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "${EDIKT_HOOK_DIR}/session-start.sh"
          }
        ]
      }
    ]
  }
}
`

func writeTestTemplate(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "settings.json.tmpl")
	if err := os.WriteFile(p, []byte(testTemplate), 0o644); err != nil {
		t.Fatalf("writing test template: %v", err)
	}
	return p
}

// TestSettingsWriteDeterminism pins AC-10.1: two independent runs over the
// same inputs must produce byte-identical settings.json.
func TestSettingsWriteDeterminism(t *testing.T) {
	tmplPath := writeTestTemplate(t, t.TempDir())

	run := func() []byte {
		destDir := t.TempDir()
		dest := filepath.Join(destDir, "settings.json")
		sidecar := filepath.Join(destDir, "state", "settings-managed.json")
		if _, err := Write(Options{
			TemplatePath: tmplPath,
			SettingsPath: dest,
			SidecarPath:  sidecar,
			HookDir:      "/opt/edikt/hooks",
			BackupHome:   t.TempDir(), // isolate from real $HOME
		}); err != nil {
			t.Fatalf("Write: %v", err)
		}
		data, err := os.ReadFile(dest)
		if err != nil {
			t.Fatalf("reading dest: %v", err)
		}
		return data
	}

	first := run()
	second := run()
	if string(first) != string(second) {
		t.Fatalf("two runs produced different settings.json:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
}

// Exercise the real writer with an intact managed block carrying all three
// historical values, then the shipped template. This covers the unmodified
// install path through the real settings writer and managed-sidecar creation.
func TestWrite_UpdatesHistoricalPermissionValues(t *testing.T) {
	templatePath := filepath.Join("..", "..", "..", "..", "templates", "settings.json.tmpl")
	raw, err := os.ReadFile(templatePath)
	if err != nil {
		t.Fatal(err)
	}
	var legacy map[string]interface{}
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	permissions := legacy["permissions"].(map[string]interface{})
	permissions["defaultMode"] = "askBeforeAllow"
	permissions["deny"] = append(permissions["deny"].([]interface{}), "WebFetch(http://**)")
	permissions["allow"] = append(permissions["allow"].([]interface{}), "WebFetch(https://**)")
	legacyJSON, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	legacyTemplate := filepath.Join(dir, "legacy-settings.json.tmpl")
	if err := os.WriteFile(legacyTemplate, legacyJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		TemplatePath: legacyTemplate,
		SettingsPath: filepath.Join(dir, ".claude", "settings.json"),
		SidecarPath:  filepath.Join(dir, ".edikt", "state", "settings-managed.json"),
		HookDir:      "/opt/edikt/hooks",
		BackupHome:   t.TempDir(),
	}
	for _, path := range []string{legacyTemplate, templatePath} {
		opts.TemplatePath = path
		if skipped, err := Write(opts); err != nil || skipped {
			t.Fatalf("Write(%s): skipped=%v, err=%v", path, skipped, err)
		}
	}
	written, err := os.ReadFile(opts.SettingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Permissions struct {
			DefaultMode string   `json:"defaultMode"`
			Deny        []string `json:"deny"`
			Allow       []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(written, &result); err != nil {
		t.Fatal(err)
	}
	if result.Permissions.DefaultMode != "default" {
		t.Errorf("defaultMode = %q, want default", result.Permissions.DefaultMode)
	}
	for _, rules := range [][]string{result.Permissions.Deny, result.Permissions.Allow} {
		for _, rule := range rules {
			if strings.HasPrefix(rule, "WebFetch(") {
				t.Errorf("obsolete WebFetch entry survived: %s", rule)
			}
		}
	}
	for _, rule := range []string{"Bash(curl http://**)", "Bash(wget http://**)"} {
		if !slices.Contains(result.Permissions.Deny, rule) {
			t.Errorf("required deny missing: %s", rule)
		}
	}
	if !slices.Contains(result.Permissions.Allow, "WebSearch") {
		t.Error("WebSearch allow missing")
	}
}

// TestBackupOneShot pins AC-10.2: an existing settings.json is backed up
// exactly once, guarded by the marker file, and both the marker and the
// backup copy are mode 0600.
func TestBackupOneShot(t *testing.T) {
	tmplPath := writeTestTemplate(t, t.TempDir())
	claudeDir := t.TempDir()
	homeDir := t.TempDir()
	dest := filepath.Join(claudeDir, "settings.json")
	sidecar := filepath.Join(claudeDir, "state", "settings-managed.json")

	if err := os.WriteFile(dest, []byte(`{"existing": true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := Options{TemplatePath: tmplPath, SettingsPath: dest, SidecarPath: sidecar, HookDir: "/opt/edikt/hooks", BackupHome: homeDir}
	if _, err := Write(opts); err != nil {
		t.Fatalf("first write: %v", err)
	}

	backupRoot := filepath.Join(homeDir, ".edikt", "backup")
	marker := filepath.Join(backupRoot, "pre-v0.6.0-marker")
	markerInfo, err := os.Stat(marker)
	if err != nil {
		t.Fatalf("expected marker file to exist: %v", err)
	}
	if markerInfo.Mode().Perm() != 0o600 {
		t.Errorf("marker mode = %v, want 0600", markerInfo.Mode().Perm())
	}

	listBackupDirs := func() []string {
		entries, err := os.ReadDir(backupRoot)
		if err != nil {
			t.Fatal(err)
		}
		var dirs []string
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), "pre-v0.6.0-") {
				dirs = append(dirs, e.Name())
			}
		}
		return dirs
	}

	dirs := listBackupDirs()
	if len(dirs) != 1 {
		t.Fatalf("expected exactly 1 backup dir after first write, got %d: %v", len(dirs), dirs)
	}
	backupFile := filepath.Join(backupRoot, dirs[0], "settings.json")
	bInfo, err := os.Stat(backupFile)
	if err != nil {
		t.Fatalf("expected backup file: %v", err)
	}
	if bInfo.Mode().Perm() != 0o600 {
		t.Errorf("backup file mode = %v, want 0600", bInfo.Mode().Perm())
	}
	backedUp, err := os.ReadFile(backupFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(backedUp), `"existing"`) {
		t.Errorf("backup did not preserve pre-existing content: %s", backedUp)
	}

	// A second write over an again-pre-existing dest must NOT create a
	// second backup dir — the marker makes this one-shot.
	if _, err := Write(opts); err != nil {
		t.Fatalf("second write: %v", err)
	}
	dirs2 := listBackupDirs()
	if len(dirs2) != 1 {
		t.Fatalf("expected still exactly 1 backup dir after second write (one-shot), got %d: %v", len(dirs2), dirs2)
	}
}

// TestHookDirValidation pins AC-10.3: the allowlist (an absolute path or one
// of four anchored tokens — $HOME/, $CLAUDE_PROJECT_DIR/, either
// double-quoted — then [A-Za-z0-9._/-]+, no "..") must reject $, backticks,
// parentheses, and semicolons anywhere else — every one of which install.sh's
// old denylist (install.sh:844-849) permitted through into a
// shell-interpreted command string.
func TestHookDirValidation(t *testing.T) {
	valid := []string{
		"/home/user/.edikt/hooks",
		"/opt/edikt-hooks/v0.8.0",
		"/Users/me/My.Project/.edikt/hooks",
		// Portable, anchored tokens (#11 comment item 7, D-P a): a committed
		// project settings file must not carry one machine's absolute path.
		// The host's shell expands these at hook-fire time; each is a closed
		// prefix followed by '/', then the same character class as above.
		"$HOME/.edikt/hooks",
		"$CLAUDE_PROJECT_DIR/.edikt/hooks",
		`"$HOME"/.edikt/hooks`,
		`"$CLAUDE_PROJECT_DIR"/.edikt/hooks`,
	}
	for _, v := range valid {
		if err := ValidateHookDir(v); err != nil {
			t.Errorf("ValidateHookDir(%q) = %v, want nil", v, err)
		}
	}

	invalid := []string{
		"/home/$(whoami)/hooks",
		"/home/`whoami`/hooks",
		"/home/user;rm -rf /",
		"/home/(evil)/hooks",
		"/home/user/hooks && rm -rf /",
		"/home/../etc/passwd",
		"relative/not/absolute",
		"",
		// The token set is CLOSED and ANCHORED: anything else that reaches
		// the shell as an expansion is still rejected.
		"${HOME}/.edikt/hooks",                 // braces
		"$HOMEX/.edikt/hooks",                  // a different variable sharing the prefix
		"$HOME",                                // the token alone, not followed by '/'
		"$HOME/",                               // nothing after the anchor
		"$CLAUDE_PROJECT_DIR",                  // ditto
		`"$CLAUDE_PROJECT_DIR"`,                // quoted, nothing after
		`"$HOME/.edikt/hooks"`,                 // quote does not close on the token
		`"$HOME"x/hooks`,                       // closing quote not followed by '/'
		`'$HOME'/.edikt/hooks`,                 // single quotes suppress expansion
		"$HOME/.edikt/$USER/hooks",             // mid-path '$'
		"$HOME/../etc/hooks",                   // traversal after the anchor
		"$HOME/$(id)/hooks",                    // command substitution after the anchor
		"$(echo $HOME)/hooks",                  // command substitution as the anchor
		"/a/\"$HOME\"/b",                       // a token not at the start
		"$EDIKT_HOOK_DIR/x",                    // not in the closed set
		"$CLAUDE_PROJECT_DIR/.edikt/hooks; id", // the class still applies after the anchor
	}
	for _, v := range invalid {
		if err := ValidateHookDir(v); err == nil {
			t.Errorf("ValidateHookDir(%q) = nil, want an error (a shell-denylist-permitted character must be rejected by the allowlist)", v)
		} else {
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Errorf("ValidateHookDir(%q) returned %T, want *ValidationError", v, err)
			}
		}
	}
}

// TestAtomicWrite pins AC-10.6: settings.json is written via a
// same-directory temp file, fsync, and rename — no leftover temp file, and
// the destination is always valid, fully-substituted JSON.
func TestAtomicWrite(t *testing.T) {
	tmplPath := writeTestTemplate(t, t.TempDir())
	claudeDir := t.TempDir()
	dest := filepath.Join(claudeDir, "settings.json")
	sidecar := filepath.Join(claudeDir, "state", "settings-managed.json")

	if _, err := Write(Options{TemplatePath: tmplPath, SettingsPath: dest, SidecarPath: sidecar, HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}); err != nil {
		t.Fatalf("Write: %v", err)
	}

	entries, err := os.ReadDir(claudeDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "settings.json" && e.Name() != "state" {
			t.Errorf("unexpected leftover entry in dest dir: %s (an atomic write should leave no tmp files)", e.Name())
		}
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("dest is not valid JSON: %v", err)
	}
	if parsed["permissions"] == nil {
		t.Fatal("permissions key missing from written settings.json")
	}

	hooks, _ := parsed["hooks"].(map[string]interface{})
	sessionStart, _ := hooks["SessionStart"].([]interface{})
	if len(sessionStart) == 0 {
		t.Fatal("SessionStart hook missing")
	}
	entry := sessionStart[0].(map[string]interface{})
	hooksArr := entry["hooks"].([]interface{})
	cmdVal := hooksArr[0].(map[string]interface{})["command"].(string)
	want := "/opt/edikt/hooks/session-start.sh"
	if cmdVal != want {
		t.Errorf("hook command = %q, want %q (EDIKT_HOOK_DIR substitution)", cmdVal, want)
	}
}

// TestManagedSidecarPermissionsAndHash pins AC-10.7: the sidecar is 0600
// and its managed_hash matches sha256 over the canonicalized `permissions`
// key of the ACTUAL written settings.json.
func TestManagedSidecarPermissionsAndHash(t *testing.T) {
	tmplPath := writeTestTemplate(t, t.TempDir())
	claudeDir := t.TempDir()
	dest := filepath.Join(claudeDir, "settings.json")
	sidecar := filepath.Join(claudeDir, "state", "settings-managed.json")

	if _, err := Write(Options{TemplatePath: tmplPath, SettingsPath: dest, SidecarPath: sidecar, HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}); err != nil {
		t.Fatalf("Write: %v", err)
	}

	info, err := os.Stat(sidecar)
	if err != nil {
		t.Fatalf("sidecar not written: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("sidecar mode = %v, want 0600", info.Mode().Perm())
	}

	sidecarData, err := os.ReadFile(sidecar)
	if err != nil {
		t.Fatal(err)
	}
	var state managedSidecarFile
	if err := json.Unmarshal(sidecarData, &state); err != nil {
		t.Fatalf("sidecar is not valid JSON: %v", err)
	}
	rawEntry, ok := state.Entries[resolvedTestPath(t, dest)]
	if state.Version != 2 || len(state.Entries) != 1 || !ok {
		t.Fatalf("sidecar does not record the resolved settings target: %s", sidecarData)
	}
	var got managedSidecar
	if err := json.Unmarshal(rawEntry, &got); err != nil {
		t.Fatal(err)
	}
	if got.SentinelVersion != 1 {
		t.Errorf("sentinel_version = %d, want 1", got.SentinelVersion)
	}
	if len(got.ManagedKeys) != 1 || got.ManagedKeys[0] != "permissions" {
		t.Errorf("managed_keys = %v, want [permissions]", got.ManagedKeys)
	}

	settingsData, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	var full map[string]interface{}
	if err := json.Unmarshal(settingsData, &full); err != nil {
		t.Fatal(err)
	}
	managed := map[string]interface{}{"permissions": full["permissions"]}
	canonical, err := json.Marshal(managed)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(canonical)
	want := hex.EncodeToString(sum[:])
	if got.ManagedHash != want {
		t.Errorf("managed_hash = %s, want %s (sha256 of the written settings.json's own permissions key)", got.ManagedHash, want)
	}
}

// TestManagedSidecarWriteFailureIsFatal pins the constraint that the
// sidecar write failing must be FATAL, not a swallowed `|| true` the way
// install.sh:911 used to. Its record is absent at preflight; the settings
// write creates a file where the record writer then needs a directory.
func TestManagedSidecarWriteFailureIsFatal(t *testing.T) {
	tmplPath := writeTestTemplate(t, t.TempDir())
	claudeDir := t.TempDir()
	dest := filepath.Join(claudeDir, "settings.json")

	sidecar := filepath.Join(dest, "state", "settings-managed.json")

	_, err := Write(Options{TemplatePath: tmplPath, SettingsPath: dest, SidecarPath: sidecar, HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()})
	if err == nil {
		t.Fatal("expected an error when the sidecar cannot be written, got nil")
	}
	var fatal *FatalSidecarError
	if !errors.As(err, &fatal) {
		t.Fatalf("expected *FatalSidecarError, got %T: %v", err, err)
	}

	if _, statErr := os.Stat(dest); statErr != nil {
		t.Errorf("settings.json should still have been written even though the sidecar failed: %v", statErr)
	}
}

// TestCapabilityPreflightFailsOnVersionMismatch pins AC-10.5: when the
// injected probe reports that a staged binary does NOT support
// `install settings`, CheckCapability returns an error naming the version
// it actually reported and the version the verb requires.
func TestCapabilityPreflightFailsOnVersionMismatch(t *testing.T) {
	probe := func(path string) (bool, string, error) {
		return false, "0.7.2", nil
	}
	err := CheckCapability("/staged/bin/edikt", probe)
	if err == nil {
		t.Fatal("expected an error for a binary that does not support install settings")
	}
	if !strings.Contains(err.Error(), "0.7.2") {
		t.Errorf("error should name the reported version: %v", err)
	}
	if !strings.Contains(err.Error(), "0.8.0") {
		t.Errorf("error should name the required version: %v", err)
	}
}

// TestCapabilityPreflightPassesOnSupportedVersion is the positive
// complement — a probe reporting support must not produce an error.
func TestCapabilityPreflightPassesOnSupportedVersion(t *testing.T) {
	probe := func(path string) (bool, string, error) {
		return true, "0.8.0", nil
	}
	if err := CheckCapability("/staged/bin/edikt", probe); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

// TestCapabilityPreflightSurfacesProbeError proves a probe failure (binary
// missing, not executable, crashed) is reported as an error too, rather
// than silently treated as "supported".
func TestCapabilityPreflightSurfacesProbeError(t *testing.T) {
	probe := func(path string) (bool, string, error) {
		return false, "", errors.New("exec: permission denied")
	}
	if err := CheckCapability("/staged/bin/edikt", probe); err == nil {
		t.Fatal("expected an error when the probe itself fails")
	}
}

// `install settings` REPLACES settings.json in full, so a file carrying hook
// entries the template does not produce — a user's own hooks, or another
// tool's — must stop the write rather than lose them. bok reached for plain
// `install settings` as the recovery from a broken settings file, and the
// recovery would have destroyed every user-added hook (D83 a).
func TestWrite_RefusesWhenTheFileCarriesNonTemplateHooks(t *testing.T) {
	tmplPath := writeTestTemplate(t, t.TempDir())
	dir := t.TempDir()
	dest := filepath.Join(dir, "settings.json")
	sidecar := filepath.Join(dir, "sidecar.json")
	existing := `{
  "hooks": {
    "SessionStart": [
      {"hooks": [{"type": "command", "command": "/opt/edikt/hooks/session-start.sh"}]}
    ],
    "PreToolUse": [
      {"hooks": [{"type": "command", "command": "/home/me/my-own-guard.sh"}]}
    ]
  }
}
`
	if err := os.WriteFile(dest, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{TemplatePath: tmplPath, SettingsPath: dest, SidecarPath: sidecar, HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}

	_, err := Write(opts)
	var nerr *NonTemplateEntriesError
	if !errors.As(err, &nerr) {
		t.Fatalf("want a NonTemplateEntriesError, got %v", err)
	}
	if len(nerr.Entries) != 1 || !strings.Contains(nerr.Entries[0], "my-own-guard.sh") {
		t.Fatalf("the refusal must name the entries at risk, got %v", nerr.Entries)
	}
	for _, want := range []string{"--repair", "--force", "REPLACES the project hooks block"} {
		if !strings.Contains(nerr.Error(), want) {
			t.Errorf("the refusal must offer %q:\n%s", want, nerr.Error())
		}
	}
	// NOTHING was touched: the refusal happens before the write.
	after, rerr := os.ReadFile(dest)
	if rerr != nil || string(after) != existing {
		t.Fatalf("a refused write must leave the file byte-identical:\n%s", after)
	}
	if _, serr := os.Stat(sidecar); serr == nil {
		t.Fatal("a refused write must not leave a managed sidecar behind")
	}
}

// --force is the documented way to overwrite the project hooks block.
func TestWrite_ForceOverwritesAndSaysNothingElse(t *testing.T) {
	tmplPath := writeTestTemplate(t, t.TempDir())
	dir := t.TempDir()
	dest := filepath.Join(dir, "settings.json")
	sidecar := filepath.Join(dir, "sidecar.json")
	if err := os.WriteFile(dest, []byte(`{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"/home/me/mine.sh"}]}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(Options{TemplatePath: tmplPath, SettingsPath: dest, SidecarPath: sidecar, HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir(), Force: true}); err != nil {
		t.Fatalf("--force must proceed: %v", err)
	}
	after, _ := os.ReadFile(dest)
	if strings.Contains(string(after), "mine.sh") {
		t.Fatal("--force must replace project hooks")
	}
	if !strings.Contains(string(after), "session-start.sh") {
		t.Fatalf("the template's own hooks must be written:\n%s", after)
	}
}

// A file whose hooks are exactly the template's is not a user's file, and a
// fresh install has no file at all: neither refuses.
func TestWrite_TemplateOnlyFileAndFreshInstallDoNotRefuse(t *testing.T) {
	tmplPath := writeTestTemplate(t, t.TempDir())
	for _, c := range []struct {
		name    string
		content string
		write   bool
	}{
		{"fresh install, no file", "", false},
		{"exactly the template's hooks", `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"/opt/edikt/hooks/session-start.sh"}]}]}}`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "settings.json")
			if c.write {
				if err := os.WriteFile(dest, []byte(c.content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Write(Options{TemplatePath: tmplPath, SettingsPath: dest, SidecarPath: filepath.Join(dir, "sidecar.json"), HookDir: "/opt/edikt/hooks", BackupHome: t.TempDir()}); err != nil {
				t.Fatalf("must not refuse: %v", err)
			}
		})
	}
}

// TestPortableHookDir: the portable form a project settings file carries.
// A hook dir under the project becomes the quoted project token (quoted so a
// project path with a space still reaches the shell as one word); one under
// $HOME becomes $HOME/...; anything else stays absolute. Every result must
// itself pass ValidateHookDir — a "portable" form the writer then refuses is
// no form at all.
func TestPortableHookDir(t *testing.T) {
	cases := []struct{ name, resolved, home, project, want string }{
		{"under the project", "/work/app/.edikt/hooks", "/Users/me", "/work/app", `"$CLAUDE_PROJECT_DIR"/.edikt/hooks`},
		{"project inside home: the project wins", "/Users/me/app/.edikt/hooks", "/Users/me", "/Users/me/app", `"$CLAUDE_PROJECT_DIR"/.edikt/hooks`},
		{"under home only", "/Users/me/.edikt/hooks", "/Users/me", "/work/app", "$HOME/.edikt/hooks"},
		{"no project known", "/Users/me/.edikt/hooks", "/Users/me", "", "$HOME/.edikt/hooks"},
		{"outside both", "/opt/edikt/hooks", "/Users/me", "/work/app", "/opt/edikt/hooks"},
		{"a sibling sharing a prefix is not under the project", "/work/app2/.edikt/hooks", "", "/work/app", "/work/app2/.edikt/hooks"},
		{"the project root itself is not a hook dir under it", "/work/app", "", "/work/app", "/work/app"},
		{"trailing slash on the root", "/work/app/.edikt/hooks", "", "/work/app/", `"$CLAUDE_PROJECT_DIR"/.edikt/hooks`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := PortableHookDir(c.resolved, c.home, c.project)
			if got != c.want {
				t.Fatalf("PortableHookDir(%q, %q, %q) = %q, want %q", c.resolved, c.home, c.project, got, c.want)
			}
			if err := ValidateHookDir(got); err != nil {
				t.Fatalf("the portable form %q fails ValidateHookDir: %v", got, err)
			}
		})
	}
}

func TestWriteRetiresOnlyStockWorktreeHooks(t *testing.T) {
	for _, tc := range []struct {
		name, edit string
	}{
		{"stock", ""},
		{"user path", "/custom"},
		{"suffix", " --my-arg"},
		{"matcher", "matcher"},
		{"extra hook", "second"},
		{"custom prompt", "prompt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			opts := Options{TemplatePath: writeTestTemplate(t, dir), SettingsPath: filepath.Join(dir, "settings.json"), SidecarPath: filepath.Join(dir, "record.json"), HookDir: "/opt/edikt/hooks", BackupHome: dir}
			stock := `{"hooks":{"WorktreeCreate":[{"hooks":[{"type":"command","command":"/opt/edikt/hooks/worktree-create.sh"}]}],"WorktreeRemove":[{"hooks":[{"type":"command","command":"/opt/edikt/hooks/worktree-remove.sh"}]}]}}`
			switch tc.edit {
			case "prompt":
				stock = `{"hooks":{"SessionStart":[{"hooks":[{"type":"prompt","prompt":"keep me"}]}]}}`
			case "matcher":
				stock = strings.Replace(stock, `[{"hooks"`, `[{"matcher":"custom","hooks"`, 1)
			case "second":
				stock = strings.Replace(stock, `[{"type"`, `[{"type":"command","command":"custom"},{"type"`, 1)
			case "/custom":
				stock = strings.Replace(stock, opts.HookDir, tc.edit, 1)
			case " --my-arg":
				stock = strings.Replace(stock, ".sh", ".sh"+tc.edit, 1)
			}
			if err := os.WriteFile(opts.SettingsPath, []byte(stock), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := Write(opts)
			after, readErr := os.ReadFile(opts.SettingsPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if tc.edit == "" {
				if err != nil || strings.Contains(string(after), "Worktree") || !strings.Contains(string(after), "SessionStart") {
					t.Fatalf("stock upgrade: %v, %s", err, after)
				}
				return
			}
			var refusal *NonTemplateEntriesError
			if !errors.As(err, &refusal) || string(after) != stock {
				t.Fatalf("wanted unchanged file and refusal, got %v, %s", err, after)
			}
		})
	}
}

func TestWriteRefusesUnparseableSettings(t *testing.T) {
	for _, body := range []string{"{not json", "null", "{}{}"} {
		dir := t.TempDir()
		opts := Options{TemplatePath: writeTestTemplate(t, dir), SettingsPath: filepath.Join(dir, "settings.json"), SidecarPath: filepath.Join(dir, "record.json"), HookDir: "/opt/edikt/hooks", BackupHome: dir}
		if err := os.WriteFile(opts.SettingsPath, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Write(opts); err == nil {
			t.Fatalf("overwrote unreadable settings %q", body)
		}
		if got, err := os.ReadFile(opts.SettingsPath); err != nil || string(got) != body {
			t.Fatalf("refusal changed settings: %s (%v)", got, err)
		}
	}
}

func TestPreserveCustomGroupOnStockHook(t *testing.T) {
	for _, field := range []string{`"matcher":"only-my-files"`, `"if":"Edit(foo)"`, `"extension":{"custom":true}`} {
		dir := t.TempDir()
		opts := Options{SettingsPath: filepath.Join(dir, "settings.json"), TemplatePath: writeTestTemplate(t, dir), HookDir: "/opt/edikt/hooks", BackupHome: dir, SidecarPath: filepath.Join(dir, "metadata")}
		content := strings.ReplaceAll(testTemplate, "${EDIKT_HOOK_DIR}", opts.HookDir)
		content = strings.Replace(content, `"SessionStart": [`+"\n      {", `"SessionStart": [{`+field+",", 1)
		if err := os.WriteFile(opts.SettingsPath, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := Write(opts)
		var refused *NonTemplateEntriesError
		if !errors.As(err, &refused) {
			t.Errorf("custom group %s: %v", field, err)
		}
		if after, err := os.ReadFile(opts.SettingsPath); err != nil || string(after) != content {
			t.Error("original settings changed")
		}
	}
}

func TestFirstGlobalWriteProtectsExistingPermissions(t *testing.T) {
	dir := t.TempDir()
	opts := Options{SettingsPath: filepath.Join(dir, "settings.json"), TemplatePath: writeTestTemplate(t, dir), HookDir: "/opt/edikt/hooks", BackupHome: dir, SidecarPath: filepath.Join(dir, "metadata"), UserScope: true}
	content := `{"permissions":{"deny":["Read(secret)"]},"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"custom.sh"}]}]}}`
	if err := os.WriteFile(opts.SettingsPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := Write(opts)
	var refused *PermissionsEditedError
	if !errors.As(err, &refused) {
		t.Errorf("want permission refusal, got %v", err)
	}
	if after, err := os.ReadFile(opts.SettingsPath); err != nil || string(after) != content {
		t.Error("original settings changed")
	}
	opts.OverwritePermissions = true
	if _, err := Write(opts); err != nil {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(opts.SettingsPath); err != nil || !strings.Contains(string(after), "custom.sh") {
		t.Error("custom user hook lost")
	}
}

package cmd

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func hooksConfigFixture(t *testing.T, config string) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	for _, key := range []string{"HOME", "EDIKT_HOME", "EDIKT_ROOT", "XDG_CONFIG_HOME", "CODEX_HOME"} {
		dir := filepath.Join(root, key)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, dir)
	}
	t.Setenv("PATH", root)
	t.Setenv("EDIKT_INVOKER", "ci")
	t.Setenv("EDIKT_SKIP_VERSION_GATE", "1")
	writeFile(t, filepath.Join(root, ".edikt/config.yaml"), config)
	return root
}

func runHooksConfig(args ...string) (string, error) {
	cmd := newConfigCmd()
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestConfigCodexHooksDetect(t *testing.T) {
	for _, signal := range []string{"directory", "agents", "path", "relative-path", "none", "wrong-types", "not-executable"} {
		t.Run(signal, func(t *testing.T) {
			root := hooksConfigFixture(t, "base: docs\n")
			switch signal {
			case "directory":
				if err := os.Mkdir(".codex", 0700); err != nil {
					t.Fatal(err)
				}
			case "agents":
				writeFile(t, "AGENTS.md", "instructions")
			case "path", "relative-path":
				writeFile(t, "codex", "must never execute this file")
				if err := os.Chmod("codex", 0700); err != nil {
					t.Fatal(err)
				}
				if signal == "relative-path" {
					t.Setenv("PATH", ".")
				}
			case "wrong-types":
				writeFile(t, ".codex", "not a directory")
				if err := os.Mkdir("AGENTS.md", 0700); err != nil {
					t.Fatal(err)
				}
			case "not-executable":
				writeFile(t, "codex", "not executable")
			}
			before, _ := os.ReadFile(filepath.Join(root, ".edikt/config.yaml"))
			out, err := runHooksConfig("codex-hooks", "detect")
			if signal == "none" || signal == "wrong-types" || signal == "not-executable" {
				e, ok := errors.AsType[*exitCodeError](err)
				if !ok || e.code != 3 || out != "" {
					t.Fatalf("out=%q err=%v", out, err)
				}
			} else if err != nil || out != "detected\n" {
				t.Fatalf("out=%q err=%v", out, err)
			}
			after, _ := os.ReadFile(filepath.Join(root, ".edikt/config.yaml"))
			if !bytes.Equal(before, after) {
				t.Fatal("detect wrote config")
			}
		})
	}
}

func TestConfigCodexHooksDetectBeforeInit(t *testing.T) {
	hooksConfigFixture(t, "base: docs\n")
	if err := os.Remove(".edikt/config.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(".codex", 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := runHooksConfig("codex-hooks", "detect"); err != nil || out != "detected\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, err := os.Stat(".edikt/config.yaml"); !os.IsNotExist(err) {
		t.Fatal("detection created config")
	}
	if _, err := runHooksConfig("codex-hooks", "set", "true"); err == nil {
		t.Fatal("setter accepted a missing config")
	}
}

func TestConfigCodexHooksSet(t *testing.T) {
	for _, input := range []string{
		"# keep\nbase: docs # unchanged\n",
		"codex:\n  review: {route: auto} # keep\nbase: docs\n",
		"codex:\n  hooks:\n    other: keep\nbase: docs\n",
		"codex:\n  hooks:\n    enabled: false # keep\n  review: {route: auto}\n",
		"codex: {hooks: {enabled: false}, review: {route: auto}} # keep\n",
		"{base: docs, codex: {}}\n",
		"# Unicode café\r\ncodex:\r\n  hooks: {}\r\n",
		"\ufeffcodex: {hooks: {enabled: false}}\n",
		"codex:\r  hooks:\r    enabled: false\rbase: docs\r",
	} {
		t.Run(input, func(t *testing.T) {
			root := hooksConfigFixture(t, input)
			path := filepath.Join(root, ".edikt/config.yaml")
			if err := os.Chmod(path, 0600); err != nil {
				t.Fatal(err)
			}
			for _, value := range []string{"true", "false"} {
				if _, err := runHooksConfig("codex-hooks", "set", value); err != nil {
					t.Fatal(err)
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var cfg struct {
					Codex struct{ Hooks struct{ Enabled bool } }
				}
				if err := yaml.Unmarshal(raw, &cfg); err != nil {
					t.Fatal(err)
				}
				if cfg.Codex.Hooks.Enabled != (value == "true") {
					t.Fatalf("wrong value: %s", raw)
				}
				for _, kept := range []string{"# keep", "base: docs", "review: {route: auto}", "other: keep", "# Unicode café"} {
					if strings.Contains(input, kept) && !strings.Contains(string(raw), kept) {
						t.Fatalf("lost %q: %s", kept, raw)
					}
				}
				info, _ := os.Stat(path)
				if info.Mode().Perm() != 0600 {
					t.Fatal("changed mode")
				}
				before := string(raw)
				if _, err := runHooksConfig("codex-hooks", "set", value); err != nil {
					t.Fatal(err)
				}
				raw, _ = os.ReadFile(path)
				if string(raw) != before {
					t.Fatal("not idempotent")
				}
			}
			entries, _ := os.ReadDir(filepath.Dir(path))
			if len(entries) != 1 {
				t.Fatalf("left temporary files: %v", entries)
			}
		})
	}
}

func TestConfigCodexHooksRejectsInvalid(t *testing.T) {
	for _, input := range []string{"codex: null\n", "codex: []\n", "codex: {hooks: null}\n", "codex: {hooks: {enabled: yes}}\n", "codex: {hooks: {enabled: 'true'}}\n", "codex: {hooks: {enabled: true, enabled: false}}\n", "base: docs\nbase: other\n", "---\nbase: docs\n---\nbase: other\n", "codex: {<<: {hooks: {enabled: false}}}\n", "[broken"} {
		t.Run(input, func(t *testing.T) {
			root := hooksConfigFixture(t, input)
			if _, err := runHooksConfig("codex-hooks", "set", "true"); err == nil {
				t.Fatal("accepted invalid config")
			}
			got, _ := os.ReadFile(filepath.Join(root, ".edikt/config.yaml"))
			if string(got) != input {
				t.Fatal("changed rejected config")
			}
		})
	}
	for _, value := range []string{"yes", "TRUE", "1", "", " true", "false; touch bad"} {
		t.Run(value, func(t *testing.T) {
			root := hooksConfigFixture(t, "base: docs\n")
			if _, err := runHooksConfig("codex-hooks", "set", value); err == nil {
				t.Fatal("accepted invalid boolean")
			}
			got, _ := os.ReadFile(filepath.Join(root, ".edikt/config.yaml"))
			if string(got) != "base: docs\n" {
				t.Fatal("changed rejected config")
			}
		})
	}
}

func TestConfigCodexHooksPreservesBytesAndReplacesAtomically(t *testing.T) {
	input := "# café\r\ncodex:\r\n  hooks:\r\n    enabled: FALSE # retain\r\n  review: {route: auto}\r\nbase: docs\r\n"
	root := hooksConfigFixture(t, input)
	path := filepath.Join(root, ".edikt/config.yaml")
	old, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err := runHooksConfig("codex-hooks", "set", "true"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != strings.Replace(input, "FALSE", "true", 1) {
		t.Fatalf("unrelated bytes changed: %q", got)
	}
	oldInfo, err := old.Stat()
	if err != nil {
		t.Fatal(err)
	}
	newInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(oldInfo, newInfo) {
		t.Fatal("modified the existing inode instead of replacing atomically")
	}
}

func TestConfigCodexHooksFrontDoor(t *testing.T) {
	root := hooksConfigFixture(t, "base: docs\n")
	leaf, _, err := rootCmd.Find([]string{"config", "codex-hooks", "set"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDIKT_INVOKER", "")
	old := isTerminalStdin
	isTerminalStdin = func() bool { return false }
	t.Cleanup(func() { isTerminalStdin = old })
	if e, ok := errors.AsType[*exitCodeError](checkFrontDoor(leaf, root)); !ok || e.code != 4 {
		t.Fatal("config setter is not walled")
	}
	for _, invoker := range []string{"/edikt:init", "/edikt:config"} {
		t.Setenv("EDIKT_INVOKER", invoker)
		if err := checkFrontDoor(leaf, root); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConfigCodexHooksRefusesSymlink(t *testing.T) {
	for _, kind := range []string{"file", "directory"} {
		t.Run(kind, func(t *testing.T) {
			root := hooksConfigFixture(t, "base: docs\n")
			path := filepath.Join(root, ".edikt/config.yaml")
			target := filepath.Join(os.Getenv("CODEX_HOME"), "config.yaml")
			writeFile(t, target, "owner state\n")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			link, destination := path, target
			if kind == "directory" {
				link, destination = filepath.Dir(path), filepath.Dir(target)
				if err := os.Remove(link); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(destination, link); err != nil {
				t.Fatal(err)
			}
			if _, err := runHooksConfig("codex-hooks", "set", "true"); err == nil {
				t.Fatal("accepted symlink")
			}
			got, err := os.ReadFile(target)
			if err != nil || string(got) != "owner state\n" {
				t.Fatalf("modified target: %q %v", got, err)
			}
		})
	}
}

func initHooksText(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../../commands/init.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestInitAsksOnceWhenCodexDetected(t *testing.T) {
	text := initHooksText(t)
	question := "Enforce rules in interactive Codex sessions?"
	if strings.Count(text, question) != 1 {
		t.Fatal("expected exactly one opt-in question")
	}
	for _, required := range []string{"Codex will show a folder-trust prompt.", "Codex will show a hook-trust prompt.", "only on an explicit yes", "Never write the Codex home or Codex trust state", "EDIKT_INVOKER=/edikt:init edikt config codex-hooks detect", "EDIKT_INVOKER=/edikt:init edikt config codex-hooks set true"} {
		if !strings.Contains(text, required) {
			t.Errorf("missing %q", required)
		}
	}
	var header map[string]any
	if err := yaml.Unmarshal([]byte(strings.Split(text, "---")[1]), &header); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, item := range header["stops"].([]any) {
		s := item.(map[string]any)
		if s["id"] == "codex-hooks-opt-in" {
			count++
			if s["default"] != "no" || s["on_silence"] != "safe-side" || s["prompt"] != question {
				t.Fatalf("unsafe opt-in: %v", s)
			}
		}
	}
	if count != 1 {
		t.Fatal("missing single safe-side stop")
	}
}

// Init is a markdown interview, so these assertions measure its declared
// branches, not a live model's adherence to them. Detect/set are exercised above.
func TestInitCodexHooksPromptCases(t *testing.T) {
	text := initHooksText(t)
	for _, row := range []string{
		"| detected | interactive | explicit yes | ask once | set true |",
		"| detected | interactive | any other answer | ask once | write nothing |",
		"| detected | non-interactive | any | do not ask | write nothing |",
		"| absent | any | any | do not ask | write nothing |",
	} {
		if !strings.Contains(text, row) {
			t.Errorf("missing interview case %s", row)
		}
	}
}

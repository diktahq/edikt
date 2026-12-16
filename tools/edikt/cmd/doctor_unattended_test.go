package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorUnattended(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".edikt")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("EDIKT_HOME", root)
	t.Setenv("EDIKT_ROOT", root)
	t.Setenv("CLAUDE_HOME", filepath.Join(home, ".claude"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	var baseline string
	const line = "  Unattended mode: on (EDIKT_UNATTENDED=1); suggestions go to the hook ledger.\n"
	for _, value := range []string{"unset", "0", "1", "true"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("EDIKT_UNATTENDED", value)
			if value == "unset" {
				if err := os.Unsetenv("EDIKT_UNATTENDED"); err != nil {
					t.Fatal(err)
				}
			}
			out, err := runCmd(t, "doctor", "--quick")
			if err != nil {
				t.Fatalf("doctor --quick: %v\n%s", err, out)
			}
			if value == "unset" {
				baseline = out
				if strings.Contains(out, "  Unattended mode:") {
					t.Fatalf("unset switch reported unattended mode: %q", out)
				}
			} else if value == "1" {
				if out != baseline+line {
					t.Fatalf("doctor = %q, want original output plus one status line", out)
				}
			} else if out != baseline {
				t.Fatalf("non-1 switch changed doctor output: %q, want %q", out, baseline)
			}
		})
	}
}

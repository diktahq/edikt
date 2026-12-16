package cmd

import (
	"bytes"
	"strings"
	"testing"
)

func TestHookRunHost(t *testing.T) {
	for _, host := range []string{"codex", "invalid", "CODEX", "codex --bad"} {
		t.Run(host, func(t *testing.T) {
			t.Setenv("EDIKT_HOME", t.TempDir())
			t.Setenv("EDIKT_ROOT", t.TempDir())
			cmd := newHookRunCmd()
			var output bytes.Buffer
			cmd.SetOut(&output)
			cmd.SetErr(&output)
			cmd.SetIn(strings.NewReader("{}"))
			cmd.SetArgs([]string{"session-start", "--host", host})
			err := cmd.Execute()
			if host == "codex" {
				if err != nil || output.Len() != 0 {
					t.Fatalf("placeholder: %v %q", err, output.String())
				}
			} else if err == nil {
				t.Fatal("invalid host accepted")
			}
		})
	}
}

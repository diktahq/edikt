package hook

import (
	"os"
	"path/filepath"
	"testing"
)

// ADR-023.R10. Exercise the resolver independently of whether a particular
// agent is a gate. In particular, a default alone need not register an agent.
func TestSubagentStopThresholdPriority(t *testing.T) {
	for _, tc := range []struct{ name, env, config, want string }{
		{"environment", "info", "  security: warning\n  default: critical", "info"},
		{"agent", "", "  security: warning\n  default: info", "warning"},
		{"default", "", "  default: info", "info"},
		{"fallback", "", "  qa: info", "critical"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("EDIKT_GATE_SEVERITY_THRESHOLD", tc.env)
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, ".edikt"), 0o700); err != nil {
				t.Fatal(err)
			}
			config := filepath.Join(root, ".edikt", "config.yaml")
			if err := os.WriteFile(config, []byte("gates:\n"+tc.config+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := subagentStopThreshold(root, "security"); got != tc.want {
				t.Errorf("threshold = %q, want %q", got, tc.want)
			}
		})
	}
}

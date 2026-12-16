package govrun

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadConfig_NonMappingRulesPreservePaths(t *testing.T) {
	for _, rules := range []string{"[code-quality]", "code-quality", "null", "42"} {
		t.Run(rules, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, ".edikt"), 0o755); err != nil {
				t.Fatal(err)
			}
			config := "base: knowledge\nrules: " + rules + "\npaths:\n  decisions: custom/adrs\n  invariants: custom/invariants\n  guidelines: custom/guidelines\n  specs: custom/specs\n"
			if err := os.WriteFile(filepath.Join(root, ".edikt", "config.yaml"), []byte(config), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadConfig(root)
			if err != nil {
				t.Fatalf("rules shape must not break shared config loading: %v", err)
			}
			if cfg.Base != "knowledge" || cfg.Paths.Specs != "custom/specs" || cfg.Paths.Plans != "knowledge/plans" {
				t.Errorf("base and paths lost: %+v", cfg)
			}
			want := []string{"custom/adrs", "custom/invariants", "custom/guidelines"}
			if got := GovernanceDirs(root); !reflect.DeepEqual(got, want) {
				t.Errorf("GovernanceDirs = %v, want %v", got, want)
			}
		})
	}
}

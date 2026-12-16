package migrate

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestUpgradeTemplates_CoverEveryCase(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	body, err := os.ReadFile(filepath.Join(root, "commands", "upgrade.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := make(map[string]bool, len(Cases)+2)
	for _, key := range Cases {
		want[key] = true
	}
	want["rule-id-duplicate"] = true
	want["check-rules"] = true

	headings := regexp.MustCompile(`(?m)^#### Case: (\S+)[\t ]*$`).FindAllSubmatch(body, -1)
	all := regexp.MustCompile(`(?m)^#### Case:[^\n]*$`).FindAll(body, -1)
	if len(all) != len(headings) {
		t.Errorf("every case heading must name exactly one key: %d headings, %d valid", len(all), len(headings))
	}
	seen := make(map[string]int, len(headings))
	for _, heading := range headings {
		key := string(heading[1])
		seen[key]++
		if !want[key] {
			t.Errorf("unknown upgrade case %q", key)
		}
	}
	for key := range want {
		if seen[key] != 1 {
			t.Errorf("upgrade case %q has %d sections, want exactly one", key, seen[key])
		}
	}
}

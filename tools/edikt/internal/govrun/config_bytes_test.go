package govrun

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGovernanceDirsFromConfig(t *testing.T) {
	home := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "GIT_CONFIG_GLOBAL", "EDIKT_HOME", "EDIKT_ROOT"} {
		t.Setenv(k, filepath.Join(home, k))
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".edikt"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"", "base: custom\n", "paths:\n  decisions: rules/adr\n  invariants: rules/inv\n  guidelines: rules/gl\n", "paths: [broken"} {
		if err := os.WriteFile(filepath.Join(root, ".edikt/config.yaml"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := GovernanceDirsFromConfig([]byte(text))
		_, diskErr := LoadConfig(root)
		if (err == nil) != (diskErr == nil) {
			t.Fatalf("bytes error %v != disk error %v", err, diskErr)
		}
		if err != nil {
			continue
		}
		if want := GovernanceDirs(root); !slices.Equal(got, want) {
			t.Fatalf("bytes %v != disk %v", got, want)
		}
	}
}

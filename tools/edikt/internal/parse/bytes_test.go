package parse

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadDocumentBytes(t *testing.T) {
	home := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "GIT_CONFIG_GLOBAL", "EDIKT_HOME", "EDIKT_ROOT"} {
		t.Setenv(k, filepath.Join(home, k))
	}
	for _, text := range []string{"---\r\nid: INV-001\r\nstatus: active\r\n---\r\n## Statement\r\nKeep it.\r\n", "**Status:** Accepted\n\nBody", "---\nid: [broken\n---\n"} {
		path := filepath.Join(home, "record.md")
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		want, diskErr := LoadDocument(path)
		got, err := LoadDocumentBytes(path, []byte(text))
		if (err != nil) != (diskErr != nil) || !reflect.DeepEqual(got, want) {
			t.Fatalf("bytes = %#v, %v; disk = %#v, %v", got, err, want, diskErr)
		}
	}
	if _, err := LoadDocumentBytes("absent.md", []byte("Body")); err != nil {
		t.Fatal(err)
	}
}

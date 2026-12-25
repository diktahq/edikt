package govrun

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func TestFindSupersededActive(t *testing.T) {
	cases := []struct {
		name       string
		supersedes string
		want       []SupersededActiveRec
	}{
		{"nothing replaced", "", nil},
		{"empty value", "supersedes:        # optional\n", nil},
		{"null", "supersedes: null\n", nil},
		{"one", "supersedes: ADR-001\n", []SupersededActiveRec{{"ADR-001", "ADR-009"}}},
		{"several on one line", "supersedes: ADR-001, ADR-002\n", []SupersededActiveRec{{"ADR-001", "ADR-009"}, {"ADR-002", "ADR-009"}}},
		{"a YAML list", "supersedes: [ADR-002, INV-001]\n", []SupersededActiveRec{{"ADR-002", "ADR-009"}, {"INV-001", "ADR-009"}}},
		{"already retired, so not among the active", "supersedes: ADR-007\n", nil},
		{"only a part of it", "supersedes: ADR-001 (the launcher clause)\n", nil},
		{"itself", "supersedes: ADR-009\n", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var pairs []sidecar.Pair
			for _, id := range []string{"ADR-001", "ADR-002", "INV-001", "ADR-009"} {
				text := "---\nid: " + id + "\nstatus: accepted\n"
				if id == "ADR-009" {
					text += tc.supersedes
				}
				path := filepath.Join(dir, id+"-x.md")
				if err := os.WriteFile(path, []byte(text+"---\n\n# "+id+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				pairs = append(pairs, sidecar.Pair{ArtifactID: id, ParentPath: path})
			}
			if got := findSupersededActive(pairs); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

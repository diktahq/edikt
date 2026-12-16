package phaseb

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func TestSuppressedProhibitions_AllCompileRoutes(t *testing.T) {
	for _, name := range []string{"scoped", "pathless", "pathless-invariant"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			pair := mkPair(t, root, "ADR-900-test", "testing", []sidecar.Directive{{Text: "A live directive."}})
			if name != "scoped" {
				pair.Sidecar.Paths = nil
			}
			if name == "pathless-invariant" {
				pair.ArtifactID = "INV-900"
			}
			const dropped = "MUST NOT use the retired transport."
			const kept = "MUST NOT disable the current transport."
			pair.Sidecar.Prohibitions = []sidecar.Prohibition{
				{Text: dropped, SourceExcerpt: sidecar.SourceExcerpt{LineStart: 1, LineEnd: 1, Quote: "retired"}},
				{Text: kept, SourceExcerpt: sidecar.SourceExcerpt{LineStart: 1, LineEnd: 1, Quote: "current"}},
			}
			pair.Sidecar.Directives[0].SourceExcerpt = sidecar.SourceExcerpt{LineStart: 1, LineEnd: 1, Quote: "active"}
			raw, err := sidecar.Marshal(pair.Sidecar)
			if err != nil {
				t.Fatal(err)
			}
			raw = append(raw, []byte("suppressed_prohibitions:\n  - "+dropped+"\n")...)
			if err := os.WriteFile(pair.SidecarPath, raw, 0o644); err != nil {
				t.Fatal(err)
			}
			pair.Sidecar, err = sidecar.Load(pair.SidecarPath)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Merge(root, []sidecar.Pair{pair}, Options{}); err != nil {
				t.Fatal(err)
			}
			foundKept := false
			err = filepath.WalkDir(filepath.Join(root, ".claude"), func(path string, e os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if e.IsDir() {
					return nil
				}
				body, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				if strings.Contains(string(body), dropped) {
					t.Errorf("suppressed prohibition leaked into %s", path)
				}
				foundKept = foundKept || strings.Contains(string(body), kept)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if !foundKept {
				t.Error("live prohibition disappeared from all compile output")
			}
			for _, entries := range BuildDeliveryMap([]sidecar.Pair{pair}, nil) {
				for _, entry := range entries {
					if strings.HasSuffix(entry.ID, ":p01") {
						t.Errorf("suppressed prohibition leaked into delivery map: %+v", entry)
					}
				}
			}
		})
	}
}

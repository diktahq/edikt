package pinpreserve

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func TestPreserve_SuppressedProhibitionsSurviveRegeneration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.edikt.yaml")
	writeSidecar(t, path, &sidecar.Sidecar{Directives: []sidecar.Directive{anchored("An active rule.")}})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, []byte("suppressed_prohibitions:\n  - MUST NOT use the old transport.\n")...)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := sidecar.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	writeSidecar(t, path, &sidecar.Sidecar{Directives: []sidecar.Directive{anchored("An active rule.")}})
	if _, err := PreservePinned("ADR-900", before, nil, path); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), "suppressed_prohibitions:\n  - MUST NOT use the old transport.") {
		t.Fatalf("regeneration lost the authored suppression:\n%s", after)
	}
}

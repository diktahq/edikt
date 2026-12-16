package cmd

import (
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"os"
	"path/filepath"
	"testing"
)

func TestAddManualDirective_V3MintsID(t *testing.T) {
	scratch := t.TempDir()
	t.Setenv("HOME", scratch)
	t.Setenv("EDIKT_HOME", filepath.Join(scratch, "edikt"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(scratch, "host"))
	t.Setenv("EDIKT_INVOKER", "ci")
	t.Setenv("EDIKT_SKIP_VERSION_GATE", "1")
	raw, err := os.ReadFile("../../../test/fixtures/sidecars/v3/valid/full.edikt.yaml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ADR-900-example.edikt.yaml")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	out, err := runCmd(t, "sidecar", "add-manual-directive", "--path", path, "--text", "Callers MUST preserve identity.")
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	sc, err := sidecar.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.ManualDirectives) != 2 || sc.ManualDirectiveIDs[1] != "ADR-900.M2" || sc.NextManualSeq != 3 {
		t.Fatalf("%+v", sc)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := sidecar.ValidateRawAgainstDeclaredSchema(data); err != nil {
		t.Fatal(err)
	}
	_, err = runCmd(t, "sidecar", "add-manual-directive", "--path", path, "--text", "Callers MUST preserve identity.")
	if err == nil {
		t.Fatal("duplicate accepted")
	}
	after, _ := os.ReadFile(path)
	if string(data) != string(after) {
		t.Fatal("duplicate consumed id or wrote sidecar")
	}
}

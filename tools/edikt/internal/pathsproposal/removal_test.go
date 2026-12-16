package pathsproposal

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func TestPreviewRemovalEffectiveRules(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	const file = "src/runner.go"
	if err := os.WriteFile(filepath.Join(root, file), []byte("package runner\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const text = "The runner MUST live at `src/runner.go`."
	tests := []struct {
		name      string
		sc        sidecar.Sidecar
		wantNamed bool
	}{
		{name: "active directive", sc: sidecar.Sidecar{Directives: []sidecar.Directive{{Text: text}}}, wantNamed: true},
		{name: "suppressed directive", sc: sidecar.Sidecar{
			Directives: []sidecar.Directive{{Text: text}}, SuppressedDirectives: []string{text},
		}},
		{name: "suppression requires exact text", sc: sidecar.Sidecar{
			Directives: []sidecar.Directive{{Text: text}}, SuppressedDirectives: []string{text + " "},
		}, wantNamed: true},
		{name: "other active directive still names file", sc: sidecar.Sidecar{
			Directives: []sidecar.Directive{{Text: text}, {Text: "Keep src/runner.go hermetic."}}, SuppressedDirectives: []string{text},
		}, wantNamed: true},
		{name: "manual directive", sc: sidecar.Sidecar{ManualDirectives: []string{text}}, wantNamed: true},
		{name: "manual wins over suppression", sc: sidecar.Sidecar{
			Directives: []sidecar.Directive{{Text: text}}, SuppressedDirectives: []string{text}, ManualDirectives: []string{text},
		}, wantNamed: true},
		{name: "directive suppression leaves prohibition active", sc: sidecar.Sidecar{
			Prohibitions: []sidecar.Prohibition{{Text: text}}, SuppressedDirectives: []string{text},
		}, wantNamed: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prev, err := PreviewRemoval("src/**/*", []string{"other/**/*"}, &tt.sc, root)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(prev.Lost, []string{file}) {
				t.Fatalf("Lost = %v, want [%s]", prev.Lost, file)
			}
			var want []string
			if tt.wantNamed {
				want = []string{file}
			}
			if !slices.Equal(prev.NamedLost, want) {
				t.Errorf("NamedLost = %v, want %v", prev.NamedLost, want)
			}
		})
	}
}

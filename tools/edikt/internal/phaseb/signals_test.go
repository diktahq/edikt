package phaseb

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

// A byte comparison alone misses a read that populates an unused routing
// field. Check selectors in the delivery packages, leaving judges and
// sidecar comparison free to use the metadata.
func signalReads(t *testing.T, path string, src []byte) []token.Position {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var reads []token.Position
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name == "Signals" {
			reads = append(reads, fset.Position(s.Pos()))
		}
		return true
	})
	return reads
}

func TestDeliveryDoesNotReadSignals(t *testing.T) {
	injected := false
	for _, pkg := range []string{"compile", "phaseb", "render", "govrun"} {
		files, err := filepath.Glob(filepath.Join("..", pkg, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		scanned := 0
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			scanned++
			for _, pos := range signalReads(t, path, src) {
				t.Errorf("%s: delivery code reads Signals", pos)
			}
			if pkg == "phaseb" && filepath.Base(path) == "merge.go" {
				injected = true
				mutant := append(src, []byte("\nfunc probe(s *sidecar.Sidecar) { _ = s.Signals }\n")...)
				if len(signalReads(t, path, mutant)) != 1 {
					t.Errorf("%s: expected exactly one planted read", path)
				}
			}
		}
		if scanned == 0 {
			t.Fatalf("no production files scanned in %s", pkg)
		}
	}
	if !injected {
		t.Fatal("did not exercise a planted Signals read in the merge source")
	}
}

func TestDeliveryOmitsSignalText(t *testing.T) {
	root := t.TempDir()
	pair := mkPair(t, root, "ADR-001-test", "architecture", []sidecar.Directive{
		{Text: "Keep the original rule. (ref: ADR-001)"},
	})
	const signal = "private-routing-keyword"
	pair.Sidecar.Signals = []string{signal}
	res, err := Merge(root, []sidecar.Pair{pair}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, surface := range res.Surfaces {
		content, err := os.ReadFile(filepath.Join(root, surface.Path))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(content, []byte(signal)) {
			t.Errorf("%s leaked a signal", surface.Path)
		}
		found = found || bytes.Contains(content, []byte("Keep the original rule"))
	}
	if !found {
		t.Fatal("no rendered surface contained the control rule")
	}
	if len(pair.Sidecar.Signals) != 1 || pair.Sidecar.Signals[0] != signal {
		t.Fatal("merge changed the source signals")
	}
}

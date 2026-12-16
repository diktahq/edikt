package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func compiledRegisterFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".edikt/config.yaml"), "base: docs\n")
	parent := filepath.Join(root, "docs/decisions/ADR-101-retired.md")
	writeTestFile(t, parent, "---\nstatus: superseded-by-ADR-202\n---\n# Retired\n")
	writeTestFile(t, filepath.Join(root, "docs/invariants/INV-001-active.md"), "# Invariant\n")
	active := sidecar.Pair{ArtifactID: "INV-001", Kind: sidecar.KindInvariant, Sidecar: &sidecar.Sidecar{Topic: "recovery", Directives: []sidecar.Directive{{Text: "Recovery MUST preserve constraints. (ref: INV-001)"}}}}
	pairs, err := sidecar.Discover(root, []string{"docs/decisions"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := phaseb.Merge(root, []sidecar.Pair{active}, phaseb.Options{RetiredPairs: pairs, RecordDirs: []string{"docs/decisions", "docs/invariants", "docs/guidelines"}}); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestSessionCompact_OmitsRegister(t *testing.T) {
	root := compiledRegisterFixture(t)
	// Compaction consumes the compiled result, even after the retired source
	// is gone. Its project root must still resolve from a nested directory.
	if err := os.Remove(filepath.Join(root, "docs/decisions/ADR-101-retired.md")); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "nested")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	res := sessionCompact(&Invocation{Payload: adapter.Payload{Source: "compact"}})
	msg := res.Response.Context
	const pointer = "- ADR-101 superseded by ADR-202; read ADR-202. (ref: ADR-101)"
	if strings.Contains(msg, pointer) || strings.Contains(msg, "Register") || !strings.Contains(msg, "Recovery MUST preserve constraints") {
		t.Fatalf("only invariants must be recovered: %q", msg)
	}
	if strings.Contains(msg, ":sha256]") || strings.Contains(msg, ":start]") {
		t.Fatal("integrity metadata leaked into recovery")
	}
	encoded, err := adapter.Encode("SessionStart", res.Response)
	if err != nil || !json.Valid(encoded) {
		t.Fatalf("invalid response: %s %v", encoded, err)
	}
}

func TestSessionCompact_NoRegisterUnchanged(t *testing.T) {
	TestSessionCompact_FallbackRecordingUnchanged(t)
}

func TestSessionCompact_NonCompactSourceNoRegister(t *testing.T) {
	t.Chdir(compiledRegisterFixture(t))
	for _, source := range []string{"startup", "resume", "clear", ""} {
		if got := sessionCompact(&Invocation{Payload: adapter.Payload{Source: source}}).Response; got != (adapter.Response{}) {
			t.Fatalf("source %q delivered %+v", source, got)
		}
	}
}

func TestSessionCompact_IgnoresInvalidRegister(t *testing.T) {
	root := compiledRegisterFixture(t)
	path := filepath.Join(root, ".claude/rules/governance/retired.md")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(body), "; read ADR-202.", "; read ADR-999.", 1)
	if tampered == string(body) {
		t.Fatal("fixture has no Register pointer")
	}
	writeTestFile(t, path, tampered)
	t.Chdir(root)
	res := sessionCompact(&Invocation{Payload: adapter.Payload{Source: "compact"}}).Response
	if res.Message != "" || strings.Contains(res.Context, "ADR-999") || strings.Contains(res.Context, "Register") {
		t.Fatalf("compaction read the retired register: %+v", res)
	}
	if !strings.Contains(res.Context, "Recovery MUST preserve constraints") {
		t.Fatalf("Register error lost the intact invariant: %+v", res)
	}
}

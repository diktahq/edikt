package codexhooks_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"gopkg.in/yaml.v3"
)

// TestVerifiedVersionsMatchEvidence checks the shipped routing decision against
// committed observations only. A successful hook measurement cannot establish
// fresh-context review, even on the same host version.
func TestVerifiedVersionsMatchEvidence(t *testing.T) {
	const root = "../../../.."
	const scene = "test/probes/results/spec031-live-scene2.txt"
	if _, err := os.Stat(root + "/test"); os.IsNotExist(err) {
		t.Skip("standalone public module excludes the repository probe suite")
	}
	data, err := os.ReadFile(root + "/test/probes/results/spec031-assumptions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		ID      string `yaml:"id"`
		Verdict string `yaml:"verdict"`
		Version string `yaml:"codex_version"`
	}
	if err := yaml.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	required := []string{"A15", "A16", "A17", "A18"}
	confirmed := make(map[string]string)
	for _, id := range required {
		count := 0
		for _, row := range rows {
			if row.ID != id {
				continue
			}
			count++
			switch row.Verdict {
			case "confirmed":
				confirmed[id] = row.Version
			case "refuted", "unmeasured":
			default:
				t.Fatalf("%s has unknown verdict %q", id, row.Verdict)
			}
		}
		if count != 1 {
			t.Fatalf("want exactly one %s observation, got %d", id, count)
		}
	}

	check := func(args ...string) {
		t.Helper()
		cmd := exec.Command("bash", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	verified := codexhooks.VerifiedVersions()
	if len(verified) == 0 {
		t.Fatal("empty host version table")
	}
	for version, flags := range verified {
		if !flags.FreshContextConfirmed {
			route, err := codexhooks.ResolveReviewRoute("auto", version, verified, false, "codex", "")
			if err != nil || route != "launcher" {
				t.Fatalf("unverified %s resolved to %q, %v", version, route, err)
			}
			continue
		}
		want := "codex-cli " + version
		for _, id := range required {
			if confirmed[id] != want {
				t.Fatalf("%s lacks confirmation for %s", id, want)
			}
		}
		check("test/test-spec031-assumptions.sh", "--require", strings.Join(required, ","))
		check("test/probes/spec031-live.sh", "--check", scene, "--scene", "2")
		transcript, err := os.ReadFile(root + "/" + scene)
		if err != nil {
			t.Fatal(err)
		}
		// Match metadata only. Quoted output in evidence blocks is untrusted.
		header, _, _ := strings.Cut(strings.ReplaceAll(string(transcript), "\r\n", "\n"), "\n=== ")
		if !strings.Contains("\n"+header+"\n", "\ncodex_version="+want+"\n") {
			t.Fatalf("scene 2 does not attest %s", want)
		}
	}
}

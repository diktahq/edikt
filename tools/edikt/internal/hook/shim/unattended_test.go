package shim

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/hook"
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
)

func TestMissingBinaryUnattended(t *testing.T) {
	hooksDir, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "..", "templates", "hooks"))
	if err != nil {
		t.Fatal(err)
	}
	registry, err := hook.LoadRegistryFile(filepath.Join(hooksDir, "registry.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, row := range registry.Hooks {
		event, hasEvent := row.EventName()
		if !hasEvent || row.Command != "" {
			continue
		}
		checked++
		t.Run(row.Name, func(t *testing.T) {
			banner, err := adapter.AbsenceBanner(row.Name, event)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(banner, "⚠ edikt: launcher not found in any trusted location") {
				t.Fatalf("the attended warning changed: %q", banner)
			}
			for _, value := range []string{"unset", "0", "1", "true"} {
				t.Run(value, func(t *testing.T) {
					project, home, pathDir := t.TempDir(), t.TempDir(), t.TempDir()
					// An empty PATH proves the fourth rung cannot discover edikt.
					// Invoke bash by its resolved path so no interpreter is needed
					// on the shim's PATH. All other rungs are scratch directories.
					cmd := exec.Command(bash, filepath.Join(hooksDir, row.File))
					cmd.Dir = project
					cmd.Env = []string{"HOME=" + home, "PATH=" + pathDir,
						"TMPDIR=" + t.TempDir(), "XDG_CONFIG_HOME=" + t.TempDir(),
						"EDIKT_HOME=" + filepath.Join(home, ".edikt"), "EDIKT_ROOT=" + filepath.Join(home, ".edikt")}
					if value != "unset" {
						cmd.Env = append(cmd.Env, "EDIKT_UNATTENDED="+value)
					}
					var stdout, stderr strings.Builder
					cmd.Stdout, cmd.Stderr = &stdout, &stderr
					if err := cmd.Run(); err != nil {
						t.Fatalf("shim must exit 0: %v, stderr=%q", err, stderr.String())
					}
					want := banner + "\n"
					if value == "1" {
						want = ""
					}
					if stdout.String() != want || stderr.Len() != 0 {
						t.Fatalf("stdout=%q stderr=%q, want stdout=%q and empty stderr", stdout.String(), stderr.String(), want)
					}
					for _, dir := range []string{home, project, pathDir} {
						entries, err := os.ReadDir(dir)
						if err != nil || len(entries) != 0 {
							t.Fatalf("missing-binary shim wrote state in %s: %v, %v", dir, entries, err)
						}
					}
				})
			}
		})
	}
	if checked == 0 {
		t.Fatal("no hook shims checked")
	}
	t.Logf("checked %d hook shims with four switch states", checked)
}

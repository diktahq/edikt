package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func buildSkewBinary(t *testing.T, version string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "edikt")
	c := exec.Command("go", "build", "-ldflags", "-X github.com/diktahq/edikt/tools/edikt/cmd.Version="+version, "-o", bin, ".")
	c.Dir = ".."
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("build release binary: %v\n%s", err, out)
	}
	return bin
}

func TestVersionBinaryPayloadSkew(t *testing.T) {
	binaries := map[string]string{
		"0.9.0":      buildSkewBinary(t, "0.9.0"),
		"0.9.1":      buildSkewBinary(t, "0.9.1"),
		"0.9.2":      buildSkewBinary(t, "0.9.2"),
		"0.9.1-rc.2": buildSkewBinary(t, "0.9.1-rc.2"),
		"dev":        buildBinary(t),
	}
	cases := []struct {
		name, binary, payload, method string
		check, fallback               bool
		code                          int
		stdout, warning               string
	}{
		{"older unknown provenance", "0.9.0", "0.9.1", "unknown", false, false, 0, "0.9.1\n", "edikt binary 0.9.0 is older than active payload 0.9.1"},
		{"older installer", "0.9.0", "0.9.1", "installer", false, false, 0, "0.9.1\n", "upgrade the binary: re-run the installer for v0.9.1"},
		{"older homebrew symlink", "0.9.0", "0.9.1", "homebrew", false, false, 0, "0.9.1\n", "upgrade the binary: brew upgrade edikt"},
		{"newer binary", "0.9.2", "0.9.1", "unknown", false, false, 0, "0.9.1\n", "edikt binary 0.9.2 differs from active payload 0.9.1"},
		{"equal", "0.9.1", "v0.9.1", "unknown", false, false, 0, "0.9.1\n", ""},
		{"dev", "dev", "0.9.1", "unknown", false, false, 0, "0.9.1\n", ""},
		{"VERSION fallback", "0.9.0", "0.9.1", "installer", false, true, 0, "0.9.1\n", "upgrade the binary: re-run the installer for v0.9.1"},
		{"check older", "0.9.0", "0.9.1", "installer", true, false, 10, "edikt binary 0.9.0 is older than active payload 0.9.1\n", "upgrade the binary: re-run the installer for v0.9.1"},
		{"check unknown", "0.9.0", "0.9.1", "unknown", true, false, 10, "edikt binary 0.9.0 is older than active payload 0.9.1\n", "upgrade the binary: brew upgrade edikt for a Homebrew install, otherwise re-run the installer for v0.9.1"},
		{"check homebrew", "0.9.0", "0.9.1", "homebrew", true, false, 10, "edikt binary 0.9.0 is older than active payload 0.9.1\n", "upgrade the binary: brew upgrade edikt"},
		{"check equal", "0.9.1", "0.9.1", "unknown", true, false, 0, "edikt binary 0.9.1 matches active payload 0.9.1\n", ""},
		{"check newer", "0.9.2", "0.9.1", "unknown", true, false, 0, "edikt binary 0.9.2 is newer than active payload 0.9.1\n", ""},
		{"check dev", "dev", "0.9.1", "unknown", true, false, 0, "dev build: binary dev; active payload 0.9.1 (release ordering unmeasured)\n", ""},
		{"check no payload", "0.9.0", "", "unknown", true, false, 0, "no active payload installed; binary 0.9.0\n", ""},
		{"check prerelease ordering", "0.9.1-rc.2", "0.9.1-rc.10", "unknown", true, false, 10, "edikt binary 0.9.1-rc.2 is older than active payload 0.9.1-rc.10\n", "edikt binary 0.9.1-rc.2 is older than active payload 0.9.1-rc.10"},
		{"check incomparable payload", "0.9.0", "dev", "unknown", true, false, 0, "unmeasured release ordering: binary 0.9.0; active payload dev\n", ""},
		{"no payload", "0.9.0", "", "unknown", false, false, 0, "", "no version installed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("EDIKT_ROOT", root)
			t.Setenv("HOME", t.TempDir())
			if c.payload != "" {
				if c.fallback {
					writeFile(t, filepath.Join(root, "current", "VERSION"), c.payload+"\n")
				} else if err := writeLock(root, c.payload, "launcher", lockSourcePublished); err != nil {
					t.Fatal(err)
				}
			}
			bin := binaries[c.binary]
			if c.method != "unknown" {
				dest := filepath.Join(root, "bin", "edikt")
				if c.method == "homebrew" {
					dest = filepath.Join(t.TempDir(), "Cellar", "edikt", c.binary, "bin", "edikt")
				}
				data, err := os.ReadFile(bin)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dest, data, 0o755); err != nil {
					t.Fatal(err)
				}
				bin = dest
				if c.method == "homebrew" {
					bin = filepath.Join(root, "edikt")
					if err := os.Symlink(dest, bin); err != nil {
						t.Fatal(err)
					}
				}
			}
			args := []string{"version"}
			if c.check {
				args = append(args, "--check")
			}
			command := exec.Command(bin, args...)
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			code := 0
			if err := command.Run(); err != nil {
				if ee, ok := err.(*exec.ExitError); ok {
					code = ee.ExitCode()
				} else {
					t.Fatal(err)
				}
			}
			if code != c.code || stdout.String() != c.stdout || c.warning != "" && !strings.Contains(stderr.String(), c.warning) || c.warning == "" && stderr.Len() != 0 {
				t.Errorf("exit=%d stdout=%q stderr=%q; want exit=%d stdout=%q stderr containing %q", code, stdout.String(), stderr.String(), c.code, c.stdout, c.warning)
			}
			if c.warning != "" && strings.Count(stderr.String(), "\n") != 1 {
				t.Errorf("warning must occupy one stderr line: %q", stderr.String())
			}
			if strings.Contains(stderr.String(), "re-run edikt upgrade") || strings.Contains(stderr.String(), "binary first") {
				t.Errorf("version reporting must not advise a pending upgrade: %q", stderr.String())
			}
			if strings.Contains(stderr.String(), "is older than") {
				if !strings.Contains(stderr.String(), "; upgrade the binary:") {
					t.Errorf("version warning must directly name the binary remedy: %q", stderr.String())
				}
				if strings.Contains(stderr.String(), "tap can lag a release by up to a day") != (c.method == "homebrew") {
					t.Errorf("only Homebrew gets the tap-lag sentence: %q", stderr.String())
				}
			}
			// An older binary of unknown provenance names both routes,
			// conditionally; it must not assert one of them as its own.
			if c.method == "unknown" && strings.Contains(stderr.String(), "is older than") &&
				!strings.Contains(stderr.String(), "for a Homebrew install, otherwise re-run the installer") {
				t.Errorf("unknown binary provenance must name both remedies without claiming one: %q", stderr.String())
			}
			command = exec.Command(bin, "version", "--binary")
			stdout.Reset()
			stderr.Reset()
			command.Stdout, command.Stderr = &stdout, &stderr
			if err := command.Run(); err != nil || stdout.String() != c.binary+"\n" || stderr.Len() != 0 {
				t.Errorf("--binary changed: stdout=%q stderr=%q error=%v", stdout.String(), stderr.String(), err)
			}
		})
	}
}

func TestUpgradeSkewBeforeMutation(t *testing.T) {
	releaseBinary := buildSkewBinary(t, "0.9.0")
	for _, installed := range []bool{false, true} {
		name := "before download"
		if installed {
			name = "before activation"
		}
		t.Run(name, func(t *testing.T) {
			root := seedUpgradeProject(t, "0.9.0")
			t.Setenv("EDIKT_INSTALL_REPO", "")
			t.Setenv("EDIKT_RELEASE_TAG", "v0.9.1")
			t.Setenv("EDIKT_INSTALL_SOURCE", filepath.Join(root, "absent-source"))
			target := filepath.Join(root, "versions", "0.9.1")
			if installed {
				writeFile(t, filepath.Join(target, "VERSION"), "0.9.1\n")
			}
			c := exec.Command(releaseBinary, "upgrade", "--yes")
			var stdout, stderr bytes.Buffer
			c.Stdout, c.Stderr = &stdout, &stderr
			err := c.Run()
			ee, ok := err.(*exec.ExitError)
			if !ok || ee.ExitCode() != 1 || !strings.Contains(stderr.String(), "edikt binary 0.9.0 is older than target release 0.9.1") {
				t.Fatalf("want binary refusal with exit 1; error=%v stdout=%q stderr=%q", err, stdout.String(), stderr.String())
			}
			if stdout.Len() != 0 || strings.Contains(stderr.String(), "installing") || strings.Contains(stderr.String(), "skipping fetch") {
				t.Errorf("refusal reached payload handling: stdout=%q stderr=%q", stdout.String(), stderr.String())
			}
			lf, err := readLock(root)
			if err != nil || lf.Active != "0.9.0" {
				t.Errorf("active payload changed: %+v, %v", lf, err)
			}
			if _, err := os.Lstat(filepath.Join(root, "current")); !os.IsNotExist(err) {
				t.Errorf("activation reached despite refusal: %v", err)
			}
			if !installed {
				if _, err := os.Stat(target); !os.IsNotExist(err) {
					t.Errorf("payload staging reached despite refusal: %v", err)
				}
			}
		})
	}
}

func TestUpgradeBinaryPayloadSkew(t *testing.T) {
	cases := []struct {
		name, binary, current, target string
		refuse                        bool
	}{
		{"older binary", "0.9.0", "0.9.0", "0.9.1", true},
		{"payload already current", "0.9.0", "0.9.1", "0.9.1", false},
		{"prerelease binary", "0.9.1-rc.2", "0.9.0", "0.9.1-rc.10", true},
		{"matching binary", "0.9.1", "0.9.0", "0.9.1", false},
		{"newer binary", "0.9.2", "0.9.0", "0.9.1", false},
		{"dev binary", "dev", "0.9.0", "0.9.1", false},
		{"unversioned binary", "unversioned-build (source)", "0.9.0", "0.9.1", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := seedUpgradeProject(t, c.current)
			t.Setenv("EDIKT_INSTALL_REPO", "")
			t.Setenv("EDIKT_RELEASE_TAG", "v"+c.target)
			prevVersion, prevYes, prevDry := Version, upgradeYes, upgradeDryRun
			Version, upgradeYes, upgradeDryRun = c.binary, true, true
			t.Cleanup(func() { Version, upgradeYes, upgradeDryRun = prevVersion, prevYes, prevDry })
			err := upgradeCmd.RunE(upgradeCmd, nil)
			if c.refuse {
				want := "edikt binary " + c.binary + " is older than target release " + c.target
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("want binary-too-old refusal %q; got %v", want, err)
				}
			} else if err != nil {
				t.Errorf("binary should be allowed: %v", err)
			}
			lf, err := readLock(root)
			if err != nil || lf.Active != c.current {
				t.Errorf("active payload changed: %+v, %v", lf, err)
			}
			if _, err := os.Stat(filepath.Join(root, "versions", c.target)); !os.IsNotExist(err) {
				t.Errorf("download unexpectedly reached: %v", err)
			}
		})
	}
}

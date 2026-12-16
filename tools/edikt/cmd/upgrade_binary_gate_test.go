package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpgradeBinaryGate(t *testing.T) {
	cases := []struct {
		binary, target, method string
		want                   upgradeRefusal
		remedy                 string
	}{
		{"0.9.0", "0.9.1", "homebrew", refusalBinaryTooOld, "brew upgrade edikt"},
		{"0.9.0", "0.9.1", "installer", refusalBinaryTooOld, "re-run the installer for v0.9.1"},
		{"0.9.0", "0.9.1", "", refusalBinaryTooOld, ""},
		{"v0.9.1", "0.9.1", "", refusalNone, ""},
		{"0.9.2", "0.9.1", "", refusalNone, ""},
		{"0.9.1-rc.2", "0.9.1-rc.10", "", refusalBinaryTooOld, ""},
		{"dev", "0.9.1", "", refusalNone, ""},
		{"unversioned-build (source)", "0.9.1", "", refusalNone, ""},
		{"", "0.9.1", "", refusalNone, ""},
		{"0.9.0", "dev", "", refusalNone, ""},
	}
	for _, c := range cases {
		t.Run(c.binary+"/"+c.target+"/"+c.method, func(t *testing.T) {
			reason, msg := upgradeBinaryGate(c.binary, c.target, c.method)
			if reason != c.want {
				t.Fatalf("reason=%q, want %q: %s", reason, c.want, msg)
			}
			if reason == refusalNone {
				if msg != "" {
					t.Errorf("allowed binary has refusal message %q", msg)
				}
				return
			}
			for _, want := range []string{c.binary, c.target, c.remedy} {
				if !strings.Contains(msg, want) {
					t.Errorf("refusal missing %q: %s", want, msg)
				}
			}
			if !strings.Contains(msg, "; upgrade the binary (") || !strings.Contains(msg, "), then re-run edikt upgrade") || strings.Contains(msg, "binary first") {
				t.Errorf("every refusal must give the binary remedy followed by the upgrade retry: %s", msg)
			}
			if strings.Contains(msg, "tap can lag a release by up to a day") != (c.method == "homebrew") {
				t.Errorf("only Homebrew refusals should mention tap lag: %s", msg)
			}
			// Unknown provenance names both routes, conditionally. It must not
			// assert one of them as this binary's.
			if c.method == "" && !(strings.Contains(msg, "for a Homebrew install, otherwise") && strings.Contains(msg, "installer")) {
				t.Errorf("unknown provenance must name both remedies without claiming one: %s", msg)
			}
		})
	}
	for _, other := range []upgradeRefusal{refusalNone, refusalDevLinked, refusalNotComparable, refusalUpToDate, refusalCrossMajor, refusalMinorSkip, refusalLocalPayload} {
		if refusalBinaryTooOld == other {
			t.Errorf("binary refusal collides with %q", other)
		}
	}
}

// An install method that cannot be determined still gets a remedy: the
// message names both, never neither.
func TestOlderBinaryMessage_UnknownMethodNamesBothRemedies(t *testing.T) {
	msg := olderBinaryMessage("0.9.0", "0.9.1", "active payload", "")
	for _, want := range []string{"upgrade the binary:", "brew upgrade edikt", "re-run the installer for v0.9.1"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q: %s", want, msg)
		}
	}
}

func TestUpgradeReleaseBinaryDecisions(t *testing.T) {
	binary := buildSkewBinary(t, "0.9.0")
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, current, method string
		want                  []string
	}{
		{"already current", "0.9.1", "", []string{"already up to date (v0.9.1)"}},
		{"installer refusal", "0.9.0", "installer", []string{"edikt binary 0.9.0", "target release 0.9.1", "curl -fsSL https://github.com/diktahq/edikt/releases/download/v0.9.1/install.sh | bash"}},
		{"homebrew refusal", "0.9.0", "homebrew", []string{"edikt binary 0.9.0", "target release 0.9.1", "brew upgrade edikt", "tap can lag a release by up to a day", "0.9.1"}},
		{"unknown method refusal", "0.9.0", "unknown", []string{"edikt binary 0.9.0", "target release 0.9.1", "brew upgrade edikt for a Homebrew install, otherwise re-run the installer for v0.9.1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := seedUpgradeProject(t, tc.current)
			t.Setenv("EDIKT_INSTALL_REPO", "")
			t.Setenv("EDIKT_RELEASE_TAG", "v0.9.1")
			t.Setenv("EDIKT_INSTALL_SOURCE", filepath.Join(root, "must-not-be-used"))
			bin := binary
			if tc.method == "installer" || tc.method == "homebrew" {
				dest := filepath.Join(root, "bin", "edikt")
				if tc.method == "homebrew" {
					dest = filepath.Join(root, "Cellar", "edikt", "0.9.0", "bin", "edikt")
				}
				if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dest, data, 0o755); err != nil {
					t.Fatal(err)
				}
				bin = filepath.Join(root, "edikt")
				if err := os.Symlink(dest, bin); err != nil {
					t.Fatal(err)
				}
			}
			command := exec.Command(bin, "upgrade", "--yes")
			command.Dir = t.TempDir()
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()
			if tc.method == "" {
				if err != nil {
					t.Errorf("already-current payload must succeed: %v", err)
				}
			} else if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
				t.Errorf("expected refusal exit 1, got %v", err)
			}
			for _, want := range tc.want {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("missing %q in stderr %q", want, stderr.String())
				}
			}
			if tc.method != "" {
				if !strings.Contains(stderr.String(), "; upgrade the binary (") || !strings.Contains(stderr.String(), "), then re-run edikt upgrade") || strings.Contains(stderr.String(), "binary first") {
					t.Errorf("refusal must give an ordered binary remedy and upgrade retry: %q", stderr.String())
				}
				if strings.Contains(stderr.String(), "tap can lag a release by up to a day") != (tc.method == "homebrew") {
					t.Errorf("only Homebrew gets the tap-lag sentence: %q", stderr.String())
				}
			}
			if stdout.Len() != 0 {
				t.Errorf("payload handling reached: stdout=%q stderr=%q", stdout.String(), stderr.String())
			}
			lf, err := readLock(root)
			if err != nil || lf.Active != tc.current {
				t.Errorf("active payload changed: %+v, %v", lf, err)
			}
			if _, err := os.Stat(filepath.Join(root, "versions")); !os.IsNotExist(err) {
				t.Errorf("payload staging reached: %v", err)
			}
		})
	}
}

func TestBinaryRemedyUsesPinnedInstaller(t *testing.T) {
	t.Setenv("EDIKT_INSTALL_REPO", "")
	if reason, got := upgradeVersionGate("0.9.1", "1.0.0"); reason != refusalCrossMajor || !strings.Contains(got, "releases/download/v1.0.0/install.sh | bash -s -- --ref v1.0.0") {
		t.Errorf("wrong cross-major decision or remedy: %s (%s)", got, reason)
	}
	if got := binaryUpgradeRemedy("1.0.0", "installer"); !strings.Contains(got, "releases/download/v1.0.0/install.sh | bash -s -- --ref v1.0.0") {
		t.Errorf("wrong installer or payload: %s", got)
	}
	if got := binaryUpgradeRemedy("1.0.0+invalid value", "installer"); strings.Contains(got, "curl") {
		t.Errorf("invalid tag in installer command: %s", got)
	}
	t.Setenv("EDIKT_INSTALL_REPO", "invalid repo")
	if reason, got := upgradeVersionGate("0.9.1", "1.0.0"); reason != refusalNotComparable || strings.Contains(got, "curl") {
		t.Errorf("invalid repository in cross-major decision: %s (%s)", got, reason)
	}
	if got := binaryUpgradeRemedy("1.0.0", "installer"); strings.Contains(got, "curl") {
		t.Errorf("invalid repository in installer command: %s", got)
	}
}

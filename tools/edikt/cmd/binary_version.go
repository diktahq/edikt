package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/diktahq/edikt/tools/edikt/internal/release"
)

// runningBinaryInstallMethod reads the executable's location, not payload
// provenance: lock.yaml's installed_via/source describe payload activation.
func runningBinaryInstallMethod(ediktRoot string) string {
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return ""
	}
	return binaryInstallMethod(ediktRoot, executable)
}

func binaryInstallMethod(ediktRoot, executable string) string {
	// Homebrew's resolved formula path is Cellar/edikt/<version>/bin/edikt.
	binDir := filepath.Dir(executable)
	versionDir := filepath.Dir(binDir)
	formulaDir := filepath.Dir(versionDir)
	if filepath.Base(executable) == "edikt" && filepath.Base(binDir) == "bin" &&
		filepath.Base(formulaDir) == "edikt" && filepath.Base(filepath.Dir(formulaDir)) == "Cellar" {
		return "homebrew"
	}
	if ediktRoot != "" {
		root, err := filepath.EvalSymlinks(ediktRoot)
		if err == nil && executable == filepath.Join(root, "bin", "edikt") {
			return "installer"
		}
	}
	return ""
}

const homebrewTapLagMessage = "; the Homebrew tap can lag a release by up to a day"

// Version ordering ignores build metadata. Validate the entire tag separately
// before printing an installer command, including on the version-only path.
var installerTarget = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

// pinnedInstallerCommand keeps the script and the payload on the same tag,
// even if a newer release appears before the user runs the command.
func pinnedInstallerCommand(target string) string {
	if !installerTarget.MatchString(target) || !release.ValidateRepo(installRepo()) {
		return ""
	}
	version := normalizeTag(target)
	return fmt.Sprintf("curl -fsSL %s/v%s/install.sh | bash -s -- --ref v%s", releaseBase(), version, version)
}

// binaryUpgradeRemedy is shared by version reporting and upgrade refusal.
func binaryUpgradeRemedy(target, method string) string {
	if method == "homebrew" {
		return "brew upgrade edikt"
	}
	command := pinnedInstallerCommand(target)
	if command == "" {
		return "verify the release tag and repository before reinstalling edikt"
	}
	remedy := fmt.Sprintf("re-run the installer for v%s (run: %s)", normalizeTag(target), command)
	if method != "installer" {
		remedy = "brew upgrade edikt for a Homebrew install, otherwise " + remedy
	}
	return remedy
}

func olderBinaryMessage(binary, target, subject, method string) string {
	msg := fmt.Sprintf("edikt binary %s is older than %s %s; upgrade the binary: %s", binary, subject, target, binaryUpgradeRemedy(target, method))
	if method == "homebrew" {
		msg += homebrewTapLagMessage
	}
	return msg
}

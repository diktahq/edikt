package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/review"
	"gopkg.in/yaml.v3"
)

// Committed probe evidence confirms the conditional 0.166.0 observation.
// Keep this in the binary: user projects do not carry edikt's probe results.
// TestDoctorWorktreeEvidenceMatchesProbe checks it against the source evidence.
var doctorWorktreeEvidenceConfirmed = true

// Hook-specific checkout observations are called only with hooks enabled.
// The review-route observation remains independent. Neither writes state.
func runCodexCheckoutCheck(root string, out io.Writer) int {
	if !doctorAbsolutePath.MatchString(root) {
		fmt.Fprintln(out, "  Codex checkout: unverified (invalid root)")
		return 1
	}
	data, err := os.ReadFile(filepath.Join(root, ".edikt/config.yaml"))
	if os.IsNotExist(err) {
		return 0
	}
	var cfg struct {
		Platforms []string `yaml:"platforms"`
	}
	if err != nil || yaml.Unmarshal(data, &cfg) != nil {
		fmt.Fprintln(out, "  Codex checkout: unverified (configuration unreadable)")
		return 1
	}
	if !slices.Contains(cfg.Platforms, adapter.CodexHost) {
		return 0
	}
	warnings := 0
	checkout, main, linked, err := doctorCheckoutRoots(root)
	if err != nil {
		fmt.Fprintln(out, "  Codex checkout: unverified (Git checkout identity unavailable)")
		warnings++
	} else if linked {
		fmt.Fprintf(out, "  Codex checkout: linked worktree %s; main checkout %s\n", checkout, main)
		confirmed := doctorWorktreeEvidenceConfirmed
		if confirmed {
			fmt.Fprintf(out, "    as observed in Codex 0.166.0, hooks are read from the main checkout %s, only when this worktree carries .codex/hooks.json\n", main)
		} else {
			fmt.Fprintln(out, "    worktree hook source: unverified; the main-checkout observation in Codex 0.166.0 is not confirmed by the recorded evidence")
			warnings++
		}
		if info, err := os.Stat(filepath.Join(checkout, codexhooks.HooksPath)); err != nil || !info.Mode().IsRegular() {
			if confirmed {
				fmt.Fprintln(out, "    .codex/hooks.json absent or unreadable here; no hooks loaded from main were observed when this file is absent")
			} else {
				fmt.Fprintln(out, "    .codex/hooks.json absent or unreadable here; hook loading is unverified")
			}
		}
		fmt.Fprintln(out, "    folder trust applies to the repository root; hooks need review (Codex 0.166.0 observations); separate-clone behaviour: unmeasured")
	} else {
		fmt.Fprintf(out, "  Codex checkout: not a linked worktree (%s)\n", checkout)
	}
	if checkout != "" {
		label := "this checkout"
		if linked {
			label = "this worktree"
		}
		warnings += reportDoctorCheckoutSources(label, checkout, out)
	}
	// The route query has no observation of the installed host version;
	// a historical SessionStart version does not measure the current install.
	warnings += reportDoctorReviewRoute(root, codexhooks.ReviewContext{
		RunningHarness: adapter.CodexHost, Unattended: review.InCI(),
	}, out)
	return warnings
}

func reportDoctorCheckoutSources(label, root string, out io.Writer) int {
	fmt.Fprintf(out, "    %s supplies both the delivery map and integrity record: %s\n", label, root)
	fmt.Fprintf(out, "      delivery map: %s\n", filepath.Join(root, adapter.HostDir, "rules/governance/delivery-map.yaml"))
	path, err := codexhooks.IntegrityPath(root)
	if err != nil {
		fmt.Fprintln(out, "      integrity record: unverified (state-file key unavailable)")
		return 1
	}
	fmt.Fprintf(out, "      integrity record: %s\n", path)
	return 0
}

func reportDoctorReviewRoute(root string, observed codexhooks.ReviewContext, out io.Writer) int {
	cfg, err := govrun.LoadConfig(root)
	if err != nil {
		fmt.Fprintln(out, "  Codex review route: unverified (configuration unreadable)")
		return 1
	}
	route, err := cfg.ResolveCodexReviewRoute(observed)
	if err != nil {
		fmt.Fprintln(out, "  Codex review route: unverified (configuration invalid)")
		return 1
	}
	version, fresh := observed.InstalledCodexVersion, "unverified"
	if version == "" {
		version = "unknown (installed version not measured)"
	}
	if codexhooks.VerifiedVersions()[observed.InstalledCodexVersion].FreshContextConfirmed {
		fresh = "verified"
	}
	fmt.Fprintf(out, "  Codex review route: %s; Codex version: %s; fresh-context: %s\n", route, version, fresh)
	if route == "subagent" {
		fmt.Fprintln(out, "    reviewer inherits the session's harness, model, sandbox and permissions; freshness requires fork_turns=none")
	}
	return 0
}

// Git supplies the topology, including main checkouts with a separate Git
// directory. Never infer the main root by stripping a presumed /.git suffix.
func doctorCheckoutRoots(root string) (string, string, bool, error) {
	read := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = root
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(entry, "GIT_") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		data, err := cmd.Output()
		return strings.TrimSuffix(string(data), "\n"), err
	}
	data, err := read("rev-parse", "--path-format=absolute", "--show-toplevel", "--absolute-git-dir", "--git-common-dir")
	parts := strings.Split(data, "\n")
	if err != nil || len(parts) != 3 {
		return "", "", false, fmt.Errorf("Git identity unavailable")
	}
	for i, part := range parts {
		if !doctorAbsolutePath.MatchString(part) {
			return "", "", false, fmt.Errorf("invalid Git path")
		}
		parts[i], err = filepath.EvalSymlinks(part)
		if err != nil {
			return "", "", false, err
		}
	}
	if parts[1] == parts[2] {
		return parts[0], parts[0], false, nil
	}
	listing, err := read("worktree", "list", "--porcelain", "-z")
	if err != nil {
		return "", "", false, err
	}
	main, registered := "", false
	for _, field := range strings.Split(listing, "\x00") {
		if path, ok := strings.CutPrefix(field, "worktree "); ok {
			if !doctorAbsolutePath.MatchString(path) {
				return "", "", false, fmt.Errorf("invalid worktree path")
			}
			path, err = filepath.EvalSymlinks(path)
			if err != nil {
				return "", "", false, err
			}
			if main == "" {
				main = path
			}
			registered = registered || path == parts[0]
		}
	}
	if main == "" || !registered {
		return "", "", false, fmt.Errorf("worktree registration unavailable")
	}
	return parts[0], main, true, nil
}

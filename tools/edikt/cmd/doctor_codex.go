package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
)

// runCodexChecks only reads project outputs. In particular, do not invoke
// compile --check here: compile acquires a lock and can create state files.
func runCodexChecks(root string, out io.Writer) int {
	enabled, drifts, err := govrun.CompareCodexOutputs(root)
	if !enabled {
		return 0
	}
	warnings := 0
	if _, statErr := os.Lstat(filepath.Join(root, "AGENTS.override.md")); statErr == nil {
		note := "Codex reads AGENTS.override.md instead of AGENTS.md at the root, so the edikt block is not loaded"
		if _, ignored := gitRead(root, "check-ignore", "-q", "--", "AGENTS.override.md"); ignored {
			note += "; it is git-ignored, and the Codex desktop app copies it into every managed worktree it creates"
		}
		fmt.Fprintf(out, "  WARN: %s\n", note)
		warnings++
	}
	if _, repo := gitRead(root, "rev-parse", "--show-toplevel"); repo {
		_, ignored := gitRead(root, "check-ignore", "-q", "--", "AGENTS.md")
		_, tracked := gitRead(root, "ls-files", "--error-unmatch", "--", "AGENTS.md")
		if ignored || !tracked {
			state := "untracked"
			if ignored {
				state = "git-ignored"
			}
			fmt.Fprintf(out, "  WARN: AGENTS.md is %s; new worktrees hold tracked files only, so lanes lose the block; commit AGENTS.md and .agents/\n", state)
			warnings++
		}
	}
	if err != nil {
		fmt.Fprintf(out, "  WARN: Codex outputs could not be checked: %v; run edikt gov compile\n", err)
		return warnings + 1
	}
	if len(drifts) > 0 {
		names := make([]string, 0, len(drifts))
		for _, drift := range drifts {
			detail := strings.Join(drift.Details, "; ")
			names = append(names, fmt.Sprintf("%s (%s)", drift.Path, detail))
		}
		shown := names
		if len(shown) > 8 {
			shown = append(append([]string{}, shown[:8]...), fmt.Sprintf("... and %d more", len(names)-8))
		}
		fmt.Fprintf(out, "  WARN: Codex outputs stale or edited: %s; run edikt gov compile\n", strings.Join(shown, ", "))
		warnings++
	}
	return warnings
}

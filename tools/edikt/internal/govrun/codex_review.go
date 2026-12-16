package govrun

import (
	"path/filepath"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
)

func compileReviewRoute(cfg ediktConfig, enabled bool) (string, error) {
	// Compile targets Codex regardless of the invoking harness, TTY or CI.
	// There is no installed-version observation here, so auto stays launcher;
	// explicit subagent config generates the definition in every environment.
	// Attendance and harness overrides belong to review-time resolution only.
	route, err := cfg.ResolveCodexReviewRoute(codexhooks.ReviewContext{RunningHarness: "codex"})
	if err != nil {
		return "", err
	}
	if !enabled {
		return "launcher", nil
	}
	return route, nil
}

func compareReviewerAgent(root, route string) ([]phaseb.FreshnessDrift, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	drift, err := codexhooks.CheckReviewerAgent(root, route)
	if err != nil || !drift {
		return nil, err
	}
	return []phaseb.FreshnessDrift{{Path: codexhooks.ReviewerAgentPath, Kind: "content", Details: []string{"reviewer definition needs reconciliation for route " + route}}}, nil
}

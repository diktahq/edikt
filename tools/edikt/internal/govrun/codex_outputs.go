package govrun

import (
	"path/filepath"

	"github.com/diktahq/edikt/tools/edikt/internal/agentsmd"
	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

var codexSkills = agentsmd.Skills

// CompareCodexOutputs uses compile's validated config, selected core and output
// comparison without acquiring a compile lock or creating any state files.
// The enabled result lets diagnostics stay silent outside Codex projects.
func CompareCodexOutputs(root string) (enabled bool, drifts []phaseb.FreshnessDrift, err error) {
	cfg, err := loadConfig(root)
	if err != nil {
		return false, nil, err
	}
	enabled, cap, hooksEnabled, err := cfg.validateCodexConfig()
	if err != nil {
		return false, nil, err
	}
	route, err := compileReviewRoute(cfg, enabled)
	if err != nil {
		return enabled, nil, err
	}
	reviewerDrifts, err := compareReviewerAgent(root, route)
	if err != nil {
		return enabled, nil, err
	}
	hooksDrifts, err := compareCodexHooks(root, enabled && hooksEnabled)
	hooksDrifts = append(hooksDrifts, reviewerDrifts...)
	if err != nil || !enabled {
		return enabled, hooksDrifts, err
	}
	pairs, err := sidecar.Discover(root, []string{cfg.Paths.Decisions, cfg.Paths.Invariants, cfg.Paths.Guidelines})
	if err != nil {
		return true, nil, err
	}
	skills, err := codexSkills()
	if err != nil {
		return true, nil, err
	}
	core, err := codexCore(pairs)
	if err != nil {
		return true, nil, err
	}
	drifts, err = agentsmd.Compare(root, core, cap, true, skills, hooksEnabled)
	return true, append(drifts, hooksDrifts...), err
}

func codexCore(pairs []sidecar.Pair) (phaseb.AmbientCore, error) {
	active := make([]sidecar.Pair, 0, len(pairs))
	for _, p := range pairs {
		if p.Skip {
			continue
		}
		if excluded, _ := statusExcluded(p); excluded {
			continue
		}
		active = append(active, p)
	}
	return phaseb.CollectAmbientCore(active), nil
}

// A disabled registration can still need owned-file removal. The enabled result
// of CompareCodexOutputs continues to keep diagnostics silent in other projects.
func compareCodexHooks(root string, enabled bool) ([]phaseb.FreshnessDrift, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	drift, err := codexhooks.Check(root, enabled)
	if err != nil || !drift {
		return nil, err
	}
	detail := "hooks registration or ownership marker needs reconciliation"
	if !enabled {
		detail = "owned hooks registration or marker needs removal"
	}
	return []phaseb.FreshnessDrift{{Path: codexhooks.HooksPath, Kind: "content", Details: []string{detail}}}, nil
}

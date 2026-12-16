package codexhooks

import "fmt"

// ValidateReviewRoute accepts only the three configured route literals.
func ValidateReviewRoute(route string) error {
	switch route {
	case "auto", "subagent", "launcher":
		return nil
	default:
		return fmt.Errorf("codex.review.route: rejected value %q (want auto, subagent or launcher)", route)
	}
}

// ResolveReviewRoute uses only supplied observations. Empty config defaults to
// auto. The caller folds CI into unattended; unknown harness/version evidence
// never enables auto. Explicit subagent selection does not assert freshness.
// configuredHarness is a parameter, not a read of the reserved config key.
func ResolveReviewRoute(route, installedCodexVersion string, verified map[string]VerifiedVersion, unattended bool, runningHarness, configuredHarness string) (string, error) {
	if route == "" {
		route = "auto"
	}
	if err := ValidateReviewRoute(route); err != nil {
		return "", err
	}
	if unattended || runningHarness != "codex" || (configuredHarness != "" && configuredHarness != runningHarness) {
		return "launcher", nil
	}
	if route == "launcher" || route == "subagent" {
		return route, nil
	}
	if installedCodexVersion != "" && verified[installedCodexVersion].FreshContextConfirmed {
		return "subagent", nil
	}
	return "launcher", nil
}

// ReviewContext contains observations supplied by the invoking host. Its zero
// value has no harness or version evidence and therefore selects the launcher.
// Unattended includes CI; callers must not infer attendance from the route.
type ReviewContext struct {
	InstalledCodexVersion string
	Unattended            bool
	RunningHarness        string
	ConfiguredHarness     string
}

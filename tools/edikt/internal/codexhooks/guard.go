package codexhooks

import (
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/protectedset"
)

// GuardReason is closed over fixed machine-readable reasons. Payload and
// persisted text never become the reason or an executable instruction.
type GuardReason uint8

const (
	GuardAllowed GuardReason = iota
	GuardProtectedPath
	GuardMalformedPatch
	GuardInvalidTarget
	GuardStateUnavailable
)

func (r GuardReason) String() string {
	switch r {
	case GuardAllowed:
		return "allowed"
	case GuardProtectedPath:
		return "protected-path"
	case GuardMalformedPatch:
		return "malformed-patch"
	case GuardInvalidTarget:
		return "invalid-target"
	default:
		return "guard-state-unavailable"
	}
}

// GuardResult travels to the dispatcher's existing single journal record.
type GuardResult struct {
	Reason     GuardReason
	Path       string
	DenyCount  int
	ReportOnly bool
}

func ProtectedSet() *protectedset.Definition { return protectedset.Default }

func (r GuardResult) Denied() bool {
	return r.Reason != GuardAllowed && r.Reason != GuardStateUnavailable && !r.ReportOnly
}

func (r GuardResult) Response() adapter.Response {
	if !r.Denied() {
		return adapter.Response{}
	}
	reason := "edikt: " + r.Reason.String()
	if r.Path != "" {
		reason += ": " + r.Path
	}
	return adapter.Response{Decision: adapter.DecisionDeny, Reason: reason}
}

func (r GuardResult) Detail() string {
	if r.ReportOnly {
		return "guard-report-only: " + r.Reason.String()
	}
	return "guard: " + r.Reason.String()
}

// Guard never reads a shell command. Edit and Write are matcher aliases for
// the measured patch route; they do not introduce a separate path contract.
func Guard(root string, p adapter.Payload) GuardResult {
	if p.ToolName != "apply_patch" && p.ToolName != "Edit" && p.ToolName != "Write" {
		return GuardResult{}
	}
	targets, envelope, err := ExtractPatchTargets(p.Command)
	if !envelope {
		return GuardResult{}
	}
	result := GuardResult{}
	if err != nil {
		result.Reason = GuardMalformedPatch
	} else {
		checker := protectedset.NewChecker(root)
		for _, target := range targets {
			match, err := checker.Check(target)
			if err != nil {
				result.Reason = GuardInvalidTarget
				break
			}
			if match.Protected {
				result.Reason, result.Path = GuardProtectedPath, match.Path
				break
			}
		}
	}
	if result.Reason == GuardAllowed {
		return result
	}
	count, reportOnly, err := countGuardDeny(root, p.SessionID)
	if err != nil {
		return GuardResult{Reason: GuardStateUnavailable}
	}
	result.DenyCount, result.ReportOnly = count, reportOnly
	return result
}

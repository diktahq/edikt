package codexhooks

import "github.com/diktahq/edikt/tools/edikt/internal/hookmatch"

type DoctorState uint8

const (
	DoctorOff DoctorState = iota
	DoctorUnverified
	DoctorDegraded
	DoctorEnforced
)

func (s DoctorState) String() string {
	switch s {
	case DoctorOff:
		return "OFF"
	case DoctorUnverified:
		return "UNVERIFIED"
	case DoctorEnforced:
		return "ENFORCED"
	default:
		return "DEGRADED"
	}
}

// DoctorReason is closed: diagnostic output never replays journal detail.
type DoctorReason uint8

const (
	DoctorOK DoctorReason = iota
	DoctorHooksStale
	DoctorProtectedChanged
	DoctorIntegrityMissing
	DoctorBinaryMissing
	DoctorBinaryUnsafe
	DoctorReceiptMissing
	DoctorReceiptMismatch
	DoctorVersionMismatch
	DoctorTrustMissing
	DoctorCodexUnknown
	DoctorCodexOutsideRange
	DoctorJournalUnreadable
	DoctorJournalInvalid
	DoctorHookFailed
	DoctorGuardReportOnly
	DoctorInternalError
)

func (r DoctorReason) String() string {
	labels := [...]string{"", "hooks-file-stale", "protected-file-changed", "integrity-record-missing", "binary-absent", "binary-path-unsafe", "install-receipt-missing", "binary-receipt-mismatch", "version-mismatch", "trust-entries-missing", "codex-version-unknown", "codex-version-outside-verified-range", "journal-unreadable", "journal-invalid", "hook-failed", "guard-report-only", "internal-error"}
	if int(r) >= len(labels) {
		return "internal-error"
	}
	return labels[r]
}

type JournalEvidence struct {
	CodexVersion string
	Found        bool
	Count        int
	SessionStart bool
	PreToolUse   bool
	Failure      DoctorReason
	LastFailure  DoctorReason
}

type DoctorChecks struct {
	Enabled        bool
	RegistrationOK bool
	Integrity      hookmatch.SessionOutcome
	ChangedPaths   []string
	BinaryReason   DoctorReason
	VersionMatches bool
	TrustPresent   bool
	CodexVersion   string
	Journal        JournalEvidence
}

type DoctorReport struct {
	State  DoctorState
	Reason DoctorReason
	Paths  []string
}

// EvaluateDoctor is a pure decision over observations. Its zero input is OFF;
// an enabled zero input fails closed. A status line is never an input.
func EvaluateDoctor(c DoctorChecks) DoctorReport {
	if !c.Enabled {
		return DoctorReport{State: DoctorOff}
	}
	fail := func(reason DoctorReason) DoctorReport {
		if reason > DoctorInternalError {
			reason = DoctorInternalError
		}
		return DoctorReport{State: DoctorDegraded, Reason: reason}
	}
	switch c.Integrity {
	case hookmatch.SessionRan:
	case hookmatch.SessionProtectedFileChanged:
		if len(c.ChangedPaths) == 0 {
			return fail(DoctorInternalError)
		}
		for _, path := range c.ChangedPaths {
			if !validRelative(path) {
				return fail(DoctorInternalError)
			}
		}
		return DoctorReport{State: DoctorDegraded, Reason: DoctorProtectedChanged, Paths: append([]string(nil), c.ChangedPaths...)}
	case hookmatch.SessionIntegrityRecordMissing:
		return fail(DoctorIntegrityMissing)
	default:
		return fail(DoctorInternalError)
	}
	if !c.RegistrationOK {
		return fail(DoctorHooksStale)
	}
	if c.BinaryReason != DoctorOK {
		return fail(c.BinaryReason)
	}
	if !c.VersionMatches {
		return fail(DoctorVersionMismatch)
	}
	if !c.TrustPresent {
		return fail(DoctorTrustMissing)
	}
	if c.CodexVersion == "" {
		return fail(DoctorCodexUnknown)
	}
	if !VerifiedVersions()[c.CodexVersion].HooksMeasured {
		return fail(DoctorCodexOutsideRange)
	}
	if c.Journal.Failure != DoctorOK {
		return fail(c.Journal.Failure)
	}
	if !c.Journal.Found || c.Journal.Count < 2 || !c.Journal.SessionStart || !c.Journal.PreToolUse {
		return DoctorReport{State: DoctorUnverified}
	}
	return DoctorReport{State: DoctorEnforced}
}

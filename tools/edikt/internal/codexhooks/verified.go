package codexhooks

// VerifiedVersion records measured capabilities for one exact host version.
// Hook measurements alone do not establish fresh-context review behaviour.
type VerifiedVersion struct {
	HooksMeasured         bool
	FreshContextConfirmed bool
}

// VerifiedVersions returns an independent snapshot of the committed evidence.
// Fresh-context confirmation remains absent until the complete review flow is
// measured; the captured hook observations cover only this exact version.
func VerifiedVersions() map[string]VerifiedVersion {
	return map[string]VerifiedVersion{
		"0.166.0": {HooksMeasured: true, FreshContextConfirmed: false},
	}
}

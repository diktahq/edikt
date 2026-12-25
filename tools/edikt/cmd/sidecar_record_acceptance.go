package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

var recordAcceptancePath string

var recordAcceptanceCmd = &cobra.Command{
	Use:   "record-acceptance",
	Short: "Tell compile that accepting an ADR changed only its status",
	Long: `Updates body_digest in an ADR's sidecar after its status went from proposed
to accepted, so compile does not report the ADR as changed since extraction.

It first undoes the acceptance in memory and compares the result with the text
the rules were extracted from. If anything besides the status differs, it
refuses and leaves the sidecar as it is. The ADR itself is never written.

Exit codes:
  0 — recorded, or already up to date
  1 — refused: not accepted, no recorded text to compare with, or more than
      the status changed
  2 — the ADR or its sidecar is missing`,
	Args: cobra.NoArgs,
	RunE: runRecordAcceptance,
}

func init() {
	recordAcceptanceCmd.Flags().StringVar(&recordAcceptancePath, "path", "", "path to the ADR's .md or its .edikt.yaml sidecar (required)")
	_ = recordAcceptanceCmd.MarkFlagRequired("path")
	sidecarCmd.AddCommand(recordAcceptanceCmd)
}

func runRecordAcceptance(cmd *cobra.Command, args []string) error {
	sidecarPath, err := resolveSidecarPath(recordAcceptancePath)
	if err != nil {
		return &exitCodeError{code: 1, msg: fmt.Sprintf("error: --path: %v", err)}
	}
	parentPath := strings.TrimSuffix(sidecarPath, ".edikt.yaml") + ".md"
	for _, path := range []string{parentPath, sidecarPath} {
		info, statErr := os.Lstat(path)
		if statErr != nil {
			return &exitCodeError{code: 2, msg: fmt.Sprintf("error: not found: %s", path)}
		}
		if !info.Mode().IsRegular() {
			return &exitCodeError{code: 1, msg: fmt.Sprintf("error: not a regular file: %s", path)}
		}
	}

	outcome, err := sidecar.RecordAcceptance(sidecarPath, parentPath)
	if err != nil {
		return &exitCodeError{code: 1, msg: fmt.Sprintf("error: %v", err)}
	}
	refused := ""
	switch outcome {
	case sidecar.AcceptanceRecorded:
		fmt.Fprintf(cmd.OutOrStdout(), "ok: recorded the accepted text of %s\n", parentPath)
	case sidecar.AcceptanceCurrent:
		fmt.Fprintf(cmd.OutOrStdout(), "ok: %s is already up to date\n", sidecarPath)
	case sidecar.AcceptanceNotAccepted:
		refused = "the ADR's status is not accepted"
	case sidecar.AcceptanceNoBaseline:
		refused = "the sidecar has no body_digest, so there is nothing to compare the text with"
	case sidecar.AcceptanceOtherChange:
		refused = "more than the status changed since the rules were extracted. Run /edikt:adr:compile for this ADR"
	}
	if refused != "" {
		return &exitCodeError{code: 1, msg: fmt.Sprintf("refused: %s — %s. Nothing was changed.", parentPath, refused)}
	}
	return nil
}

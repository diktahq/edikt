package cmd

import (
	"fmt"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/review"
	"github.com/spf13/cobra"
)

func newReviewSummaryCommand() *cobra.Command {
	return &cobra.Command{Use: "summary", Short: "Show this checkout's reviews over the last twelve hours", Args: reviewArgs(cobra.NoArgs), RunE: reviewHandler(func(cmd *cobra.Command, _ []string) error {
		root, err := review.GovernanceRoot()
		if err != nil {
			return err
		}
		line, err := review.SummaryLine(root, time.Now())
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), line)
		return err
	})}
}

package cmd

import (
	"fmt"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/review"
	"github.com/spf13/cobra"
)

func newReviewRouteCommand() *cobra.Command {
	var host string
	var unattended bool
	cmd := &cobra.Command{
		Use: "route", Short: "Report the review transport without starting a review",
		Args: reviewArgs(cobra.NoArgs),
		// This query must write nothing, including invocation journals or pin
		// warnings. Keep the ordinary version and invoker checks, with no
		// journal destination, instead of the root's writing pre-run hook.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if versionGateApplies(cmd) {
				if err := ensureVersionLine(); err != nil {
					return err
				}
			}
			return checkFrontDoor(cmd, "")
		},
	}
	cmd.Flags().StringVar(&host, "host", "", "invoking host identifier (codex)")
	cmd.Flags().BoolVar(&unattended, "unattended", false, "use the unattended review transport")
	cmd.RunE = reviewHandler(func(cmd *cobra.Command, _ []string) error {
		if host != adapter.CodexHost {
			return fmt.Errorf("route requires --host codex")
		}
		root, err := review.GovernanceRoot()
		if err != nil {
			return err
		}
		cfg, err := govrun.LoadConfig(root)
		if err != nil {
			return fmt.Errorf("project config: %w", err)
		}
		// No installed-version observation is supplied by this command's
		// interface. Unknown evidence keeps auto on the launcher; never infer
		// freshness from an installed agent or a hook measurement.
		route, err := cfg.ResolveCodexReviewRoute(codexhooks.ReviewContext{
			RunningHarness: host, Unattended: unattended || review.InCI(),
		})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), route)
		return err
	})
	return cmd
}

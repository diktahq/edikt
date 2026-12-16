package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/versioncmp"
	"github.com/spf13/cobra"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print the active edikt payload version",
	Long: `Reports the currently active edikt version from $EDIKT_ROOT/current/VERSION.
If no version is installed, reports "no version installed".
Use --binary to print the edikt binary version instead.
Use --check to test binary/payload compatibility (exit 10 if the binary is older).`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if binaryFlag, _ := cmd.Flags().GetBool("binary"); binaryFlag {
			fmt.Fprintln(cmd.OutOrStdout(), Version)
			return nil
		}

		ediktRoot, _ := resolveEdiktRoot()
		payload := activePayloadVersion(ediktRoot)
		check, _ := cmd.Flags().GetBool("check")
		ordering := versioncmp.Compare(Version, payload)
		_, released := versioncmp.Parse(Version)

		if check {
			switch {
			case payload == "":
				fmt.Fprintf(cmd.OutOrStdout(), "no active payload installed; binary %s\n", Version)
			case !released:
				fmt.Fprintf(cmd.OutOrStdout(), "dev build: binary %s; active payload %s (release ordering unmeasured)\n", Version, payload)
			case ordering == versioncmp.RightNewer:
				fmt.Fprintf(cmd.OutOrStdout(), "edikt binary %s is older than active payload %s\n", Version, payload)
				fmt.Fprintln(cmd.ErrOrStderr(), olderBinaryMessage(Version, payload, "active payload", runningBinaryInstallMethod(ediktRoot)))
				return &exitCodeError{code: 10}
			case ordering == versioncmp.Equal:
				fmt.Fprintf(cmd.OutOrStdout(), "edikt binary %s matches active payload %s\n", Version, payload)
			case ordering == versioncmp.LeftNewer:
				fmt.Fprintf(cmd.OutOrStdout(), "edikt binary %s is newer than active payload %s\n", Version, payload)
			default:
				fmt.Fprintf(cmd.OutOrStdout(), "unmeasured release ordering: binary %s; active payload %s\n", Version, payload)
			}
			return nil
		}

		if payload == "" {
			fmt.Fprintln(cmd.ErrOrStderr(), "no version installed")
			return nil
		}
		fmt.Fprintln(cmd.OutOrStdout(), payload)
		if released && ordering != versioncmp.Equal {
			if ordering == versioncmp.RightNewer {
				fmt.Fprintln(cmd.ErrOrStderr(), olderBinaryMessage(Version, payload, "active payload", runningBinaryInstallMethod(ediktRoot)))
			} else {
				fmt.Fprintf(cmd.ErrOrStderr(), "edikt binary %s differs from active payload %s\n", Version, payload)
			}
		}
		return nil
	},
}

// activePayloadVersion preserves lock.yaml precedence over current/VERSION.
func activePayloadVersion(ediktRoot string) string {
	if ediktRoot == "" {
		return ""
	}
	if lf, err := readLock(ediktRoot); err == nil && lf.Active != "" {
		return lf.Active
	}
	data, err := os.ReadFile(filepath.Join(ediktRoot, "current", "VERSION"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func init() {
	versionCmd.Flags().Bool("binary", false, "print the edikt binary version instead of the active payload version")
	versionCmd.Flags().Bool("check", false, "check binary/payload compatibility; exit 10 when the binary is older")
	versionCmd.MarkFlagsMutuallyExclusive("binary", "check")
	rootCmd.AddCommand(versionCmd)
}

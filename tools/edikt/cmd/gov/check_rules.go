package gov

import (
	"fmt"
	"io"
	"os"

	"github.com/diktahq/edikt/tools/edikt/internal/phasea"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"github.com/spf13/cobra"
)

var checkRulesCmd = &cobra.Command{
	Use:   "check-rules [project-root]",
	Short: "Report wording findings over the v3 rule corpus",
	Long:  "Report lexical wording findings by record. Exit 0 when the check ran, even with findings; exit 2 when no corpus can be read.",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		err := runCheckRules(reextractProjectRoot(args), cmd.OutOrStdout())
		exitFromExitErr(err)
		return err
	},
}

func init() { Cmd.AddCommand(checkRulesCmd) }

func runCheckRules(root string, out io.Writer) error {
	cfg, err := phasea.LoadConfig(root)
	if err != nil {
		return &exitErr{code: 2, msg: fmt.Sprintf("check-rules: cannot read corpus: %v", err)}
	}
	pairs, err := sidecar.Discover(root, cfg.Dirs())
	if err != nil {
		return &exitErr{code: 2, msg: fmt.Sprintf("check-rules: cannot read corpus: %v", err)}
	}
	rules, records, findings := 0, 0, 0
	for _, p := range pairs {
		if p.LoadErr != nil {
			fmt.Fprintf(out, "%s: not checked: %v\n", p.ArtifactID, p.LoadErr)
			continue
		}
		if p.Sidecar == nil {
			if !p.Skip {
				fmt.Fprintf(out, "%s: not checked: sidecar missing\n", p.ArtifactID)
			}
			continue
		}
		if p.Sidecar.SchemaVersion != sidecar.SchemaVersionV3 {
			fmt.Fprintf(out, "%s: not checked: requires v3 sidecar\n", p.ArtifactID)
			continue
		}
		body, err := os.ReadFile(p.ParentPath)
		if err != nil {
			fmt.Fprintf(out, "%s: not checked: %v\n", p.ArtifactID, err)
			continue
		}
		records++
		rules += len(p.Sidecar.Directives) + len(p.Sidecar.Prohibitions) + len(p.Sidecar.ManualDirectives)
		fs := sidecar.CheckRules(p.Sidecar, string(body))
		if len(fs) > 0 {
			fmt.Fprintf(out, "%s (%s):\n", p.ArtifactID, p.Sidecar.Path)
		}
		for _, f := range fs {
			fmt.Fprintf(out, "  %s\n", f.String())
			findings += f.Count
		}
	}
	if records == 0 {
		return &exitErr{code: 2, msg: "check-rules: no readable v3 corpus — nothing checked"}
	}
	fmt.Fprintf(out, "checked %d rules in %d records: %d findings\n", rules, records, findings)
	return nil
}

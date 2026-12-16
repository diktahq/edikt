package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/migrate"
	"github.com/spf13/cobra"
)

var migrateToV3Cmd = &cobra.Command{
	Use:   "to-v3",
	Short: "Add stable rule identities to v2 governance sidecars",
	Args: func(cmd *cobra.Command, args []string) error {
		if err := cobra.NoArgs(cmd, args); err != nil {
			return &exitCodeError{code: 2, msg: err.Error()}
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		root, err := os.Getwd()
		if err != nil {
			return &exitCodeError{code: 2, msg: err.Error()}
		}
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		cfg, err := govrun.LoadConfig(root)
		if err != nil {
			return &exitCodeError{code: 2, msg: err.Error()}
		}
		dirs := []string{cfg.Paths.Decisions, cfg.Paths.Invariants, cfg.Paths.Guidelines}
		paths := map[string]bool{}
		var walked []string
		for _, dir := range dirs {
			if dir == "" {
				continue
			}
			base := filepath.Join(root, dir)
			walked = append(walked, base)
			err = filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					if path == base && os.IsNotExist(err) {
						return nil
					}
					return err
				}
				if !d.IsDir() && strings.HasSuffix(path, ".edikt.yaml") {
					paths[path] = true
				}
				return nil
			})
			if err != nil {
				return &exitCodeError{code: 2, msg: err.Error()}
			}
		}
		if len(paths) == 0 {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "No sidecars found; nothing migrated. Walked directories: %s\n", strings.Join(walked, ", ")); err != nil {
				return &exitCodeError{code: 2, msg: err.Error()}
			}
			return nil
		}
		var sorted []string
		for path := range paths {
			sorted = append(sorted, path)
		}
		sort.Strings(sorted)
		cases := false
		for _, path := range sorted {
			// Use relative paths in both previews and actual reports.
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return &exitCodeError{code: 2, msg: err.Error()}
			}
			var report migrate.Report
			if dryRun {
				report, err = migrate.PreviewToV3(rel)
			} else {
				report, err = migrate.ToV3(rel)
			}
			if err != nil {
				return &exitCodeError{code: 2, msg: err.Error()}
			}
			if _, err := fmt.Fprint(cmd.OutOrStdout(), report.String()); err != nil {
				return &exitCodeError{code: 2, msg: err.Error()}
			}
			if !report.Excluded {
				for _, r := range report.Rules {
					cases = cases || r.Case != "clean"
				}
			}
		}
		if cases {
			return &exitCodeError{code: 1}
		}
		return nil
	},
}

func init() {
	migrateToV3Cmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error { return &exitCodeError{code: 2, msg: err.Error()} })

	migrateToV3Cmd.Flags().Bool("dry-run", false, "report migration cases without writing files")
	migrateCmd.AddCommand(migrateToV3Cmd)
}

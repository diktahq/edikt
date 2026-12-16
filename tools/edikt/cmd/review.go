package cmd

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/claudepaths"
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/review"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var ownerTerminal = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

func reviewError(err error) error {
	return &exitCodeError{code: 21, msg: "not-reviewed " + review.Diagnostic(err.Error())}
}
func reviewHandler(fn func(*cobra.Command, []string) error) func(*cobra.Command, []string) (err error) {
	return func(cmd *cobra.Command, args []string) (err error) {
		defer func() {
			if p := recover(); p != nil {
				err = reviewError(fmt.Errorf("panic: %v", p))
			}
		}()
		err = fn(cmd, args)
		if err != nil {
			if _, ok := err.(*exitCodeError); !ok {
				err = reviewError(err)
			}
		}
		return err
	}
}
func reviewArgs(validate cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := validate(cmd, args); err != nil {
			return reviewError(err)
		}
		return nil
	}
}
func printReviewResult(cmd *cobra.Command, r review.Result) error {
	if r.Code == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), r.Text)
		return err
	}
	return &exitCodeError{code: r.Code, msg: r.Text}
}
func newReviewCommand() *cobra.Command {
	group := &cobra.Command{Use: "review", Short: "Prepare and record a governance review", Args: cobra.ArbitraryArgs, SilenceErrors: true, SilenceUsage: true}
	group.RunE = reviewHandler(func(_ *cobra.Command, args []string) error {
		cause := "review needs a step: route, prepare, record, waive, set-mode"
		if len(args) > 0 {
			cause = "unknown review step: " + args[0]
		}
		return reviewError(fmt.Errorf("%s", cause))
	})
	group.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return reviewError(err) })
	var req review.Request
	prepare := &cobra.Command{Use: "prepare", Short: "Write immutable inputs for one review round", Args: reviewArgs(cobra.NoArgs)}
	prepare.Flags().StringVar(&req.Trigger, "trigger", "on-request", "on-request, pre-pr, phase-end, or coordinator-step")
	prepare.Flags().StringVar(&req.Worktree, "worktree", "", "registered worktree to review")
	prepare.Flags().StringVar(&req.Lane, "lane", "local", "review lane")
	prepare.RunE = reviewHandler(func(cmd *cobra.Command, _ []string) error {
		if _, child := os.LookupEnv("EDIKT_REVIEW_CHILD"); child {
			return reviewError(fmt.Errorf("nested review child"))
		}
		req.Loop = req.Worktree != "" && cmd.Flags().Changed("lane")
		// CI must establish the trusted prompt even when base mode is off.
		var trustedBody string
		if os.Getenv("EDIKT_REVIEW_AGENT_PATH") != "" || review.InCI() {
			var err error
			trustedBody, err = reviewerBody("")
			if err != nil {
				return err
			}
		}
		root, err := review.GovernanceRoot()
		if err != nil {
			return err
		}
		req.SystemPrompt = func() (string, error) {
			body := trustedBody
			if body == "" {
				var err error
				body, err = reviewerBody(root)
				if err != nil {
					return "", err
				}
			}
			lane := req.Lane
			if lane == "" {
				lane = "local"
			}
			run := filepath.Join(root, ".edikt", "state", "review", "run", lane)
			body += fmt.Sprintf("\nRun directory: %q\nResolve <run> and all relative input paths, including index/ and parts/, against this directory.\n", run)
			if len(body) > 4096 {
				return "", fmt.Errorf("edikt-reviewer: system prompt including run directory exceeds 4096 bytes")
			}
			return body, nil
		}
		return printReviewResult(cmd, (review.Service{GovernanceRoot: root}).Prepare(req))
	})
	var lane, model, dispatchOut, host string
	var dispatchExit int
	record := &cobra.Command{Use: "record", Short: "Validate and consume the issued verdict", Args: reviewArgs(cobra.NoArgs)}
	record.Flags().StringVar(&lane, "lane", "local", "review lane")
	record.Flags().StringVar(&model, "model", "", "measured model identifier; absent means unknown")
	record.Flags().StringVar(&dispatchOut, "dispatch-out", "", "host output envelope file")
	record.Flags().IntVar(&dispatchExit, "dispatch-exit", 0, "host process exit code")
	record.Flags().StringVar(&host, "host", "", "dispatch host identifier")
	record.RunE = reviewHandler(func(cmd *cobra.Command, _ []string) error {
		root, err := review.GovernanceRoot()
		if err != nil {
			return err
		}
		svc := review.Service{GovernanceRoot: root}
		if cmd.Flags().Changed("dispatch-out") || cmd.Flags().Changed("dispatch-exit") || cmd.Flags().Changed("host") {
			if dispatchOut == "" || !cmd.Flags().Changed("dispatch-exit") || !reviewHostPattern.MatchString(host) {
				return reviewError(fmt.Errorf("dispatch requires --dispatch-out, --dispatch-exit and a supported --host"))
			}
			var data []byte
			if dispatchExit != 0 {
				err = fmt.Errorf("dispatch exited %d", dispatchExit)
			} else {
				data, err = os.ReadFile(dispatchOut)
				if err == nil {
					data, err = adapter.ReviewEnvelope(host, data)
				}
			}
			return printReviewResult(cmd, svc.RecordData(lane, model, data, err))
		}
		return printReviewResult(cmd, svc.Record(lane, model))
	})
	mode := &cobra.Command{Use: "set-mode <standard|off>", Short: "Set review mode from the owner's terminal", Args: reviewArgs(cobra.ExactArgs(1))}
	var scope string
	mode.Flags().StringVar(&scope, "scope", "", "loop, or omit for human review")
	mode.RunE = reviewHandler(func(cmd *cobra.Command, args []string) error {
		if !ownerTerminal() {
			return reviewError(fmt.Errorf("set-mode requires the owner's terminal"))
		}
		root, err := review.GovernanceRoot()
		if err != nil {
			return err
		}
		if err = review.SetScopedMode(root, args[0], scope); err != nil {
			return err
		}
		return printReviewResult(cmd, review.Result{Code: 0, Outcome: args[0], Text: args[0] + " mode set"})
	})
	var waiveReq review.Request
	waive := &cobra.Command{Use: "waive F<n>", Short: "Accept an escalated finding from the owner's terminal", Args: reviewArgs(cobra.ExactArgs(1))}
	waive.Flags().StringVar(&waiveReq.Worktree, "worktree", "", "registered worktree to review")
	waive.Flags().StringVar(&waiveReq.Lane, "lane", "local", "review lane")
	waive.RunE = reviewHandler(func(cmd *cobra.Command, args []string) error {
		if !ownerTerminal() {
			return reviewError(fmt.Errorf("waive requires the owner's terminal"))
		}
		root, err := review.GovernanceRoot()
		if err != nil {
			return err
		}
		if _, err = fmt.Fprint(cmd.OutOrStdout(), "Reason (1-300 plain-text characters): "); err != nil {
			return err
		}
		reason, err := bufio.NewReader(io.LimitReader(cmd.InOrStdin(), 1202)).ReadString('\n')
		if err != nil && err != io.EOF {
			return err
		}
		reason = strings.TrimSuffix(strings.TrimSuffix(reason, "\n"), "\r")
		return printReviewResult(cmd, (review.Service{GovernanceRoot: root}).Waive(waiveReq, args[0], reason))
	})
	config := &cobra.Command{Use: "config", Short: "Report effective review modes and sources", Args: reviewArgs(cobra.NoArgs)}
	config.RunE = reviewHandler(func(cmd *cobra.Command, _ []string) error {
		root, err := review.GovernanceRoot()
		if err != nil {
			return err
		}
		base, err := review.ResolveBase(root)
		if err != nil {
			return err
		}
		cfg, err := review.ResolveConfig(root, root, base)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "review.mode: %s (%s)\nreview.loop: %s (%s)\n", cfg.Mode, cfg.ModeSource, cfg.Loop, cfg.LoopSource)
		return err
	})
	group.AddCommand(config, prepare, record, mode, waive, newReviewSummaryCommand(), newReviewRouteCommand())
	return group
}
func init() { rootCmd.AddCommand(newReviewCommand()) }

var reviewHostPattern = regexp.MustCompile(`^(claude|codex)$`)
var reviewAgentPathPattern = regexp.MustCompile(`^/[A-Za-z0-9._ /-]+$`)

// An explicit trusted path is exclusive. Outside CI, project presence wins
// even when unusable; only absence permits the active profile fallback.
func reviewerBody(root string) (string, error) {
	var paths []string
	if trusted := os.Getenv("EDIKT_REVIEW_AGENT_PATH"); trusted != "" {
		if !reviewAgentPathPattern.MatchString(trusted) || filepath.Clean(trusted) != trusted {
			return "", fmt.Errorf("edikt-reviewer: invalid EDIKT_REVIEW_AGENT_PATH")
		}
		paths = []string{trusted}
	} else if review.InCI() {
		return "", fmt.Errorf("edikt-reviewer: missing trusted agent path EDIKT_REVIEW_AGENT_PATH in CI")
	} else {
		paths = []string{filepath.Join(root, ".claude", "agents", "edikt-reviewer.md"), filepath.Join(claudepaths.ResolveClaudeRoot(), "agents", "edikt-reviewer.md")}
	}
	for _, path := range paths {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("edikt-reviewer: %w", err)
		}
		body := strings.ReplaceAll(string(data), "\r\n", "\n")
		if strings.HasPrefix(body, "---\n") {
			end := strings.Index(body[4:], "\n---\n")
			if end < 0 {
				return "", fmt.Errorf("edikt-reviewer: unterminated frontmatter in %s", path)
			}
			body = body[4+end+5:]
		}
		if strings.TrimSpace(body) == "" || len(body) > 4096 {
			return "", fmt.Errorf("edikt-reviewer: body must be 1-4096 bytes in %s", path)
		}
		return body, nil
	}
	return "", fmt.Errorf("edikt-reviewer agent not found; looked at %s", strings.Join(paths, ", "))
}

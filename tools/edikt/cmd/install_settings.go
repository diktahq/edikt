package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/diktahq/edikt/tools/edikt/internal/installsettings"
	"github.com/diktahq/edikt/tools/edikt/internal/installsurface"
	"github.com/diktahq/edikt/tools/edikt/internal/projectpaths"
	"github.com/spf13/cobra"
)

// install settings' own internal exit-code convention — the same
// small-integer shape used elsewhere across cmd/ (see cmd/version_gate.go,
// cmd/sidecar_approve_kinds.go): 2=permission/not-found, 3=bad-input,
// 4=fatal. installSettingsExitToShellEx below is what keeps this from
// colliding with install.sh's own, DIFFERENT numbering for the same
// digits.
const (
	installSettingsExitOK         = 0
	installSettingsExitPermission = 2
	installSettingsExitBadInput   = 3
	installSettingsExitFatal      = 4
)

// installSettingsExitToShellEx converts this command's own exit code
// (installSettingsExit* above) into install.sh's EX_* contract
// (EX_OK=0, EX_NETWORK=1, EX_PERMISSION=2, EX_VERSION=3, EX_GENERAL=4).
// install.sh's write_settings_json wrapper execs this binary and checks $?
// against those EX_* constants directly — a raw pass-through of this
// command's own code would collide with a DIFFERENT meaning at the same
// digit: this command's "bad input" is 3, which is install.sh's
// EX_VERSION, so an invalid EDIKT_HOOK_DIR would misreport to install.sh's
// caller as a version mismatch instead of what it actually is. This
// function is the single place that translation happens; nothing else in
// this file should compare a raw exit code against install.sh's constants.
func installSettingsExitToShellEx(code int) int {
	switch code {
	case installSettingsExitOK:
		return 0 // EX_OK
	case installSettingsExitPermission:
		return 2 // EX_PERMISSION
	case installSettingsExitBadInput:
		// EX_GENERAL — install.sh has no dedicated "bad input" code; this
		// is exactly what the old python3 path returned for the
		// equivalent failures (bad EDIKT_HOOK_DIR, invalid JSON after
		// substitution). NOT 3 — 3 is EX_VERSION, a different failure
		// class entirely (see doc comment above).
		return 4
	case installSettingsExitFatal:
		// EX_GENERAL — covers the sidecar write failure, now fatal
		// instead of the old `python3 ... || true` swallow.
		return 4
	default:
		// Never let an unrecognized internal code fall through as a
		// numerically-coincidental EX_* value.
		return 4
	}
}

var installSettingsCmd = &cobra.Command{
	Use:   "settings",
	Short: "Write settings.json and its managed-region integrity sidecar",
	Long: `install settings reads $EDIKT_ROOT/templates/settings.json.tmpl,
substitutes EDIKT_HOOK_DIR, and writes the result atomically to the active
Claude Code settings.json, plus a managed-region integrity sidecar under
$EDIKT_HOME/state/settings-managed.json. Replaces install.sh's two former
script-interpreter heredocs the installer no longer needs.

Reads EDIKT_ROOT (template source), CLAUDE_HOME (settings.json
destination — resolved via internal/claudepaths), and EDIKT_HOOK_DIR (the
value substituted into the template) from the environment. install.sh's
write_settings_json also sets EDIKT_SETTINGS_SCOPE to global or project.
Only project installs register hooks. Global installs preserve existing
hooks, including legacy registrations that doctor offers to remove.

Exit codes (mapped onto install.sh's EX_* contract — see
installSettingsExitToShellEx):
  0  success, or a missing template (a warned no-op, matching the
     pre-Go behavior)
  2  permission error writing settings.json, the sidecar, or their
     parent directories
  4  invalid inputs, refused overwrite, or a managed sidecar failure

Existing settings outside permissions and project hooks are preserved.
If a project carries non-template hooks the write is refused unless you
explicitly pass --force. A permissions block that differs from its recorded
hash is refused unless you explicitly pass --overwrite-permissions. The same
consent is required for differing user permissions on the first global install.

--repair acts on the user-scope settings.json the claude root resolves.
--repair --project acts on the project's own .claude/settings.json instead
(the project is the nearest ancestor carrying .edikt/, never $HOME) and
leaves the user file and its managed sidecar untouched; outside a project
it refuses with the bad-input exit.`,
	SilenceUsage: true,
	Args:         cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if installSettingsRepair {
			return runInstallSettingsRepair(installSettingsProject)
		}
		if installSettingsProject {
			// install.sh passes both scope and target for a full install.
			// Only --repair resolves its own project from cwd.
			return &exitCodeError{code: installSettingsExitToShellEx(installSettingsExitBadInput),
				msg: "--project is supported with --repair only: edikt install settings --repair --project"}
		}
		ediktRoot, err := resolveEdiktRoot()
		if err != nil {
			return &exitCodeError{code: installSettingsExitToShellEx(installSettingsExitBadInput), msg: err.Error()}
		}

		roots := installsurface.ResolveGlobalRoots()
		settingsPath, err := installsurface.Resolve(installsurface.HarnessClaudeCode, installsurface.KindSettingsFile, roots)
		if err != nil {
			return &exitCodeError{code: installSettingsExitToShellEx(installSettingsExitBadInput), msg: err.Error()}
		}
		sidecarPath, err := installsurface.Resolve(installsurface.HarnessClaudeCode, installsurface.KindManagedSidecar, roots)
		if err != nil {
			return &exitCodeError{code: installSettingsExitToShellEx(installSettingsExitBadInput), msg: err.Error()}
		}

		scope := os.Getenv("EDIKT_SETTINGS_SCOPE")
		if scope != "" && scope != "global" && scope != "project" {
			return &exitCodeError{code: installSettingsExitToShellEx(installSettingsExitBadInput), msg: "EDIKT_SETTINGS_SCOPE must be global or project"}
		}
		opts := installsettings.Options{
			UserScope:            scope != "project",
			TemplatePath:         filepath.Join(ediktRoot, "templates", "settings.json.tmpl"),
			SettingsPath:         settingsPath,
			SidecarPath:          sidecarPath,
			HookDir:              os.Getenv("EDIKT_HOOK_DIR"),
			Force:                installSettingsForce,
			OverwritePermissions: installSettingsOverwritePermissions,
		}

		skipped, werr := installsettings.Write(opts)
		if werr != nil {
			return &exitCodeError{code: installSettingsExitToShellEx(classifySettingsError(werr)), msg: werr.Error()}
		}
		if skipped {
			fmt.Fprintf(os.Stderr, "warn: settings.json.tmpl not found at %s — skipping settings.json write\n", opts.TemplatePath)
			return nil
		}
		if opts.UserScope {
			fmt.Fprintf(os.Stderr, "wrote %s (hooks register at project scope only)\n", settingsPath)
		} else {
			fmt.Fprintf(os.Stderr, "wrote %s (hook dir: %s)\n", settingsPath, opts.HookDir)
		}
		return nil
	},
}

// classifySettingsError maps an installsettings error to this command's own
// exit-code convention. installSettingsExitToShellEx (above) does the
// second translation, into install.sh's EX_* contract.
func classifySettingsError(err error) int {
	var verr *installsettings.ValidationError
	if errors.As(err, &verr) {
		return installSettingsExitBadInput
	}
	var nerr *installsettings.NonTemplateEntriesError
	if errors.As(err, &nerr) {
		// A refusal, not a failure of the write: nothing was touched, and
		// the message names both remedies.
		return installSettingsExitBadInput
	}
	var perr *installsettings.PermissionsEditedError
	if errors.As(err, &perr) {
		return installSettingsExitBadInput
	}
	var ferr *installsettings.FatalSidecarError
	if errors.As(err, &ferr) {
		return installSettingsExitFatal
	}
	if errors.Is(err, os.ErrPermission) {
		return installSettingsExitPermission
	}
	return installSettingsExitFatal
}

// installSettingsRepair backs --repair: fix the mechanical defects a
// shipped settings.json can carry (an unsubstituted ${EDIKT_HOOK_DIR}, a
// statusLine without type, rejected permission values) in place. /edikt:upgrade's
// pre-flights call this; doctor names it as the remedy and stays read-only.
var installSettingsRepair bool

// installSettingsForce backs --force: overwrite a settings.json that carries
// hook entries the template does not produce. Without it the write refuses
// (D83 a) to avoid deleting user-added project hooks.
var installSettingsForce bool

var installSettingsOverwritePermissions bool

// installSettingsProject backs --project: act on the project's own
// .claude/settings.json instead of the user-scope file the claude root
// resolves. doctor checks the project file and named `--repair` as its
// remedy, which repaired the USER file and left the finding standing (#11,
// item 7). Without the flag, behaviour is unchanged.
var installSettingsProject bool

// resolveSettingsProjectRoot finds the project whose settings --project
// targets: the nearest ancestor of cwd carrying .edikt/ (projectpaths.FindRoot,
// the walk every project-scoped verb uses), never $HOME. $HOME/.edikt is the
// GLOBAL edikt home, so a walk that stopped there would hand back
// $HOME/.claude/settings.json — the user file — as the project's.
func resolveSettingsProjectRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	root := projectpaths.FindRoot(cwd)
	if home := os.Getenv("HOME"); root != "" && home != "" && samePath(root, home) {
		root = ""
	}
	if root == "" {
		return "", fmt.Errorf("--project: no edikt project found at or above %s (looked for .edikt/); run it from inside the project whose .claude/settings.json you mean to repair", cwd)
	}
	return root, nil
}

func runInstallSettingsRepair(project bool) error {
	roots := installsurface.ResolveGlobalRoots()
	if project {
		root, err := resolveSettingsProjectRoot()
		if err != nil {
			return &exitCodeError{code: installSettingsExitToShellEx(installSettingsExitBadInput), msg: err.Error()}
		}
		roots.ClaudeRoot = filepath.Join(root, ".claude")
	}
	settingsPath, err := installsurface.Resolve(installsurface.HarnessClaudeCode, installsurface.KindSettingsFile, roots)
	if err != nil {
		return &exitCodeError{code: installSettingsExitToShellEx(installSettingsExitBadInput), msg: err.Error()}
	}
	// D-P (b): the managed-region integrity sidecar records the integrity of the
	// USER-scope file edikt manages from outside any repository. A project's
	// settings file is versioned with the project and reviewed there, so a
	// project-scope repair leaves the sidecar alone rather than overwriting
	// the user file's record with a hash of a different file.
	sidecarPath := ""
	if !project {
		sidecarPath, err = installsurface.Resolve(installsurface.HarnessClaudeCode, installsurface.KindManagedSidecar, roots)
		if err != nil {
			return &exitCodeError{code: installSettingsExitToShellEx(installSettingsExitBadInput), msg: err.Error()}
		}
	}
	rep, rerr := installsettings.Repair(installsettings.Options{
		SettingsPath: settingsPath,
		SidecarPath:  sidecarPath,
		HookDir:      os.Getenv("EDIKT_HOOK_DIR"),
	})
	if rerr != nil {
		return &exitCodeError{code: installSettingsExitToShellEx(classifySettingsError(rerr)), msg: rerr.Error()}
	}
	if rep.Substituted > 0 {
		fmt.Fprintf(os.Stderr, "repaired %s: substituted %d occurrence(s) of ${EDIKT_HOOK_DIR}\n", settingsPath, rep.Substituted)
	}
	if rep.AddedType {
		fmt.Fprintf(os.Stderr, "repaired %s: added statusLine.type\n", settingsPath)
	}
	for _, change := range rep.Permissions {
		fmt.Fprintf(os.Stderr, "repaired %s: %s\n", settingsPath, change)
	}
	if rep.Empty() {
		fmt.Fprintf(os.Stderr, "%s: nothing to repair\n", settingsPath)
	}
	return nil
}

func init() {
	installSettingsCmd.Flags().BoolVar(&installSettingsForce, "force", false, "replace project hook entries even when the template does not produce them (they are lost)")
	installSettingsCmd.Flags().BoolVar(&installSettingsOverwritePermissions, "overwrite-permissions", false, "replace permissions even when they differ from the recorded managed hash (user permission edits are lost)")
	installSettingsCmd.Flags().BoolVar(&installSettingsProject, "project", false, "with --repair: repair the project's .claude/settings.json (found by walking up to .edikt/) instead of the user-scope file; the user file and its managed sidecar are left untouched")
	installSettingsCmd.Flags().BoolVar(&installSettingsRepair, "repair", false, "repair an existing settings.json in place (unsubstituted ${EDIKT_HOOK_DIR}, missing statusLine.type, rejected permission values) instead of writing it from the template")
	installCmd.AddCommand(installSettingsCmd)
	mutatingCommands["settings"] = true
}

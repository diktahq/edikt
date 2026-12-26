# Upgrade to v1.0

**Upgrade the launcher first.** Since 1.0.0, edikt uses a release signature that the 0.9.1 launcher cannot verify. Coming from 1.0.0, you still need the new launcher, because the 1.0.1 commands call a verb that 1.0.0 does not have. Commit or back up your project before you start, including sidecars and any edits to `CLAUDE.md` and `AGENTS.md`.

## Install the launcher and payload

Choose the method you used to install Edikt.

### Installer

Follow [Verify the installer](/changelog#verify-the-installer) to authenticate the download and run the installer. It installs the launcher and activates the v1.0.1 payload. Keep the same installation scope you used previously.

### Homebrew

Once the tap offers 1.0.1, update the launcher and check its version.

```bash
brew upgrade edikt
edikt version --binary
```

When the launcher reports 1.0.1, install the commands, agents and hooks.

```bash
edikt install v1.0.1
edikt use v1.0.1
```

## Check both versions

```bash
edikt version --binary
edikt version
```

Both should report **1.0.1**. If the launcher is older, use `command -v edikt` to check which executable your shell selects. If only the payload is older, run `edikt use v1.0.1` after installing it.

## Upgrade each project

1. Open a fresh Claude Code session in the project and run `/edikt:upgrade`.
2. If prompted, run `/edikt:migrate` and then repeat `/edikt:upgrade`. Schema 3 adds stable rule IDs. Check any records flagged for manual review.
3. Review the proposed changes to managed blocks before choosing whether to keep or replace local edits.
4. Run `/edikt:doctor`. Check missing rule sources and duplicate IDs, then review the Git diff before committing.

### Teams using Codex

Review the generated `AGENTS.md` block and `.agents/skills/` with your team. Existing hook settings stay in place. [Interactive hooks](/what-is-edikt#opt-in-to-hooks) require a separate opt-in. Start a fresh Codex session after updating project instructions.

New agents inherit the current session model. A separate headless evaluator uses its host default. Explicit model overrides remain in effect.

## Payload version management

Use `edikt list` to inspect installed payloads and `edikt use v1.0.1` to select this release. `edikt rollback` switches to the previous payload. It leaves project files and the launcher unchanged. Restore your project backup separately if you need to undo a migration.

Coming from 1.0.0? Follow the [steps for 1.0.1](/changelog#upgrade-from-1-0-0) for renamed decisions and false body drift.

See the [changelog](/changelog) for behavior changes and known limits.

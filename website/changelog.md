# Changelog

## Edikt v1.0.1

This release repairs the way from a decision to a compiled rule. In 1.0.0, edikt's own write guard refused `/edikt:gov:compile`, and `/edikt:adr:new` saved decisions under a name edikt could not find.

### What changed

- **Compile works.** `/edikt:gov:compile` runs `edikt gov compile`, which writes the index, topic files and skills. If the binary refuses, the command says so and stops.
- **Decision file names.** `/edikt:adr:new` saves `ADR-NNN-{slug}.md` in your configured folder. `/edikt:invariant:new` uses the configured folder too.
- **Replaced decisions.** When a new decision replaces an old one, the old one goes out of force once the new one is accepted. Compile names every record that still counts although an accepted record replaces it.
- **No false body drift.** Accepting a new ADR is no longer reported as a changed decision.

### Upgrade from 1.0.0

1. Update the launcher with the [verified installer](#verify-the-installer) or `brew upgrade edikt`. With Homebrew, then run `edikt install v1.0.1` and `edikt use v1.0.1`.
2. Check that `edikt version --binary` and `edikt version` both report 1.0.1. The new commands need the new binary.
3. Start a fresh Claude Code session and run `/edikt:upgrade` in each project.
4. Rename decisions saved without the `ADR-` prefix. `/edikt:adr:new` prints the list. If one has a sidecar, rename that too and update its `path:`.
5. Run `/edikt:gov:compile`. If it prints `Replaced but still active`, change the status of each ADR it names to the one it shows, then compile again.
6. If a decision you accepted on 1.0.0 is reported as `body-drift`, run `edikt sidecar record-acceptance --path <file>`, then compile again. It refuses if more than the status changed.

### Behavior to know about

`/edikt:gov:compile` now runs the `verify:` commands in your sidecars and reports the ones that fail. The first compile in a repository prints a notice and trusts it. Set `EDIKT_VERIFY_TRUST_MODE=block` to refuse those commands until you approve the repository with `--trust`, or pass `--skip-verify`. The `--legacy` option is gone.

### Known limits

After a replacement, the new ADR's path scope still needs approval. Until then its topic's rules do not load by path. Run `/edikt:sidecar:approve`, then compile again. The known limits of 1.0.0 still apply.

## Edikt v1.0.0

**Upgrading from 0.9.1?** [Upgrade the launcher first](/guides/upgrading). The old launcher cannot verify the new signatures.

### What changed

- **Codex support.** Share rules through `AGENTS.md` and project skills. [Enable interactive hooks](/what-is-edikt#opt-in-to-hooks) separately to protect managed files and report changes at session start.
- **Model selection.** Agents inherit the active session unless you choose an override. A separate headless evaluator uses its host default. New projects do not store the model you happened to use during setup.
- **Governance review.** Edikt checks changes against the records at the base of the change. Use `/edikt:review` in Claude Code or `$edikt-review` in Codex.
- **Stable rule IDs.** Schema 3 preserves rule identity through wording edits. Automatic rules use `.R` IDs and manually added rules use `.M` IDs.
- **Project maintenance.** Doctor reports missing rule sources, duplicate IDs and path patterns that match no files. Upgrade restores missing declared rule packs and remembers declined agents.
- **Signed downloads.** The installer and four platform launchers trust either of two independent RSA keys. One signature covers all six assets. Older 0.x releases retain Cosign verification.

### Upgrade from 0.9.1

1. Back up your work, including managed files and sidecars.
2. [Verify the installer](#verify-the-installer) and run it, or upgrade the Homebrew launcher once the tap carries v1. For Homebrew, fetch and activate the payload with `edikt install v1.0.1` and `edikt use v1.0.1`.
3. Check that `edikt version --binary` and `edikt version` both report 1.0.1.
4. Start a fresh Claude Code session. Run `/edikt:upgrade` in each project. If prompted, run `/edikt:migrate` and repeat the upgrade.
5. Review the diff and run `/edikt:doctor`. Existing projects keep their review settings and remain opted out of Codex hooks unless previously enabled.

### Known limits

Codex shell writes can succeed. The next session can report the change. Hooks do not launch reviews. Automatic Codex review uses the launcher because the interactive test did not establish independent context for the native reviewer.

Extraction can miss obligations, especially in short documents. Review the generated rules against the source and check manual additions and suppressions after regrouping.

## Verify the installer

Use a fresh directory after the release is published. Download the <a href="/keys/v1/primary.pem" download>primary public key</a> and <a href="/keys/v1/recovery.pem" download>recovery public key</a> as `primary.pem` and `recovery.pem`. Confirm their SHA-256 fingerprints through an independent channel. The fingerprints cover the DER SubjectPublicKeyInfo.

| Key | SHA-256 |
| --- | --- |
| Primary | `3266963d50c141ec907519da4e4986c0b4823e2a0fe86131aef927cfba984f50` |
| Recovery | `e1a1bbc1f0413ae4d2eeb6898ac6cea89a7478b38067865c8c2d96baa5ea3500` |

```bash
for key in primary.pem recovery.pem; do
  openssl pkey -pubin -in "$key" -outform DER | openssl dgst -sha256
done
```

The primary key signed this release. After confirming the fingerprints, run the following in Bash. Execution stops if a download, signature or checksum fails.

```bash
(
  set -euo pipefail
  base=https://github.com/diktahq/edikt/releases/download/v1.0.1
  for file in install.sh SHA256SUMS SHA256SUMS.rsa-sha256; do
    curl -fsSLo "$file" "$base/$file"
  done
  openssl dgst -sha256 -verify primary.pem -signature SHA256SUMS.rsa-sha256 SHA256SUMS
  shasum -a 256 install.sh | grep -Fx -f - SHA256SUMS
  bash install.sh --ref v1.0.1
)
```

The 565-byte `SHA256SUMS` file has SHA-256 digest `a3070913e0f212bce5fa8397c97903b4036575caa70b1d7db956e73fbeb03000`.

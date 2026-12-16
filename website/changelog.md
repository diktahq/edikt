# Changelog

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
2. [Verify the installer](#verify-the-installer) and run it, or upgrade the Homebrew launcher once the tap carries v1. For Homebrew, fetch and activate the payload with `edikt install v1.0.0` and `edikt use v1.0.0`.
3. Check that `edikt version --binary` and `edikt version` both report 1.0.0.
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
  base=https://github.com/diktahq/edikt/releases/download/v1.0.0
  for file in install.sh SHA256SUMS SHA256SUMS.rsa-sha256; do
    curl -fsSLo "$file" "$base/$file"
  done
  openssl dgst -sha256 -verify primary.pem -signature SHA256SUMS.rsa-sha256 SHA256SUMS
  shasum -a 256 install.sh | grep -Fx -f - SHA256SUMS
  bash install.sh --ref v1.0.0
)
```

The 565-byte `SHA256SUMS` file has SHA-256 digest `ca5bac7104b2ac1108d87253b416549becdc40d6e53c59ddfdf2282400556309`.

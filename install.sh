#!/usr/bin/env bash
set -euo pipefail
# edikt installer — v0.6.0 thin bootstrap.
#
# This script is intentionally small. All heavy lifting (payload fetch,
# checksum verification, versioned layout, migration from flat layout,
# symlink chain, lock.yaml) lives in the launcher at $EDIKT_ROOT/bin/edikt.
#
# install.sh's job:
#   1. Parse flags (--project | --global | --dry-run | --ref <tag>).
#   2. Detect installed state: fresh | legacy_v04 | current_v05.
#   3. Fetch the Go edikt binary for the requested release (curl).
#   4. Install binary atomically, add to $PATH idempotently.
#   5. Delegate to `edikt migrate` (if legacy) and `edikt install/use`.
#
# Canonical v0.4.x → v0.6.0 cross-major upgrade path. /edikt:upgrade
# redirects here for major-version jumps (Phase 6).
#
# Verifying THIS script before running it:
#   For owner-signed releases verify SHA256SUMS.rsa-sha256 against the
#   separately trusted public key first. See the runbook for exact commands.
#   Legacy Sigstore example only (0.x). The installer is a release asset. Its
#   SHA-256 is included in the Sigstore-signed SHA256SUMS, so it can be
#   checked like any other artifact instead of being piped straight into a
#   shell. `curl … | bash` cannot verify what it is about to execute — that
#   is inherent to the one-liner, not a property of this script — so a
#   careful adopter downloads first, verifies, then runs:
#
#     TAG=v0.6.0
#     base=https://github.com/diktahq/edikt/releases/download/$TAG
#     curl -fsSLO $base/install.sh
#     curl -fsSLO $base/SHA256SUMS
#     curl -fsSLO $base/SHA256SUMS.sig.bundle
#     cosign verify-blob --bundle SHA256SUMS.sig.bundle \
#       --certificate-identity-regexp '^https://github\.com/diktahq/edikt/' \
#       --certificate-oidc-issuer https://token.actions.githubusercontent.com \
#       SHA256SUMS
#     grep ' install.sh$' SHA256SUMS | sha256sum -c -
#     bash install.sh
#
#   See docs/guides/release-runbook.md. Note this applies from the first
#   release that carries install.sh as an asset; earlier tags do not.
#
# Exit codes:
#   0 success
#   1 network error (launcher or release-tag fetch failed)
#   2 permission error ($EDIKT_ROOT not writable, rc append refused)
#   3 version mismatch (requested tag older than currently installed)
#
# Usage (install URLs MUST be tag-pinned, never branch-tracking):
#   curl -fsSL https://github.com/diktahq/edikt/releases/download/v0.6.0/install.sh | bash
#   curl -fsSL ...install.sh | bash -s -- --project
#   curl -fsSL ...install.sh | bash -s -- --dry-run
#   curl -fsSL ...install.sh | bash -s -- --ref v0.6.1
#
# Test overrides (for test/integration/install/):
#   EDIKT_LAUNCHER_SOURCE=<path>  — local launcher file; skip curl
#   EDIKT_RELEASE_TAG=<tag>       — skip GitHub API, use this tag
#   EDIKT_INSTALL_SOURCE=<path>   — forwarded to `edikt install`
#   EDIKT_LAUNCHER_SHA256=<hex>   — pin launcher checksum (takes precedence over SHA256SUMS lookup)
#   EDIKT_INSTALL_INSECURE=1      — skip cosign verification (not recommended; loud banner on exit)
#   EDIKT_INSTALL_REPO=<owner/repo> — retarget BOTH the download URL and the cosign
#                                     --certificate-identity-regexp to a different
#                                     repo's release pipeline (e.g. diktahq/edikt-dev,
#                                     to test a staging release candidate before it is
#                                     promoted to diktahq/edikt). This RETARGETS
#                                     verification — it does NOT disable it, the
#                                     opposite of EDIKT_INSTALL_INSECURE=1. Defaults to
#                                     diktahq/edikt; unset behavior is unchanged.

umask 0022

# Validates EDIKT_INSTALL_REPO before it flows into a URL AND into the cosign
# identity check (INV-006) — this value is doubly security-relevant: an
# unvalidated one could both compose a malicious URL and widen the identity
# regex to match more than the intended repo. Restricted to GitHub's own
# owner/repo character set (letters, digits, '.', '_', '-') on both sides of
# exactly one '/'.
#
# TWO PASSES, deliberately, matching validate_tag's proven shape above rather
# than a single combined pattern — a single pass here was tried and was
# genuinely exploitable: glob '*' does not quantify the preceding bracket
# class the way a regex '+'/'*' would; it is an independent unconstrained
# wildcard. `[A-Za-z0-9_.-]*` therefore does NOT mean "one-or-more chars from
# the class" — it means "one char from the class, then match anything at
# all." `diktahq/edikt; rm -rf /` matched a single-pass version of this
# check, warning printed and all, and only failed later when the resulting
# URL hit the network. Caught by testing the validator against a malicious
# value before trusting it, not by reasoning about the pattern. Pass 1
# rejects any forbidden character outright; pass 2 rejects the shapes pass 1
# still allows through (multiple slashes, leading/trailing slash, '..').
validate_repo() {
  _vr_val="$1"
  [ -n "$_vr_val" ] || return 0
  case "$_vr_val" in
    *[!A-Za-z0-9_./-]*)
      echo "error: EDIKT_INSTALL_REPO must contain only letters, digits, '.', '_', '-', and exactly one '/' (got: $_vr_val)" >&2
      exit 2
      ;;
  esac
  case "$_vr_val" in
    */*/*|/*|*/|*..*)
      echo "error: EDIKT_INSTALL_REPO must be exactly <owner>/<repo> — no leading/trailing '/', no extra '/', no '..' (got: $_vr_val)" >&2
      exit 2
      ;;
  esac
}
validate_repo "${EDIKT_INSTALL_REPO:-}"

REPO="${EDIKT_INSTALL_REPO:-diktahq/edikt}"
RAW_BASE="https://raw.githubusercontent.com/${REPO}"
API_BASE="https://api.github.com/repos/${REPO}"

# Exit codes
EX_OK=0
EX_NETWORK=1
EX_PERMISSION=2
EX_VERSION=3
EX_GENERAL=4

# ─── Flag parsing ───────────────────────────────────────────────────────────
INSTALL_MODE=""
DRY_RUN=false
REF_TAG=""

while [ $# -gt 0 ]; do
  case "$1" in
    --project)   INSTALL_MODE="project" ;;
    --global)    INSTALL_MODE="global" ;;
    --dry-run)   DRY_RUN=true ;;
    --ref)       shift; REF_TAG="${1:-}" ;;
    --ref=*)     REF_TAG="${1#--ref=}" ;;
    -h|--help)
      sed -n '2,30p' "$0" | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *)
      echo "error: unknown flag: $1" >&2
      echo "Usage: install.sh [--global|--project] [--dry-run] [--ref <tag>]" >&2
      exit 2
      ;;
  esac
  shift
done

# Validate any tag before it flows into a URL or git ref (closes audit MED-9).
# A tag of `../../../etc/passwd` would compose into the launcher URL.
#
# ONE validator, two call sites. --ref was gated here from the start while
# EDIKT_RELEASE_TAG reached resolve_tag and then URL composition with no check
# at all — an INV-006 gap in shipped code: "any value that originates outside
# edikt's immediate control, including environment variables, MUST be
# validated against an allowlist before it is interpolated into a URL".
#
# Validated rather than removed because the variable is load-bearing: four
# launcher and integration suites use it to bypass the GitHub API. Removing it
# would trade a security gap for a testability gap. Copying the checks would
# have been a second predicate for one rule — the divergence class this repo
# has spent the week removing — so the shape lives in one function.
validate_tag() {
  _vt_val="$1"; _vt_src="$2"
  [ -n "$_vt_val" ] || return 0
  case "$_vt_val" in
    v[0-9]*.[0-9]*.[0-9]*|[0-9]*.[0-9]*.[0-9]*) ;;
    v[0-9]*.[0-9]*.[0-9]*-*|[0-9]*.[0-9]*.[0-9]*-*) ;;
    *)
      echo "error: $_vt_src must match ^v?[0-9]+.[0-9]+.[0-9]+(-[A-Za-z0-9.-]+)? (got: $_vt_val)" >&2
      exit 2
      ;;
  esac
  case "$_vt_val" in
    *..*|*' '*|*$'\n'*|*$'\t'*|*/*|*\\*)
      echo "error: $_vt_src contains forbidden characters (got: $_vt_val)" >&2
      exit 2
      ;;
  esac
}

validate_tag "${REF_TAG:-}" "--ref"
validate_tag "${EDIKT_RELEASE_TAG:-}" "EDIKT_RELEASE_TAG"

# ─── Colors / logging ───────────────────────────────────────────────────────
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
DIM='\033[2m'
BOLD='\033[1m'
RESET='\033[0m'

info()  { printf '%b> %b %s\n' "$GREEN" "$RESET" "$1"; }
dim()   { printf '%b  %s%b\n' "$DIM" "$1" "$RESET"; }
warn()  { printf '%b!%b %s\n' "$YELLOW" "$RESET" "$1" >&2; }
error() { printf '%berror:%b %s\n' "$RED" "$RESET" "$1" >&2; }

# EDIKT_INSTALL_REPO retargets verification (download URL AND cosign identity
# together — see the REPO/validate_repo block above); it does not disable it.
# That distinction is why this warns rather than staying silent like a normal
# config default: a reader scanning stderr for "something unusual is
# happening" should see this next to EDIKT_INSTALL_INSECURE=1, not confuse
# the two.
if [ -n "${EDIKT_INSTALL_REPO:-}" ]; then
  warn "EDIKT_INSTALL_REPO override active: $EDIKT_INSTALL_REPO"
  warn "verification is RETARGETED to this repo's signing identity, not disabled — the opposite of EDIKT_INSTALL_INSECURE=1"
fi

# ─── Dependency check ───────────────────────────────────────────────────────
command -v curl >/dev/null 2>&1 || { error "curl is required"; exit $EX_NETWORK; }
# F-060/Phase 10: settings.json and its integrity sidecar used to be written
# by a pair of bare interpreter heredocs (write_settings_json, below),
# checked here with an interpreter-presence preflight. Those heredocs are
# gone — both writes now go through the Go binary's `install settings`
# verb — so the old interpreter is no longer a dependency of this script at
# all, and there is nothing left to preflight here.
#
# What replaces it is a CAPABILITY preflight, not a binary-presence check,
# and it cannot live at this line: it has to run against the launcher this
# invocation is about to stage, which does not exist on disk yet at this
# point in the script (TAG isn't even resolved). See
# preflight_settings_capability() near install_launcher() below — it runs
# immediately after a candidate launcher is staged and BEFORE that binary
# is placed at $EDIKT_ROOT/bin/edikt, PATH is touched, or any version is
# installed/activated. That ordering is the actual point of this preflight:
# `install.sh --ref v0.7.2` can stage a binary that predates the
# `install settings` verb entirely, and cobra's "unknown command" failure
# for that case must be caught before any mutation, not after PATH was
# modified and `current` was flipped (the failure mode this closes).

# ─── Interactive mode prompt (preserved from v0.4.x) ────────────────────────
# Use /dev/tty so `curl | bash` still gets a prompt. Fall back to global.
detect_existing_for_prompt() {
  HAS_GLOBAL=false
  HAS_PROJECT=false
  [ -e "${HOME}/.edikt/VERSION" ] && HAS_GLOBAL=true
  [ -e "${HOME}/.edikt/bin/edikt" ] && HAS_GLOBAL=true
  [ -d "${CLAUDE_HOME:-${CLAUDE_CONFIG_DIR:-${HOME}/.claude}}/commands/edikt" ] && HAS_GLOBAL=true
  [ -e ".edikt/VERSION" ] && HAS_PROJECT=true
  [ -e ".edikt/bin/edikt" ] && HAS_PROJECT=true
  [ -d ".claude/commands/edikt" ] && HAS_PROJECT=true
  # REQUIRED under `set -e`. Every line above is an `&&` list whose status is
  # the last command's: when the final test is FALSE the list returns 1, the
  # function returns 1, and set -e kills the script at the call site — before
  # the banner, before the tty check, before any output at all. rc=1, zero
  # bytes, on a genuinely fresh machine with none of the six markers present.
  #
  # It survived every install test because those tests create the marker dirs
  # in setup, so the last test was always TRUE and the function always
  # returned 0. The bug was reachable only by the one input the suite never
  # supplied: a clean machine.
  return 0
}

if [ -z "$INSTALL_MODE" ]; then
  detect_existing_for_prompt
  if [ -r /dev/tty ] && [ -w /dev/tty ]; then
    {
      echo ""
      echo "  Where should edikt be installed?"
      echo ""
      echo "  [1] Global (default) — available in all projects"
      echo "  [2] Project only     — installed in current directory"
      echo ""
      if $HAS_GLOBAL; then
        echo "  Note: a global edikt install already exists at ~/.edikt."
        echo ""
      fi
      if $HAS_PROJECT; then
        echo "  Note: a project-local edikt install already exists in .edikt/."
        echo ""
      fi
      printf "  Choice [1]: "
    } > /dev/tty
    read -r choice < /dev/tty || choice=""
    case "$choice" in
      2) INSTALL_MODE="project" ;;
      *) INSTALL_MODE="global" ;;
    esac
  else
    INSTALL_MODE="global"
  fi
fi

# ─── Root resolution ────────────────────────────────────────────────────────
# Matches the Go edikt binary's EDIKT_ROOT resolution so both see the same layout.
PROJECT_ROOT=""
if [ "$INSTALL_MODE" = "project" ]; then
  PROJECT_ROOT="$(pwd)"
  EDIKT_ROOT="$(pwd)/.edikt"
  CLAUDE_HOME_DIR="$(pwd)/.claude"
else
  EDIKT_ROOT="${EDIKT_HOME:-${HOME}/.edikt}"
  # Three rungs, in the same order as the Go binary's
  # internal/claudepaths.ResolveClaudeRoot: CLAUDE_HOME (edikt's explicit
  # override) -> CLAUDE_CONFIG_DIR (Claude Code's own profile selector) ->
  # $HOME/.claude.
  #
  # CLAUDE_CONFIG_DIR was missing here while the comment above write_settings_json
  # named all three. On a machine using CLAUDE_CONFIG_DIR to select a profile the
  # installer wrote commands and settings.json into $HOME/.claude while the active
  # profile was elsewhere, so /edikt:* resolved to nothing and the project looked
  # uninstalled. Worse than a local miss: write_settings_json exports this value as
  # CLAUDE_HOME, the HIGHEST-priority rung, so the binary's own correct chain was
  # overridden with the wrong answer and could not self-correct.
  CLAUDE_HOME_DIR="${CLAUDE_HOME:-${CLAUDE_CONFIG_DIR:-${HOME}/.claude}}"
fi

# Hook directory used to substitute ${EDIKT_HOOK_DIR} in settings.json.tmpl.
# Global mode: $HOME/.edikt/hooks  (stable path via symlink chain)
# Project mode: <project-root>/.edikt/hooks  (absolute, project-scoped)
if [ "$INSTALL_MODE" = "project" ]; then
  EDIKT_HOOK_DIR="${PROJECT_ROOT}/.edikt/hooks"
else
  EDIKT_HOOK_DIR="${HOME}/.edikt/hooks"
fi

# ─── State detection ────────────────────────────────────────────────────────
STATE="fresh_install"

# legacy_v04: flat layout — VERSION<0.6.0 OR hooks/ is a real dir (not symlink)
is_version_lt_050() {
  v="$(printf '%s' "$1" | tr -d '[:space:]')"
  case "$v" in
    0.0.*|0.1.*|0.2.*|0.3.*|0.4.*) return 0 ;;
    *) return 1 ;;
  esac
}

if [ -x "$EDIKT_ROOT/bin/edikt" ]; then
  STATE="current_v05"
elif [ -d "$EDIKT_ROOT/hooks" ] && [ ! -L "$EDIKT_ROOT/hooks" ]; then
  STATE="legacy_v04"
elif [ -f "$EDIKT_ROOT/VERSION" ]; then
  ver=$(cat "$EDIKT_ROOT/VERSION" 2>/dev/null || echo "")
  if is_version_lt_050 "$ver"; then
    STATE="legacy_v04"
  fi
fi

# Fresh = nothing on disk in either EDIKT_ROOT or CLAUDE commands dir.
if [ "$STATE" = "fresh_install" ]; then
  if [ -d "$CLAUDE_HOME_DIR/commands/edikt" ] && [ ! -e "$EDIKT_ROOT" ]; then
    # Commands-only remnant (rare) — treat as fresh, delegation will clean it.
    :
  fi
fi

# ─── Tag resolution ─────────────────────────────────────────────────────────
# Precedence: --ref > EDIKT_RELEASE_TAG env (test override) > GitHub API latest.
resolve_tag() {
  if [ -n "$REF_TAG" ]; then
    printf '%s' "$REF_TAG"
    return 0
  fi
  if [ -n "${EDIKT_RELEASE_TAG:-}" ]; then
    warn "EDIKT_RELEASE_TAG override active: $EDIKT_RELEASE_TAG"
    printf '%s' "$EDIKT_RELEASE_TAG"
    return 0
  fi
  # GitHub API for latest stable release. A read-only call, safe in --dry-run.
  if ! out=$(curl -fsSL --max-time 15 "$API_BASE/releases/latest" 2>/dev/null); then
    error "failed to query $API_BASE/releases/latest"
    error "network error — retry later, or pass --ref <tag> explicitly"
    return $EX_NETWORK
  fi
  tag=$(printf '%s' "$out" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -1)
  if [ -z "$tag" ]; then
    error "could not parse tag_name from GitHub API response"
    return $EX_NETWORK
  fi
  printf '%s' "$tag"
}

TAG=""
if ! TAG=$(resolve_tag); then
  exit $EX_NETWORK
fi
if [ -z "$TAG" ]; then
  error "empty release tag resolved — refusing to proceed"
  exit $EX_NETWORK
fi

# ─── Version-mismatch gate (exit 3) ─────────────────────────────────────────
# If a v0.6.x launcher is already installed and the requested tag is older,
# refuse and print a rollback hint.
check_version_not_older() {
  [ "$STATE" = "current_v05" ] || return 0
  installed_raw=""
  if [ -x "$EDIKT_ROOT/bin/edikt" ]; then
    installed_raw=$("$EDIKT_ROOT/bin/edikt" version 2>/dev/null | head -1 || true)
  fi
  # Strip leading "v" for comparison.
  installed=${installed_raw#v}
  requested=${TAG#v}
  # Only numeric x.y.z comparison. If installed is empty or non-numeric, skip.
  case "$installed" in
    [0-9]*.[0-9]*.[0-9]*) ;;
    *) return 0 ;;
  esac
  case "$requested" in
    [0-9]*.[0-9]*.[0-9]*) ;;
    *) return 0 ;;
  esac
  # Compare via sort -V; if installed > requested → version mismatch.
  newest=$(printf '%s\n%s\n' "$installed" "$requested" | sort -V | tail -1)
  if [ "$newest" = "$installed" ] && [ "$installed" != "$requested" ]; then
    error "requested tag $TAG is older than installed ($installed_raw)."
    error "Downgrade with: edikt rollback"
    return $EX_VERSION
  fi
  return 0
}

if ! check_version_not_older; then
  exit $EX_VERSION
fi

# ─── Writability gate ───────────────────────────────────────────────────────
check_writable() {
  parent=$(dirname "$EDIKT_ROOT")
  if [ -e "$EDIKT_ROOT" ]; then
    [ -w "$EDIKT_ROOT" ] || {
      error "$EDIKT_ROOT is not writable"
      error "Fix: sudo chown -R \"$USER\" \"$EDIKT_ROOT\""
      return $EX_PERMISSION
    }
  else
    [ -w "$parent" ] || {
      error "$parent is not writable (cannot create $EDIKT_ROOT)"
      error "Fix: sudo chown \"$USER\" \"$parent\""
      return $EX_PERMISSION
    }
  fi
  return 0
}

if ! $DRY_RUN; then
  if ! check_writable; then
    exit $EX_PERMISSION
  fi
fi

# ─── Launcher fetch / placement ─────────────────────────────────────────────
# Source: EDIKT_LAUNCHER_SOURCE env (test override) or release tarball for TAG.
#
# signing chain: the release workflow publishes edikt-v${TAG}.tar.gz
# (launcher tarball containing bin/edikt + LICENSE + README) as a Release asset
# and includes its SHA-256 in the Sigstore-signed SHA256SUMS. To keep the
# verification end-to-end, install.sh downloads that tarball (NOT the raw
# bin/edikt file at raw.githubusercontent.com, which is NOT covered by
# SHA256SUMS and therefore cannot be cosign-verified).
LAUNCHER_URL=""
LAUNCHER_SRC_LOCAL=""
LAUNCHER_IS_TARBALL=0
if [ -n "${EDIKT_LAUNCHER_SOURCE:-}" ]; then
  warn "EDIKT_LAUNCHER_SOURCE override active: $EDIKT_LAUNCHER_SOURCE"
  LAUNCHER_SRC_LOCAL="$EDIKT_LAUNCHER_SOURCE"
else
  # Detect platform — release assets are platform-specific.
  _uname_s="$(uname -s 2>/dev/null)"
  _uname_m="$(uname -m 2>/dev/null)"
  case "$_uname_s" in
    Darwin) _goos="darwin" ;;
    Linux)  _goos="linux" ;;
    *) error "unsupported OS: $_uname_s (need Darwin or Linux)"; exit "$EX_GENERAL" ;;
  esac
  case "$_uname_m" in
    arm64|aarch64) _goarch="arm64" ;;
    x86_64|amd64)  _goarch="amd64" ;;
    *) error "unsupported arch: $_uname_m (need arm64 or amd64)"; exit "$EX_GENERAL" ;;
  esac
  # Strip leading "v" if present; assets named edikt-v<ver>-<goos>-<goarch>.tar.gz.
  _ver_only="${TAG#v}"
  LAUNCHER_PLATFORM="${_goos}-${_goarch}"
  LAUNCHER_URL="https://github.com/${REPO}/releases/download/${TAG}/edikt-v${_ver_only}-${LAUNCHER_PLATFORM}.tar.gz"
  LAUNCHER_IS_TARBALL=1
fi

# sha256 of a file — portable across macOS (shasum) and Linux (sha256sum).
_sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    error "need sha256sum or shasum to verify launcher integrity"
    return $EX_NETWORK
  fi
}

# cosign verification of SHA256SUMS against the release workflow's
# GitHub OIDC identity. If cosign is present and the bundle + SHA256SUMS are
# available for the current tag, use them. Returns 0 on success, 1 on verify
# failure (hard abort), 2 on missing-prerequisites (caller decides fallback).
_cosign_verify_release_checksums() {
  _tag="$1"
  _checksums_out="$2"  # caller-provided path to write verified SHA256SUMS to

  if ! command -v cosign >/dev/null 2>&1; then
    return 2
  fi

  _release_base="https://github.com/${REPO}/releases/download/${_tag}"
  _tmp_sums=$(mktemp)
  _tmp_bundle=$(mktemp)

  if ! curl -fsSL --retry 2 --max-time 20 "${_release_base}/SHA256SUMS" -o "$_tmp_sums" 2>/dev/null; then
    rm -f "$_tmp_sums" "$_tmp_bundle"
    return 2
  fi
  if ! curl -fsSL --retry 2 --max-time 20 "${_release_base}/SHA256SUMS.sig.bundle" -o "$_tmp_bundle" 2>/dev/null; then
    rm -f "$_tmp_sums" "$_tmp_bundle"
    return 2
  fi

  # The certificate identity must match the release workflow at any tag
  # shape, for whichever repo actually signed it — $REPO, not a hardcoded
  # constant (F-090/EDIKT_INSTALL_REPO). Retargeting the download URL without
  # also retargeting this regex would download from one repo's release and
  # verify against a different repo's identity, which can only ever fail —
  # the two MUST be derived from the same value. '.' is the one regex
  # metacharacter a GitHub owner/repo name may contain (validate_repo above
  # restricts it to [A-Za-z0-9_.-]); escaped here so a literal '.' in $REPO
  # doesn't widen the match to "any character".
  _identity_repo_escaped=$(printf '%s' "$REPO" | sed 's/\./\\./g')
  _identity_regex="^https://github\\.com/${_identity_repo_escaped}/\\.github/workflows/release\\.yml@refs/tags/v[0-9]+\\.[0-9]+\\.[0-9]+(-[A-Za-z0-9.-]+)?\$"
  if ! cosign verify-blob \
      --bundle "$_tmp_bundle" \
      --certificate-identity-regexp "$_identity_regex" \
      --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
      "$_tmp_sums" >/dev/null 2>&1; then
    rm -f "$_tmp_sums" "$_tmp_bundle"
    error "cosign signature verification FAILED for ${_release_base}/SHA256SUMS"
    error "this is a hard abort — a signed release's signature does not match expected identity."
    error "do NOT set EDIKT_INSTALL_INSECURE=1 to bypass; the release may be tampered."
    return 1
  fi

  cp "$_tmp_sums" "$_checksums_out"
  rm -f "$_tmp_sums" "$_tmp_bundle"
  return 0
}

# Only an owner-key build replaces the empty value. Never fetch a trust
# anchor from the release being checked or accept one from the environment.
EDIKT_EMBEDDED_KEY=''
_owner_signature_required() {
  [ -n "$EDIKT_EMBEDDED_KEY" ] && [[ "${TAG#v}" != 0.* ]]
}

_verify_owner_launcher() {
  (
    set -e
    [ "$REPO" = diktahq/edikt ] && [ "$LAUNCHER_IS_TARBALL" = 1 ] || exit 1
    dir=$(mktemp -d) || exit 1
    trap 'rm -rf "$dir"' EXIT
    base="https://github.com/$REPO/releases/download/$TAG"
    for asset in SHA256SUMS SHA256SUMS.rsa-sha256; do
      curl -fsSL --retry 2 --max-time 20 "$base/$asset" -o "$dir/$asset" || exit 1
    done
    [[ $EDIKT_EMBEDDED_KEY =~ ^[A-Za-z0-9+/=]+(:[A-Za-z0-9+/=]+)?$ ]] || exit 1
    IFS=: read -r -a pins <<< "$EDIKT_EMBEDDED_KEY" || exit 1
    [[ ${pins[0]} != "${pins[1]:-}" ]] || exit 1
    verified=0
    size=$(wc -c < "$dir/SHA256SUMS.rsa-sha256") || exit 1
    for pin in "${pins[@]}"; do
        printf '%s' "$pin" | openssl base64 -d -A > "$dir/key.der" || exit 1
        openssl pkey -pubin -inform DER -in "$dir/key.der" -out "$dir/key.pem" || exit 1
        # OpenSSL may ignore trailing bytes. Require one whole RSA signature.
        bits=$(openssl rsa -pubin -in "$dir/key.pem" -noout -text | awk 'NR==1 {gsub(/[^0-9]/,"",$0);print}') || exit 1
        [[ $bits =~ ^[0-9]+$ && $bits -ge 3072 ]] || exit 1
        if [[ $size -eq $(((bits + 7) / 8)) ]] &&
            openssl dgst -sha256 -verify "$dir/key.pem" -signature "$dir/SHA256SUMS.rsa-sha256" "$dir/SHA256SUMS" >/dev/null 2>&1; then
            verified=1
        fi
    done
    [[ $verified == 1 ]] || exit 1
    name="edikt-v${TAG#v}-$LAUNCHER_PLATFORM.tar.gz"
    expected=$(awk -v name="$name" '$2 == name { print $1; exit }' "$dir/SHA256SUMS") || exit 1
    [ -n "$expected" ] && [ "$expected" = "$1" ]
  )
}

# Verify observed hash against a reference file that may be a bare hex hash
# or the standard "<hash>  <filename>" format (matches bin/edikt contract).
_verify_launcher_checksum() {
  _observed="$1"
  _ref_file="$2"
  _expected=$(awk '{print $1; exit}' "$_ref_file" 2>/dev/null | tr -d '[:space:]')
  if [ -z "$_expected" ]; then
    error "launcher .sha256 reference is empty"
    return $EX_NETWORK
  fi
  if [ "$_observed" != "$_expected" ]; then
    error "launcher checksum mismatch: expected $_expected, got $_observed"
    return $EX_NETWORK
  fi
  return 0
}

# Fetch the launcher into a tmp file, verify integrity, then move into place.
# Never curl -o directly onto the live path.
stage_launcher() {
  stage="$1"  # destination (tmp path)
  if [ -n "$LAUNCHER_SRC_LOCAL" ]; then
    cp "$LAUNCHER_SRC_LOCAL" "$stage" || {
      error "failed to copy launcher from $LAUNCHER_SRC_LOCAL"
      return $EX_NETWORK
    }
    # ── Integrity verification for local source ──────────────────────────
    # Precedence: EDIKT_LAUNCHER_SHA256 env > opportunistic sibling sidecar.
    # If neither is present, the local path is implicitly trusted (user chose it).
    if [ -n "${EDIKT_LAUNCHER_SHA256:-}" ]; then
      _observed=$(_sha256_file "$stage") || return $EX_NETWORK
      _ref_tmp=$(mktemp)
      printf '%s\n' "$EDIKT_LAUNCHER_SHA256" > "$_ref_tmp"
      if ! _verify_launcher_checksum "$_observed" "$_ref_tmp"; then
        rm -f "$_ref_tmp"
        return $EX_NETWORK
      fi
      rm -f "$_ref_tmp"
    else
      # Opportunistic local sidecar check.
      _local_sidecar="${LAUNCHER_SRC_LOCAL}.sha256"
      if [ -f "$_local_sidecar" ]; then
        _observed=$(_sha256_file "$stage") || return $EX_NETWORK
        _verify_launcher_checksum "$_observed" "$_local_sidecar" || return $EX_NETWORK
      fi
    fi
  else
    # Download the tarball (or raw launcher if LAUNCHER_IS_TARBALL=0 via override).
    # _extract_dir is created here, before the download, and the
    # tarball is downloaded INTO it (not into .edikt/bin/) so it is never
    # physically inside the final install location and is removed as a side
    # effect of removing _extract_dir on every exit path below.
    #
    # A genuine external signal (SIGTERM, or Ctrl-C during curl | bash)
    # bypasses every one of those explicit exit-path cleanups — bash's
    # default on receiving one while blocked on a foreground child (curl,
    # tar) is to terminate immediately, before any subsequent rm -rf runs.
    # The trap below closes exactly that gap, scoped to TERM/INT only (never
    # EXIT — a blanket EXIT trap would also fire on this function's own
    # normal successful return, which is a different, already-handled case).
    # It is disarmed (trap - TERM INT) at every one of this branch's existing
    # rm -rf "$_extract_dir" call sites, so it never lingers to misfire after
    # $_extract_dir has already been removed or reused.
    _extract_dir=$(mktemp -d)
    trap '[ -n "$_extract_dir" ] && rm -rf "$_extract_dir"' TERM INT
    _download="$stage"
    if [ "$LAUNCHER_IS_TARBALL" = "1" ]; then
      _download="${_extract_dir}/payload.tar.gz"
    fi
    if ! curl -fsSL --retry 2 --max-time 30 "$LAUNCHER_URL" -o "$_download"; then
      trap - TERM INT
      rm -rf "$_extract_dir"
      error "failed to download launcher from $LAUNCHER_URL"
      error "retry: re-run install.sh; or pass --ref <different-tag>"
      return $EX_NETWORK
    fi
    _observed=$(_sha256_file "$_download") || return $EX_NETWORK

    # ── Integrity verification ───────────────────────────────────
    # Precedence: EDIKT_LAUNCHER_SHA256 env > cosign-verified SHA256SUMS.
    # When the download is the signed tarball (LAUNCHER_IS_TARBALL=1), the
    # SHA256SUMS lookup uses the tarball filename — which IS in SHA256SUMS,
    # closing the chain end-to-end. When the download is the raw launcher
    # (EDIKT_LAUNCHER_SOURCE override), the env-supplied hash path applies.
    if _owner_signature_required; then
      if ! _verify_owner_launcher "$_observed"; then
        trap - TERM INT
        rm -rf "$_extract_dir"
        error "Owner signature or launcher checksum verification failed for $TAG"
        return $EX_NETWORK
      fi
    elif [ -n "${EDIKT_LAUNCHER_SHA256:-}" ]; then
      _ref_tmp=$(mktemp)
      printf '%s\n' "$EDIKT_LAUNCHER_SHA256" > "$_ref_tmp"
      if ! _verify_launcher_checksum "$_observed" "$_ref_tmp"; then
        rm -f "$_ref_tmp"
        trap - TERM INT
        rm -rf "$_extract_dir"
        return $EX_NETWORK
      fi
      rm -f "$_ref_tmp"
    else
      _sums_tmp=$(mktemp)
      _cosign_verify_release_checksums "$TAG" "$_sums_tmp"
      _cosign_rc=$?
      if [ "$_cosign_rc" -eq 0 ]; then
        # Pick the filename to look up based on what was downloaded.
        _ver_only="${TAG#v}"
        if [ "$LAUNCHER_IS_TARBALL" = "1" ]; then
          _expected_name="edikt-v${_ver_only}-${LAUNCHER_PLATFORM:-darwin-arm64}.tar.gz"
        else
          _expected_name="bin/edikt"
        fi
        _ref_tmp=$(mktemp)
        awk -v name="$_expected_name" '$2 == name || $2 == ("*" name) {print; exit}' "$_sums_tmp" > "$_ref_tmp"
        if [ ! -s "$_ref_tmp" ]; then
          rm -f "$_ref_tmp" "$_sums_tmp"
          trap - TERM INT
          rm -rf "$_extract_dir"
          if [ "${EDIKT_INSTALL_INSECURE:-0}" = "1" ]; then
            warn "SHA256SUMS did not contain $_expected_name — proceeding without per-launcher verification (EDIKT_INSTALL_INSECURE=1)"
            EDIKT_INSECURE_BANNER=1
          else
            error "SHA256SUMS for release $TAG does not list $_expected_name — cannot verify launcher."
            error "set EDIKT_INSTALL_INSECURE=1 to bypass (NOT recommended), or use a release >= v0.6.0."
            return $EX_NETWORK
          fi
        else
          if ! _verify_launcher_checksum "$_observed" "$_ref_tmp"; then
            rm -f "$_ref_tmp" "$_sums_tmp"
            trap - TERM INT
            rm -rf "$_extract_dir"
            return $EX_NETWORK
          fi
          rm -f "$_ref_tmp" "$_sums_tmp"
        fi
      elif [ "$_cosign_rc" -eq 1 ]; then
        rm -f "$_sums_tmp"
        trap - TERM INT
        rm -rf "$_extract_dir"
        return $EX_NETWORK
      else
        rm -f "$_sums_tmp"
        if [ "${EDIKT_INSTALL_INSECURE:-0}" = "1" ]; then
          warn "cosign unavailable or SHA256SUMS.sig.bundle missing for $TAG — proceeding without signature verification (EDIKT_INSTALL_INSECURE=1)"
          EDIKT_INSECURE_BANNER=1
        else
          trap - TERM INT
          rm -rf "$_extract_dir"
          error "cosign not available or SHA256SUMS.sig.bundle missing for $TAG."
          error "install cosign (https://docs.sigstore.dev/cosign/installation) or set EDIKT_INSTALL_INSECURE=1 to bypass (NOT recommended)."
          return $EX_NETWORK
        fi
      fi
    fi

    # Extract bin/edikt (Go binary) from the tarball.
    if [ "$LAUNCHER_IS_TARBALL" = "1" ]; then
      if ! tar -xzf "$_download" -C "$_extract_dir" bin/edikt 2>/dev/null; then
        trap - TERM INT
        rm -rf "$_extract_dir"
        error "launcher tarball does not contain bin/edikt"
        return $EX_NETWORK
      fi
      if [ ! -f "$_extract_dir/bin/edikt" ]; then
        trap - TERM INT
        rm -rf "$_extract_dir"
        error "bin/edikt missing from extracted launcher tarball"
        return $EX_NETWORK
      fi
      # use restores the versioned launcher. Refuse a stale same-tag
      # snapshot before replacing the active binary or selecting a payload.
      _stored="$EDIKT_ROOT/versions/${TAG#v}"
      if _owner_signature_required && [[ -e "$_stored" || -L "$_stored" ]] &&
          ! cmp -s "$_extract_dir/bin/edikt" "$_stored/bin/edikt"; then
        trap - TERM INT
        rm -rf "$_extract_dir"
        error "Existing $TAG launcher snapshot differs from signed release. Use an isolated install root or a new release tag."
        return $EX_NETWORK
      fi
      mv "$_extract_dir/bin/edikt" "$stage"
      trap - TERM INT
      rm -rf "$_extract_dir"
      # $_download lived inside $_extract_dir, so it was removed above as a
      # side effect of removing its containing staging directory.
    fi
  fi
  if [ ! -s "$stage" ]; then
    error "downloaded launcher is empty"
    return $EX_NETWORK
  fi
  # ── Content sanity checks (guard against HTML error pages) ───────────────
  # bin/edikt is the Go binary (ELF/Mach-O). Shell-script
  # sanity checks (shebang, bash -n) only apply when the bare-file launcher
  # is a shell script (begins with #!). Binary launchers are validated by
  # checksum only.
  if [ "$LAUNCHER_IS_TARBALL" != "1" ]; then
    if LC_ALL=C head -c2 "$stage" | grep -q '^#!'; then
      # Shell script launcher — apply shebang and bash -n checks.
      _first_line=$(head -n1 "$stage")
      case "$_first_line" in
        '#!'*) ;;
        *) error "downloaded launcher missing shebang"; return $EX_NETWORK ;;
      esac
      if ! bash -n "$stage" 2>/dev/null; then
        error "downloaded shell launcher failed syntax check (bash -n)"
        return $EX_NETWORK
      fi
    fi
    # Binary launchers (Go/ELF/Mach-O) skip shell checks — validated by
    # checksum only.
  fi
  chmod +x "$stage"
  return 0
}

# ─── Capability preflight (Phase 10) ────────────────────────────────────────
# Probes whether a STAGED (not-yet-placed) launcher binary actually
# supports `install settings`, BEFORE that binary is placed at
# $EDIKT_ROOT/bin/edikt, PATH is touched, or any version is
# installed/activated. Replaces the interpreter-presence preflight deleted
# above with a check against the specific failure that old preflight never
# caught: `install.sh --ref v0.7.2` can stage a pre-0.8.0 binary that has
# no `install settings` verb at all. Every call site below runs this BEFORE
# its own first mutation, so that failure surfaces as a named, clean
# refusal instead of a half-finished install with PATH modified, `current`
# flipped, and no settings.json ever written.
#
# WHAT WAS WRONG HERE (recorded so it doesn't happen again): the original
# probe ran `install settings --help` and treated exit 0 as "verb
# supported". That reasoning assumed cobra reports "unknown command" for an
# unrecognized subcommand — but `install` is declared with a positional
# `<tag>` argument (`Args: cobra.ExactArgs(1)`), so cobra parses "settings"
# as a VALID tag rather than an unknown subcommand. There is no
# "unrecognized" case for `--help` to catch: it short-circuits before Args
# validation and prints INSTALL's own help either way, exit 0, whether or
# not `settings` exists as a real subcommand. Confirmed empirically against
# a built v0.7.3 binary: `install settings --help` exits 0 on it exactly
# like it does on v0.8.0+. The probe was modelling cobra's dispatch
# behaviour instead of asserting the fact it actually needed — the model
# was wrong for this command's shape, so the probe could not fail even in
# principle (INV-014: a guard must assert the resolved outcome, not
# reproduce the logic that produces it).
#
# THE FIX: ask cobra directly, from ITS OWN output, whether `settings` is a
# registered subcommand of `install`. `install --help` (the PARENT's help —
# no positional consumed, since --help also short-circuits here) prints an
# "Available Commands:" block cobra generates from its real subcommand
# registration table. A pre-0.8.0 binary's block lists `benchmark` only; a
# 0.8.0+ binary's additionally lists `settings`. This reads the actual
# registration rather than a copy of it — no version-number arithmetic, no
# assumption about which release introduced the verb — so it also stays
# correct for a binary whose version string this probe never parses at all:
# a locally built `dev` binary (test/run.sh builds bin/edikt with no `-X
# Version=` ldflag, and the integration suite runs install.sh against it via
# EDIKT_LAUNCHER_SOURCE) is judged on whether it actually has the verb, not
# on what its unset version claims to be. `_psc_ver` below is computed only
# for the refusal message; the pass/fail decision never touches it.
preflight_settings_capability() {
  _psc_bin="$1"
  _psc_help=$("$_psc_bin" install --help 2>&1) || true
  if printf '%s\n' "$_psc_help" | grep -qE '^[[:space:]]{2}settings([[:space:]]|$)'; then
    return 0
  fi
  _psc_ver=$(go_binary_version "$_psc_bin" 2>/dev/null || true)
  # A staged binary with no active version reports no parseable version at
  # all; say so rather than printing a "v" in front of nothing.
  if [ -n "$_psc_ver" ]; then
    _psc_desc="v$_psc_ver"
  else
    _psc_desc="version unknown"
  fi
  error "the staged edikt binary ($_psc_desc) does not support \`install settings\` — this verb was added in v0.8.0."
  error "This happens when --ref points at a release older than v0.8.0."
  error "Re-run install.sh without --ref for the latest release, or pass --ref pointing at v0.8.0 or newer."
  return $EX_VERSION
}

# Atomically place the launcher at $EDIKT_ROOT/bin/.
#
# Phase 3 (v0.6.0+): edikt-shell has been deleted. The release tarball
# contains only bin/edikt (the Go binary). One artifact, one install.
#
# One-deep backup: previous edikt → bin/edikt.prev before overwrite.
install_launcher() {
  mkdir -p "$EDIKT_ROOT/bin" || return $EX_PERMISSION

  tmp="$EDIKT_ROOT/bin/edikt.tmp.$$"
  # NOT `if ! stage_launcher "$tmp"; then` — $? inside that then-branch
  # reflects the negation's own result (always 0), not stage_launcher's
  # real exit code. NOT a bare `stage_launcher "$tmp"` statement either —
  # under this script's `set -e`, an unprotected command's non-zero return
  # aborts the whole script immediately, before $? can even be read. A
  # plain (non-negated) if/else is the documented set -e exception that
  # avoids both: it doesn't trigger set -e on failure, and $? in the else
  # branch correctly reflects stage_launcher's own real exit code.
  if stage_launcher "$tmp"; then
    _rc=0
  else
    _rc=$?
  fi
  if [ "$_rc" -ne 0 ]; then
    # Capture stage_launcher's real exit code BEFORE the cleanup below —
    # `|| true` on the next line makes $? read as 0 (success) if this were
    # read after it, silently masking the failure and letting the caller
    # proceed as if the launcher had installed correctly.
    rm -f "$tmp" 2>/dev/null || true
    return $_rc
  fi
  # Capability preflight BEFORE any placement — $tmp is a scratch file at
  # this point, nothing under $EDIKT_ROOT/bin/edikt has been touched, and
  # neither PATH nor `current` has been. A failure here is a zero-mutation
  # refusal, matching what the deleted interpreter preflight used to guarantee.
  # NOT `if ! preflight ...; then _rc=$?` — inside the then-branch of `if !`,
  # $? is the status of the `!` pipeline (0), so _rc captured success and the
  # refusal was returned as 0. Run it, capture $? on the very next line.
  preflight_settings_capability "$tmp"
  _rc=$?
  if [ "$_rc" -ne 0 ]; then
    rm -f "$tmp" 2>/dev/null || true
    return $_rc
  fi
  if [ -f "$EDIKT_ROOT/bin/edikt" ]; then
    cp "$EDIKT_ROOT/bin/edikt" "$EDIKT_ROOT/bin/edikt.prev" 2>/dev/null || true
  fi
  mv "$tmp" "$EDIKT_ROOT/bin/edikt"
  return 0
}

# ─── Shell-rc PATH append (idempotent) ──────────────────────────────────────
RC_MARKER="# edikt bootstrap (do not edit)"

pick_rc_file() {
  case "${SHELL:-}" in
    */zsh)  printf '%s/.zshrc' "$HOME" ;;
    */bash) printf '%s/.bashrc' "$HOME" ;;
    *)
      # Fallback: prefer .zshrc on macOS, .bashrc on Linux.
      if [ "$(uname -s 2>/dev/null)" = "Darwin" ]; then
        printf '%s/.zshrc' "$HOME"
      else
        printf '%s/.bashrc' "$HOME"
      fi
      ;;
  esac
}

rc_has_marker() {
  rc="$1"
  [ -f "$rc" ] || return 1
  grep -qF "$RC_MARKER" "$rc" 2>/dev/null
}

append_path_to_rc() {
  rc="$1"
  # Create if missing; respect parent writability.
  rc_dir=$(dirname "$rc")
  if [ ! -w "$rc_dir" ]; then
    warn "$rc_dir is not writable — skipping PATH update"
    warn "Add manually: export PATH=\"$EDIKT_ROOT/bin:\$PATH\""
    return 0
  fi
  if [ -f "$rc" ] && [ ! -w "$rc" ]; then
    warn "$rc is not writable — skipping PATH update"
    warn "Add manually: export PATH=\"$EDIKT_ROOT/bin:\$PATH\""
    return 0
  fi
  {
    printf '\n%s\n' "$RC_MARKER"
    printf '[ -d "%s/bin" ] && export PATH="%s/bin:$PATH"\n' "$EDIKT_ROOT" "$EDIKT_ROOT"
  } >> "$rc"
  return 0
}

# ─── Dry-run command recording ──────────────────────────────────────────────
# `dryrun_do <label>` prints "would-run: <label>" without executing.
dryrun_do() {
  dim "would-run: $1"
}

# ─── settings.json writer ─────────────────────────────────────────────────────
# Phase 10 (FR-009, SPEC-015): the two former interpreter heredocs — substitute
# ${EDIKT_HOOK_DIR} into settings.json.tmpl and write it atomically, then
# compute and write the managed-region integrity sidecar — are now one Go
# verb, `edikt install settings`.
#
# The Go package path is deliberately NOT named here, and neither is the
# pattern that forbids it. ADR-029 directive[9] guards "tier-1 MUST install
# without tier-2" by grepping this whole file — comments included — for any
# reference to building or installing the binary. That is blunt, and the
# bluntness is the point: install.sh must never acquire a way to do either.
# A comment that merely mentions the package trips it, so the comment gives
# way rather than the guard. Naming the pattern here would trip it too.
# Register hooks at project scope only. Pass the selected mode explicitly
# since either mode can run inside a project. Export CLAUDE_HOME explicitly
# because a --project install computes CLAUDE_HOME_DIR="$(pwd)/.claude"
# locally — internal/claudepaths.ResolveClaudeRoot()'s own priority order
# (CLAUDE_HOME -> CLAUDE_CONFIG_DIR -> $HOME/.claude) has no other way to
# see that value; without the explicit export a project-mode install would
# silently write to $HOME/.claude/settings.json instead.
write_settings_json() {
  if $DRY_RUN; then
    dryrun_do "edikt install settings (hook dir: $EDIKT_HOOK_DIR)"
    return 0
  fi
  EDIKT_ROOT="$EDIKT_ROOT" CLAUDE_HOME="$CLAUDE_HOME_DIR" EDIKT_HOOK_DIR="$EDIKT_HOOK_DIR" \
    EDIKT_SETTINGS_SCOPE="$INSTALL_MODE" "$EDIKT_ROOT/bin/edikt" install settings
}

# ─── Flow orchestration ─────────────────────────────────────────────────────
run_launcher_step() {
  # Args: subcommand and its args. Honors EDIKT_INSTALL_SOURCE pass-through.
  # Pass EDIKT_ROOT explicitly so the Go binary uses the env-override path
  # instead of the ancestor walk (which can find an unrelated system install
  # when $HOME is overridden in test sandboxes).
  if $DRY_RUN; then
    dryrun_do "EDIKT_ROOT=$EDIKT_ROOT $EDIKT_ROOT/bin/edikt $*"
    return 0
  fi
  EDIKT_ROOT="$EDIKT_ROOT" "$EDIKT_ROOT/bin/edikt" "$@"
}

do_fresh_install() {
  info "Fresh install into $EDIKT_ROOT"
  if $DRY_RUN; then
    dryrun_do "mkdir -p $EDIKT_ROOT/bin"
    if [ -n "$LAUNCHER_SRC_LOCAL" ]; then
      dryrun_do "cp $LAUNCHER_SRC_LOCAL $EDIKT_ROOT/bin/edikt (verify: sh -n)"
    else
      dryrun_do "curl $LAUNCHER_URL -> $EDIKT_ROOT/bin/edikt (verify: sh -n)"
    fi
    dryrun_do "chmod +x $EDIKT_ROOT/bin/edikt"
    rc=$(pick_rc_file)
    if rc_has_marker "$rc"; then
      dim "PATH entry already present in $rc (marker: $RC_MARKER)"
    else
      dryrun_do "append PATH export to $rc (marker: $RC_MARKER)"
    fi
    dryrun_do "$EDIKT_ROOT/bin/edikt install $TAG"
    dryrun_do "$EDIKT_ROOT/bin/edikt use $TAG"
    dryrun_do "write $CLAUDE_HOME_DIR/settings.json (hook dir: $EDIKT_HOOK_DIR)"
    return 0
  fi

  install_launcher || return $?
  rc=$(pick_rc_file)
  if rc_has_marker "$rc"; then
    dim "PATH entry already present in $rc"
  else
    append_path_to_rc "$rc" || return $?
    dim "added PATH entry to $rc (open a new shell to pick up)"
  fi
  run_launcher_step install "$TAG" || return $?
  run_launcher_step use "$TAG" || return $?
  write_settings_json || return $?
}

do_legacy_v04() {
  printf '%b==> Detected v0.4.x install. Migrating to versioned layout...%b\n' "$BOLD" "$RESET"
  if $DRY_RUN; then
    dryrun_do "mkdir -p $EDIKT_ROOT/bin"
    if [ -n "$LAUNCHER_SRC_LOCAL" ]; then
      dryrun_do "cp $LAUNCHER_SRC_LOCAL $EDIKT_ROOT/bin/edikt (verify: sh -n)"
    else
      dryrun_do "curl $LAUNCHER_URL -> $EDIKT_ROOT/bin/edikt (verify: sh -n)"
    fi
    dryrun_do "chmod +x $EDIKT_ROOT/bin/edikt"
    rc=$(pick_rc_file)
    if rc_has_marker "$rc"; then
      dim "PATH entry already present in $rc"
    else
      dryrun_do "append PATH export to $rc (marker: $RC_MARKER)"
    fi
    # migrate --dry-run is itself non-mutating, so we run it live even in dry-run.
    # But the launcher isn't on disk yet during a dry-run fresh path — guard.
    dryrun_do "$EDIKT_ROOT/bin/edikt migrate --dry-run"
    dryrun_do "$EDIKT_ROOT/bin/edikt install $TAG"
    dryrun_do "$EDIKT_ROOT/bin/edikt use $TAG"
    dryrun_do "write $CLAUDE_HOME_DIR/settings.json (hook dir: $EDIKT_HOOK_DIR)"
    return 0
  fi

  install_launcher || return $?
  rc=$(pick_rc_file)
  if rc_has_marker "$rc"; then
    dim "PATH entry already present in $rc"
  else
    append_path_to_rc "$rc" || return $?
    dim "added PATH entry to $rc"
  fi
  # For a mutating install, still pass --yes to migrate. Dry-run was handled above.
  run_launcher_step migrate --yes || return $?
  run_launcher_step install "$TAG" || return $?
  run_launcher_step use "$TAG" || return $?
  write_settings_json || return $?
  printf '%bMigration complete. Run %b\`edikt doctor\`%b to verify.%b\n' "$GREEN" "$BOLD" "$RESET$GREEN" "$RESET"
}

# Get the version reported by the installed Go edikt binary.
go_binary_version() {
  f="$1"
  [ -x "$f" ] || { echo ""; return 0; }
  # Take the last field ONLY when it is version-shaped. `edikt version` on a
  # binary with no active version prints "no version installed", whose last
  # field is the word "installed" — which used to reach callers as the
  # version "vinstalled" and land in user-facing error messages.
  "$f" version 2>/dev/null | head -1 | awk '
    { v = $NF; sub(/^v/, "", v)
      if (v ~ /^[0-9]+\.[0-9]+(\.[0-9]+)?([-+][0-9A-Za-z.-]+)?$/) print v }
  ' || echo ""
}

do_current_v05() {
  info "v0.6.0 layout detected at $EDIKT_ROOT"

  # Decide whether to replace the Go binary. Compare the installed binary's
  # version against the release tag being installed.
  if $DRY_RUN; then
    dim "would check: installed edikt version vs $TAG"
    dryrun_do "$EDIKT_ROOT/bin/edikt install $TAG"
    dryrun_do "$EDIKT_ROOT/bin/edikt use $TAG"
    return 0
  fi

  cur_ver=$(go_binary_version "$EDIKT_ROOT/bin/edikt")
  new_ver="${TAG#v}"

  # F-111/F-117: a version-string-only comparison here let a same-tag
  # rebuild (routine during rc/dev iteration -- the exact shape a real
  # consumer project hit) skip re-installing the launcher entirely, silently,
  # with no user-visible way to pick up the new content short of deleting the
  # binary first. Confirmed live, not theoretical. A version-string mismatch
  # still short-circuits straight to "needs update" -- no reason to pay for
  # a content check when the version already answers the question -- but a
  # MATCHING version string no longer means "current" by itself: content is
  # compared too, via the same staged download + checksum machinery
  # stage_launcher/_sha256_file already use for integrity verification.
  needs_update=0
  staged_tmp=""
  if [ -z "$new_ver" ] || [ "$new_ver" != "$cur_ver" ]; then
    needs_update=1
  else
    _content_check_tmp="$EDIKT_ROOT/bin/edikt.check.$$"
    if stage_launcher "$_content_check_tmp"; then
      if [ "$(_sha256_file "$EDIKT_ROOT/bin/edikt" 2>/dev/null)" != "$(_sha256_file "$_content_check_tmp")" ]; then
        needs_update=1
        staged_tmp="$_content_check_tmp"
      else
        rm -f "$_content_check_tmp" 2>/dev/null || true
      fi
    else
      # Could not verify content (network, checksum lookup, etc). Fail safe:
      # treat as needing an update rather than silently trusting a binary
      # whose current content is now genuinely unknown, matching this
      # function's existing NETWORK-error posture elsewhere in this branch.
      rm -f "$_content_check_tmp" 2>/dev/null || true
      warn "could not verify installed launcher content against $TAG — reinstalling to be safe"
      needs_update=1
    fi
  fi

  if [ "$needs_update" = "1" ]; then
    tmp="$EDIKT_ROOT/bin/edikt.tmp.$$"
    mkdir -p "$EDIKT_ROOT/bin" || return $EX_PERMISSION
    if [ -n "$staged_tmp" ] && [ -f "$staged_tmp" ]; then
      mv "$staged_tmp" "$tmp"
    elif ! stage_launcher "$tmp"; then
      rm -f "$tmp" 2>/dev/null || true
      return $EX_NETWORK
    fi
    # Capability preflight BEFORE placement — see preflight_settings_capability's
    # doc comment (near install_launcher). $tmp has not replaced
    # $EDIKT_ROOT/bin/edikt yet, so a failure here is a zero-mutation refusal.
    # See the note at install_launcher's own preflight call: `$?` inside
    # `if ! cmd` is the negation's status, not cmd's.
    preflight_settings_capability "$tmp"
    _rc=$?
    if [ "$_rc" -ne 0 ]; then
      rm -f "$tmp" 2>/dev/null || true
      return $_rc
    fi
    cp "$EDIKT_ROOT/bin/edikt" "$EDIKT_ROOT/bin/edikt.prev" 2>/dev/null || true
    mv "$tmp" "$EDIKT_ROOT/bin/edikt"
    info "launcher updated: $cur_ver -> $new_ver"
  else
    dim "launcher is current ($cur_ver, content verified)"
  fi

  # Second (cheap, --help-only) capability check ahead of this function's
  # own first mutation (`install "$TAG"` below). Covers the "no restaging
  # needed" branch above, where the already-placed binary was never staged
  # by THIS run and so was never checked by the block above.
  preflight_settings_capability "$EDIKT_ROOT/bin/edikt"
  _rc=$?
  if [ "$_rc" -ne 0 ]; then
    return $_rc
  fi

  # Idempotent: re-running edikt install for an already-installed tag
  # exits EX_ALREADY=3. Treat that as "already done, continue".
  if run_launcher_step install "$TAG"; then
    :
  else
    rc=$?
    if [ "$rc" -eq 3 ]; then
      dim "$TAG already installed — continuing"
    else
      return $rc
    fi
  fi
  run_launcher_step use "$TAG" || return $?
  write_settings_json || return $?
}

# ─── Main ───────────────────────────────────────────────────────────────────
printf '\n%bedikt installer%b (mode: %s, tag: %s%s)\n' "$BOLD" "$RESET" "$INSTALL_MODE" "$TAG" "$($DRY_RUN && printf ', dry-run' || true)"
printf '  EDIKT_ROOT = %s\n' "$EDIKT_ROOT"
printf '  state      = %s\n\n' "$STATE"

case "$STATE" in
  fresh_install) do_fresh_install ;;
  legacy_v04)    do_legacy_v04 ;;
  current_v05)   do_current_v05 ;;
  *)
    error "unknown state: $STATE"
    exit 1
    ;;
esac

# ─── Post-install banner ────────────────────────────────────────────────────
echo
if $DRY_RUN; then
  printf '%bDry run complete.%b No files were written, no PATH changes made.\n' "$BOLD" "$RESET"
  printf '  Remove --dry-run to install.\n\n'
else
  printf '%b%bedikt installed.%b\n' "$GREEN" "$BOLD" "$RESET"
  printf '  Version:  %s\n' "$TAG"
  printf '  Launcher: %s/bin/edikt\n' "$EDIKT_ROOT"
  printf '\n  Next: open a new shell (or source your rc) and run:\n'
  printf '    %bedikt doctor%b\n\n' "$BOLD" "$RESET"
  # / MED-13: loud banner when the user opted out of integrity checks.
  # Printed AFTER the success line so it's the last thing the user sees.
  if ! _owner_signature_required && { [ "${EDIKT_INSECURE_BANNER:-0}" = "1" ] || [ "${EDIKT_INSTALL_INSECURE:-0}" = "1" ]; }; then
    printf '%b%b⚠  INTEGRITY VERIFICATION WAS DISABLED%b\n' "$YELLOW" "$BOLD" "$RESET"
    printf '%b   EDIKT_INSTALL_INSECURE=1 was honored — the downloaded launcher\n' "$YELLOW"
    printf '   was NOT verified against a signed SHA256SUMS. TLS-only trust.\n'
    printf '   Re-install with cosign available for full verification.%b\n\n' "$RESET"
  fi
fi
exit $EX_OK

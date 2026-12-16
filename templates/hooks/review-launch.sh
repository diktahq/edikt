#!/usr/bin/env bash
# One explicit review dispatch; this library launcher is never a hook.
set -u
fail() { printf 'error: %s\n' "$*" >&2; exit 21; }
[ "${EDIKT_REVIEW_CHILD+x}" != x ] || fail 'nested review child'
host='' trigger='on-request' worktree="$PWD" lane='local' model=''
lane_supplied=0
while [ "$#" -gt 0 ]; do
    [ "$#" -ge 2 ] || fail "missing value for $1"
    case "$1" in
        --host) host="$2" ;;
        --trigger) trigger="$2" ;;
        --worktree) worktree="$2" ;;
        --lane) lane="$2"; lane_supplied=1 ;;
        --model) model="$2"; [[ "$model" =~ ^[A-Za-z0-9._:/-]{1,128}$ ]] || fail 'invalid model' ;;
        *) fail "unknown argument: $1" ;;
    esac
    shift 2
done
case "$host" in
    claude) ;;
    codex) ;;
    *) fail 'unknown host' ;;
esac
[[ "$lane" =~ ^[A-Za-z0-9._-]{1,64}$ ]] && [ "$lane" != . ] && [ "$lane" != .. ] || fail 'invalid lane'
case "$trigger" in on-request|pre-pr|phase-end|coordinator-step) ;; *) fail 'invalid trigger' ;; esac
diff_root=$(cd "$worktree" 2>/dev/null && pwd -P) || fail 'diff root unavailable'
[ "$(git -C "$diff_root" rev-parse --is-bare-repository 2>/dev/null)" = false ] || fail 'diff root is not a working repository'
common=$(git -C "$diff_root" rev-parse --git-common-dir 2>/dev/null) || fail 'git common directory unavailable'
case "$common" in /*) ;; *) common="$diff_root/$common" ;; esac
governance_root=$(cd "$common/.." 2>/dev/null && pwd -P) || fail 'governance root unavailable'
cd "$governance_root" || fail 'governance root unavailable'
prepare_args=(--trigger "$trigger" --worktree "$diff_root")
[ "$lane_supplied" -eq 0 ] || prepare_args+=(--lane "$lane")
# Same trust-gated discovery ladder as session-start.
_G="${EDIKT_ROOT:-${EDIKT_HOME:-$HOME/.edikt}}/bin/edikt"; _T="${EDIKT_HOME:-$HOME/.edikt}/state/trusted-roots.json"
_h() { command -v sha256sum >/dev/null 2>&1 && sha256sum "$1" 2>/dev/null | cut -d' ' -f1 || shasum -a 256 "$1" 2>/dev/null | cut -d' ' -f1; }
_ok() { [ -x "$1" ] || return 1; [ "$1" = "$_G" ] && return 0; grep -qF "\"$(pwd -P)\":" "$_T" 2>/dev/null && return 0; [ -x "$_G" ] || return 1; H1="$(_h "$1")"; [ -n "$H1" ] && [ "$H1" = "$(_h "$_G")" ]; }
EDIKT_BIN=''
for c in "$PWD/.edikt/bin/edikt" "$PWD/bin/edikt" "$_G"; do _ok "$c" && { EDIKT_BIN="$c"; break; }; done
[ -n "$EDIKT_BIN" ] || EDIKT_BIN=$(command -v edikt 2>/dev/null) || fail 'edikt binary absent; run /edikt:doctor'
# Make a PATH result absolute before switching into a lane.
case "$EDIKT_BIN" in /*) ;; *) EDIKT_BIN="$PWD/$EDIKT_BIN" ;; esac
# This branch stores every transient file below the issued run directory.
run_codex() {
    unset EDIKT_INVOKER
    EDIKT_INVOKER=/edikt:review "$EDIKT_BIN" review prepare "${prepare_args[@]}"
    rc=$?
    case "$rc" in
        10) ;;
        0|20|21|22|23|24) exit "$rc" ;;
        *) fail "prepare failed (exit $rc); not reviewed" ;;
    esac
    run="$governance_root/.edikt/state/review/run/$lane"
    child='' watchdog='' codex_home='' child_home='' record_needed=1
    cleanup_codex() {
        cleanup_rc=$?
        trap - EXIT
        trap '' HUP INT TERM
        [ -z "$watchdog" ] || { kill -TERM -- "-$watchdog" 2>/dev/null || :; wait "$watchdog" 2>/dev/null || :; }
        [ -z "$child" ] || { kill -KILL -- "-$child" 2>/dev/null || :; wait "$child" 2>/dev/null || :; }
        # Prepare owns a lane lease. Consume the issued run on every early
        # failure too, so the remedy can be retried immediately on this lane.
        if [ -n "$record_needed" ]; then
            EDIKT_INVOKER=/edikt:review "$EDIKT_BIN" review record --host codex --dispatch-out "$run/codex-verdict.json" --dispatch-exit 1 --lane "$lane"
            cleanup_rc=21
        fi
        # Unlink auth itself, never its target, before removing either home.
        if [ -n "$codex_home" ]; then
            rm -f -- "$codex_home/auth.json" || cleanup_rc=21
            case "$codex_home" in "$run"/.codex-home.*) rm -rf -- "$codex_home" || cleanup_rc=21 ;; *) cleanup_rc=21 ;; esac
        fi
        if [ -n "$child_home" ]; then
            case "$child_home" in "$run"/.child-home.*) rm -rf -- "$child_home" || cleanup_rc=21 ;; *) cleanup_rc=21 ;; esac
        fi
        exit "$cleanup_rc"
    }
    trap cleanup_codex EXIT
    trap 'fail "review interrupted; not reviewed"' HUP INT TERM
    [ "${CODEX_SANDBOX+x}" != x ] || fail 'not reviewed; run it outside the sandbox'
    [ -s "$run/sysprompt" ] && [ -s "$run/prompt.md" ] || fail 'review inputs missing; not reviewed'
    diff_root=$("$EDIKT_BIN" util json get "$run/run.json" diff_root) || fail 'review diff root unavailable; not reviewed'
    [[ "$diff_root" =~ ^/[A-Za-z0-9._/[:space:]:@+-]+$ ]] && [[ "$diff_root" != *$'\n'* ]] && [[ "$diff_root" != *$'\r'* ]] || fail 'invalid review diff root'
    timeout_s=$("$EDIKT_BIN" util json get "$run/run.json" timeout_s) || fail 'review timeout unavailable; not reviewed'
    case "$timeout_s" in ''|*[!0-9]*) fail 'invalid review timeout' ;; esac
    [ "${#timeout_s}" -le 6 ] && [ "$timeout_s" -gt 0 ] || fail 'invalid review timeout'
    codex_home=$(mktemp -d "$run/.codex-home.XXXXXX") || fail 'cannot isolate reviewer; not reviewed'
    child_home=$(mktemp -d "$run/.child-home.XXXXXX") || fail 'cannot isolate reviewer; not reviewed'
    if [ -z "${CODEX_API_KEY:-}" ]; then
        auth_parent="${CODEX_HOME:-$HOME/.codex}"
        [[ "$auth_parent" =~ ^[/A-Za-z0-9._[:space:]:@+-]+$ ]] && [[ "$auth_parent" != *$'\n'* ]] && [[ "$auth_parent" != *$'\r'* ]] || fail 'invalid auth directory; not reviewed'
        auth_parent=$(cd "$auth_parent" 2>/dev/null && pwd -P) || fail 'auth directory unavailable; not reviewed'
        [ -f "$auth_parent/auth.json" ] || fail 'auth.json absent; log in or set CODEX_API_KEY; not reviewed'
        ln -s "$auth_parent/auth.json" "$codex_home/auth.json" || fail 'cannot link reviewer auth; not reviewed'
    fi
    # A supplied measured model belongs to this run, never to global config.
    if [ -n "$model" ]; then printf '%s\n' "$model" > "$run/model" || fail 'cannot store review model'; fi
    if [ -f "$run/model" ]; then
        model=$(cat "$run/model") || fail 'review model unavailable'
        [[ "$model" =~ ^[A-Za-z0-9._:/-]{1,128}$ ]] || fail 'invalid review model'
    fi
    set -- exec --sandbox read-only --ephemeral --ignore-user-config -c project_doc_max_bytes=0 -o "$run/codex-verdict.json"
    [ -z "$model" ] || set -- "$@" -m "$model"
    set -- "$@" -
    dispatch_exit=127
    if command -v codex >/dev/null 2>&1; then
        set -m
        (
            set +m
            set -o pipefail
            cd "$diff_root" || exit 21
            cat "$run/sysprompt" "$run/prompt.md" | EDIKT_REVIEW_CHILD=1 CODEX_HOME="$codex_home" HOME="$child_home" codex "$@"
        ) >"$run/codex.stdout" 2>"$run/codex.stderr" &
        child=$!
        (
            set +m
            sleep "$timeout_s"
            : > "$run/codex-timed-out"
            kill -TERM -- "-$child" 2>/dev/null || :
            sleep 1
            kill -KILL -- "-$child" 2>/dev/null || :
        ) >/dev/null 2>&1 &
        watchdog=$!
        wait "$child"; dispatch_exit=$?
        if [ -f "$run/codex-timed-out" ]; then
            wait "$watchdog" 2>/dev/null || :
            dispatch_exit=124
            printf 'error: review timed out; not reviewed\n' >&2
        else
            kill -TERM -- "-$watchdog" 2>/dev/null || :
            wait "$watchdog" 2>/dev/null || :
        fi
        watchdog=''
        kill -KILL -- "-$child" 2>/dev/null || :
        child=''
        set +m
    fi
    set -- review record --host codex --dispatch-out "$run/codex-verdict.json" --dispatch-exit "$dispatch_exit" --lane "$lane"
    [ -z "$model" ] || set -- "$@" --model "$model"
    record_needed=''
    EDIKT_INVOKER=/edikt:review "$EDIKT_BIN" "$@"
    rc=$?
    case "$rc" in
        0|20|21|22|23|24) exit "$rc" ;;
        *) fail "record failed (exit $rc); not reviewed" ;;
    esac
}
[ "$host" != codex ] || run_codex
scratch=$(mktemp -d "${TMPDIR:-/tmp}/review-launch.XXXXXX") || fail 'cannot create dispatch scratch directory'
child='' watchdog=''
cleanup() {
    [ -z "$watchdog" ] || { kill "$watchdog" 2>/dev/null || :; wait "$watchdog" 2>/dev/null || :; }
    [ -z "$child" ] || { kill -KILL "$child" 2>/dev/null || :; wait "$child" 2>/dev/null || :; }
    rm -rf "$scratch"
}
trap cleanup EXIT
trap 'fail "review interrupted"' HUP INT TERM
# Non-zero results never look like a clean verdict on stdout.
show() {
    if [ "$1" -eq 0 ]; then cat "$scratch/stdout"; cat "$scratch/stderr" >&2
    else
        while IFS= read -r line || [ -n "$line" ]; do
            case "$line" in 'error: '*) printf '%s\n' "$line" >&2 ;; *) printf 'error: %s\n' "$line" >&2 ;; esac
        done < "$scratch/stdout"
        while IFS= read -r line || [ -n "$line" ]; do
            case "$line" in 'error: '*) printf '%s\n' "$line" >&2 ;; *) printf 'error: %s\n' "$line" >&2 ;; esac
        done < "$scratch/stderr"
        [ -s "$scratch/stdout" ] || [ -s "$scratch/stderr" ] || printf 'error: review exited %s\n' "$1" >&2
    fi
}
EDIKT_INVOKER=/edikt:review "$EDIKT_BIN" review prepare "${prepare_args[@]}" >"$scratch/stdout" 2>"$scratch/stderr"
rc=$?
case "$rc" in
    10) ;;
    0|20|21|22|23|24) show "$rc"; exit "$rc" ;;
    *) show "$rc"; fail "prepare failed (exit $rc); review not run" ;;
esac
run="$governance_root/.edikt/state/review/run/$lane"
[ -s "$run/sysprompt" ] && [ -s "$run/prompt.md" ] || fail 'review inputs missing'
timeout_s=$("$EDIKT_BIN" util json get "$run/run.json" timeout_s 2>/dev/null) || fail 'review timeout unavailable'
case "$timeout_s" in ''|*[!0-9]*) fail 'invalid review timeout' ;; esac
# Bound arithmetic as well as sleep: malformed state cannot disable the watchdog.
[ "${#timeout_s}" -le 6 ] && [ "$timeout_s" -gt 0 ] || fail 'invalid review timeout'
set -- -p --system-prompt "$(cat "$run/sysprompt")" \
    --allowedTools "Read(/$diff_root/**),Read(/$governance_root/**)" \
    --disallowedTools Write,Edit,Bash,Grep,Glob --safe-mode \
    --setting-sources project --output-format json --add-dir "$governance_root"
[ -z "$model" ] || set -- "$@" --model "$model"
(
    cd "$diff_root" || exit 21
    EDIKT_REVIEW_CHILD=1 exec claude "$@"
) <"$run/prompt.md" >"$scratch/dispatch.json" 2>"$scratch/dispatch.err" &
child=$!
(
    sleeper=''
    trap '[ -z "$sleeper" ] || kill "$sleeper" 2>/dev/null; exit' HUP INT TERM
    sleep "$timeout_s" & sleeper=$!
    wait "$sleeper" || exit
    : >"$scratch/timed-out"
    kill -TERM "$child" 2>/dev/null || :
    sleep 1 & sleeper=$!
    wait "$sleeper" || exit
    kill -KILL "$child" 2>/dev/null || :
) >/dev/null 2>&1 &
watchdog=$!
wait "$child"; dispatch_exit=$?
child=''
# On timeout let the watchdog finish its escalation before cleaning it up.
if [ -f "$scratch/timed-out" ]; then
    wait "$watchdog" 2>/dev/null || :; watchdog=''
    fail 'review timed out; not reviewed'
fi
kill "$watchdog" 2>/dev/null || :; wait "$watchdog" 2>/dev/null || :; watchdog=''
set -- review record --dispatch-out "$scratch/dispatch.json" --dispatch-exit "$dispatch_exit" --host "$host" --lane "$lane"
[ -z "$model" ] || set -- "$@" --model "$model"
EDIKT_INVOKER=/edikt:review "$EDIKT_BIN" "$@" >"$scratch/stdout" 2>"$scratch/stderr"
rc=$?
case "$rc" in
    0|20|21|22|23|24) show "$rc"; exit "$rc" ;;
    *) show "$rc"; fail "record failed (exit $rc); not reviewed" ;;
esac

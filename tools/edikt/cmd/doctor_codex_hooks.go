package cmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
	"github.com/diktahq/edikt/tools/edikt/internal/protectedset"
	"github.com/diktahq/edikt/tools/edikt/internal/review"
	"gopkg.in/yaml.v3"
)

var doctorAbsolutePath = regexp.MustCompile(`^/[\pL\pN\pP\pS /]*$`)
var doctorHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
var doctorVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(?:-[A-Za-z0-9.-]+)?$`)
var doctorSessionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// runCodexHooksCheck reads only. In particular it neither starts the host nor
// treats its update cache or the advisory session line as version evidence.
func runCodexHooksCheck(root, ediktRoot string, out io.Writer) (warnings int) {
	data, err := os.ReadFile(filepath.Join(root, ".edikt/config.yaml"))
	if os.IsNotExist(err) {
		return 0
	}
	var cfg struct {
		Platforms []string `yaml:"platforms"`
		Version   string   `yaml:"edikt_version"`
		Codex     struct {
			Hooks struct {
				Enabled yaml.Node `yaml:"enabled"`
			} `yaml:"hooks"`
		} `yaml:"codex"`
	}
	if err != nil || yaml.Unmarshal(data, &cfg) != nil {
		fmt.Fprintln(out, "  Codex hooks: DEGRADED (internal-error); configuration unreadable")
		return 1
	}
	if !slices.Contains(cfg.Platforms, "codex") {
		return 0
	}
	node := cfg.Codex.Hooks.Enabled
	enabled := false
	defer func() {
		if enabled {
			warnings += runCodexCheckoutCheck(root, out)
		} else {
			warnings += reportDoctorReviewRoute(root, codexhooks.ReviewContext{RunningHarness: "codex", Unattended: review.InCI()}, out)
		}
	}()
	if node.Kind != 0 && (node.Kind != yaml.ScalarNode || node.Tag != "!!bool" || node.Decode(&enabled) != nil) {
		fmt.Fprintln(out, "  Codex hooks: DEGRADED (internal-error); invalid hooks option")
		return 1
	}
	if !enabled {
		fmt.Fprintln(out, "  Codex hooks: OFF")
		return 0
	}
	checks := codexhooks.DoctorChecks{Enabled: true}
	checks.Integrity, checks.ChangedPaths = codexhooks.CheckIntegrity(root)
	drift, checkErr := codexhooks.Check(root, true)
	checks.RegistrationOK = checkErr == nil && !drift
	metadata, _ := codexhooks.InvocationMetadata(root, cfg.Version, "")
	checks.Journal = readCodexHookEvidence(root, metadata.HooksFileHash, strings.TrimPrefix(cfg.Version, "v"))
	binaryPath, binaryReason, versionMatches := observeCodexHookBinary(root, ediktRoot, cfg.Version)
	checks.BinaryReason, checks.VersionMatches = binaryReason, versionMatches
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		if home, err := os.UserHomeDir(); err == nil {
			codexHome = filepath.Join(home, ".codex")
		}
	}
	checks.TrustPresent = codexTrustPresent(root, codexHome)
	checks.CodexVersion = checks.Journal.CodexVersion
	report := codexhooks.EvaluateDoctor(checks)
	fmt.Fprintf(out, "  Codex hooks: %s", report.State)
	if report.Reason != codexhooks.DoctorOK {
		fmt.Fprintf(out, " (%s)", report.Reason)
	}
	if len(report.Paths) > 0 {
		fmt.Fprintf(out, ": %s", strings.Join(report.Paths, ", "))
	}
	fmt.Fprintln(out)
	fmt.Fprintf(out, "    %s\n", codexhooks.ShellCoverageLabel)
	if binaryPath != "" {
		fmt.Fprintf(out, "    edikt PATH: %s\n", binaryPath)
	} else {
		fmt.Fprintln(out, "    edikt PATH: unresolved")
	}
	if checks.CodexVersion == "" {
		fmt.Fprintln(out, "    Codex version: unknown (session version not measured)")
	} else {
		fmt.Fprintf(out, "    Codex version: %s (newest current SessionStart)\n", checks.CodexVersion)
	}
	if checks.Journal.Failure == codexhooks.DoctorJournalUnreadable {
		fmt.Fprintln(out, "    journal: unreadable; event evidence unknown")
	} else if !checks.Journal.Found {
		fmt.Fprintln(out, "    journal: absent; no event evidence measured")
	} else {
		fmt.Fprintf(out, "    live journal: %d project event record(s); current SessionStart=%t PreToolUse=%t\n", checks.Journal.Count, checks.Journal.SessionStart, checks.Journal.PreToolUse)
	}
	last := "none recorded in live journal"
	if !checks.Journal.Found || checks.Journal.Failure == codexhooks.DoctorJournalInvalid || checks.Journal.Failure == codexhooks.DoctorJournalUnreadable {
		last = "unknown"
	}
	if checks.Journal.LastFailure != codexhooks.DoctorOK {
		last = checks.Journal.LastFailure.String()
	}
	fmt.Fprintf(out, "    last typed failure: %s\n", last)
	if checks.Journal.Failure == codexhooks.DoctorJournalInvalid || checks.Journal.Failure == codexhooks.DoctorJournalUnreadable {
		fmt.Fprintf(out, "    journal evidence: %s\n", checks.Journal.Failure)
	}
	if report.State == codexhooks.DoctorEnforced {
		return 0
	}
	return 1
}

func insideDoctorRoot(root, path string) bool {
	r := protectedset.PathKey(filepath.Clean(root))
	p := protectedset.PathKey(filepath.Clean(path))
	return p == r || strings.HasPrefix(p, r+"/")
}

// Inspect the resolved PATH outcome, never the host's presumed PATH ladder.
// Every ancestor is checked, including sticky writable temporary directories.
func checkCodexBinaryPath(root, path string) codexhooks.DoctorReason {
	if !doctorAbsolutePath.MatchString(path) || !doctorAbsolutePath.MatchString(root) {
		return codexhooks.DoctorBinaryUnsafe
	}
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return codexhooks.DoctorBinaryUnsafe
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || insideDoctorRoot(canonicalRoot, resolved) {
		return codexhooks.DoctorBinaryUnsafe
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || info.Mode().Perm()&0022 != 0 {
		return codexhooks.DoctorBinaryUnsafe
	}
	for dir := filepath.Dir(resolved); ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
			return codexhooks.DoctorBinaryUnsafe
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	return codexhooks.DoctorOK
}

// Installation snapshots the launcher before writing this checksum receipt.
// Never confuse the tarball hash in manifest.yaml with the binary's hash.
func checkCodexBinaryReceipt(root, binary, ediktRoot string) codexhooks.DoctorReason {
	if !doctorAbsolutePath.MatchString(ediktRoot) {
		return codexhooks.DoctorReceiptMissing
	}
	path, err := hookmatch.StatePathOutsideProject(root, filepath.Join(ediktRoot, "current/SHA256SUMS"))
	if err != nil {
		return codexhooks.DoctorReceiptMissing
	}
	f, err := os.Open(path)
	if err != nil {
		return codexhooks.DoctorReceiptMissing
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	expected := ""
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 || fields[1] != "bin/edikt" {
			continue
		}
		if expected != "" || !doctorHash.MatchString(fields[0]) {
			return codexhooks.DoctorReceiptMissing
		}
		expected = fields[0]
	}
	if scanner.Err() != nil || expected == "" {
		return codexhooks.DoctorReceiptMissing
	}
	actual, err := sha256File(binary)
	if err != nil || actual != expected {
		return codexhooks.DoctorReceiptMismatch
	}
	return codexhooks.DoctorOK
}

func observeCodexHookBinary(root, ediktRoot, pin string) (string, codexhooks.DoctorReason, bool) {
	path, err := exec.LookPath("edikt")
	if err != nil {
		return "", codexhooks.DoctorBinaryMissing, false
	}
	if reason := checkCodexBinaryPath(root, path); reason != codexhooks.DoctorOK {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || !doctorAbsolutePath.MatchString(resolved) {
			resolved = ""
		}
		return resolved, reason, false
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", codexhooks.DoctorBinaryUnsafe, false
	}
	if reason := checkCodexBinaryReceipt(root, path, ediktRoot); reason != codexhooks.DoctorOK {
		return path, reason, false
	}
	// Only the path-and-receipt-verified edikt binary may answer its version.
	// No host CLI is executed and no repository command is run.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	version, err := exec.CommandContext(ctx, path, "version", "--binary").Output()
	value := strings.TrimSpace(string(version))
	return path, codexhooks.DoctorOK, err == nil && doctorVersion.MatchString(value) && doctorVersion.MatchString(pin) && strings.TrimPrefix(value, "v") == strings.TrimPrefix(pin, "v")
}

// The dependency set has no TOML parser. Scan only exact measured table
// headers and their scalar trust values. Unsupported or ambiguous forms do
// not establish trust; this reader never writes or tries to recreate hashes.
func codexTrustPresent(root, home string) bool {
	if !doctorAbsolutePath.MatchString(home) || !doctorAbsolutePath.MatchString(root) {
		return false
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	f, err := os.Open(filepath.Join(home, "config.toml"))
	if err != nil {
		return false
	}
	defer f.Close()
	wanted := map[string]string{
		"projects." + strconv.Quote(canonical): "trust_level",
		"hooks.state." + strconv.Quote(filepath.Join(canonical, codexhooks.HooksPath)+":session_start:0:0"): "trusted_hash",
		"hooks.state." + strconv.Quote(filepath.Join(canonical, codexhooks.HooksPath)+":pre_tool_use:0:0"):  "trusted_hash",
	}
	seen, trusted := map[string]bool{}, map[string]bool{}
	section := ""
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// This conservative header scanner supports the measured scalar
		// layout only. A multiline value could contain apparent table headers;
		// refusing it avoids treating text inside a string as trust state.
		if strings.Contains(line, `"""`) || strings.Contains(line, "'''") {
			return false
		}
		if strings.HasPrefix(line, "[") {
			section = ""
			if !strings.HasSuffix(line, "]") || strings.HasPrefix(line, "[[") {
				continue
			}
			section = strings.TrimSpace(line[1 : len(line)-1])
			if wanted[section] != "" {
				if seen[section] {
					return false
				}
				seen[section] = true
			}
			continue
		}
		key, raw, ok := strings.Cut(line, "=")
		if !ok || wanted[section] == "" || strings.TrimSpace(key) != wanted[section] {
			continue
		}
		if trusted[section] {
			return false
		}
		value, err := strconv.Unquote(strings.TrimSpace(raw))
		if err != nil || (wanted[section] == "trust_level" && value != "trusted") || (wanted[section] == "trusted_hash" && (!strings.HasPrefix(value, "sha256:") || !doctorHash.MatchString(strings.TrimPrefix(value, "sha256:")))) {
			return false
		}
		trusted[section] = true
	}
	return scanner.Err() == nil && len(trusted) == len(wanted)
}

// Read the live journal only; rotation can remove evidence from this view,
// which yields UNVERIFIED, never an inferred successful invocation.
func readCodexHookEvidence(root, hooksHash, version string) codexhooks.JournalEvidence {
	var evidence codexhooks.JournalEvidence
	metadata, _ := codexhooks.InvocationMetadata(root, version, "")
	if metadata.ProjectRootHash == "" {
		evidence.Failure = codexhooks.DoctorJournalUnreadable
		return evidence
	}
	path, err := hookmatch.JournalPath()
	if err == nil {
		path, err = hookmatch.StatePathOutsideProject(root, path)
	}
	if err != nil {
		evidence.Failure = codexhooks.DoctorJournalUnreadable
		return evidence
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return evidence
	}
	if err != nil {
		evidence.Failure = codexhooks.DoctorJournalUnreadable
		return evidence
	}
	defer f.Close()
	evidence.Found = true
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	latest := map[string]codexhooks.DoctorReason{}
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var record hookmatch.Record
		if json.Unmarshal(line, &record) != nil || record.Kind == "" || record.Outcome == "" || record.TS == "" {
			evidence.Failure = codexhooks.DoctorJournalInvalid
			continue
		}
		if record.ProjectRootHash != metadata.ProjectRootHash || record.Kind != hookmatch.KindHookRun {
			continue
		}
		if record.Event != "SessionStart" && record.Event != "PreToolUse" {
			continue
		}
		evidence.Count++
		failure := codexhooks.DoctorOK
		if record.Outcome != string(hookmatch.OutcomeHookRan) {
			switch record.Outcome {
			case hookmatch.SessionHooksFileStale.String():
				failure = codexhooks.DoctorHooksStale
			case hookmatch.SessionVersionMismatch.String():
				failure = codexhooks.DoctorVersionMismatch
			case hookmatch.SessionProtectedFileChanged.String():
				failure = codexhooks.DoctorProtectedChanged
			case hookmatch.SessionIntegrityRecordMissing.String():
				failure = codexhooks.DoctorIntegrityMissing
			case hookmatch.SessionInternalError.String():
				failure = codexhooks.DoctorInternalError
			default:
				failure = codexhooks.DoctorHookFailed
			}
		}
		if record.ExitCode == nil || *record.ExitCode != 0 || !doctorSessionID.MatchString(record.SessionID) {
			failure = codexhooks.DoctorHookFailed
		}
		if record.BudgetExhausted {
			failure = codexhooks.DoctorGuardReportOnly
		}
		if failure != codexhooks.DoctorOK {
			evidence.LastFailure = failure
		}
		if record.HooksFileHash != hooksHash || !doctorHash.MatchString(hooksHash) || record.EdiktVersion != version || !doctorVersion.MatchString(version) {
			continue
		}
		if record.Event == "SessionStart" && record.Hook != "session-start" || record.Event == "PreToolUse" && record.Hook != "pre-tool-use" {
			failure = codexhooks.DoctorHookFailed
		}
		latest[record.Event] = failure
		if record.Event == "SessionStart" {
			evidence.CodexVersion = ""
			if failure == codexhooks.DoctorOK && len(record.CodexVersion) <= 128 && doctorVersion.MatchString(record.CodexVersion) {
				evidence.CodexVersion = record.CodexVersion
			}
		}
	}
	if scanner.Err() != nil {
		evidence.Failure = codexhooks.DoctorJournalUnreadable
	}
	for _, event := range []string{"SessionStart", "PreToolUse"} {
		failure, exists := latest[event]
		if !exists {
			continue
		}
		if failure != codexhooks.DoctorOK && evidence.Failure == codexhooks.DoctorOK {
			evidence.Failure = codexhooks.DoctorHookFailed
			if failure == codexhooks.DoctorGuardReportOnly {
				evidence.Failure = failure
			}
		}
		if event == "SessionStart" {
			evidence.SessionStart = failure == codexhooks.DoctorOK
		} else {
			evidence.PreToolUse = failure == codexhooks.DoctorOK
		}
	}
	return evidence
}

package agentsmd_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/agentsmd"
	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
	"github.com/diktahq/edikt/tools/edikt/internal/render"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"github.com/diktahq/edikt/tools/edikt/model"
)

const start = "[edikt:agents:start]: #\n"
const end = "[edikt:agents:end]: #\n"
const anchor = "[edikt:agents:sha256]: # "

func write(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	config(t, root, 0)
	for i, status := range []string{"active", "active", "revoked"} {
		id := fmt.Sprintf("INV-%03d", i+1)
		name := id + "-test"
		statement := fmt.Sprintf("Rule %d MUST hold with Unicode é. (ref: %s)", i+1, id)
		if i == 1 {
			statement = strings.Replace(statement, "MUST hold", "MUST hold /edikt:verify", 1) + "."
		}
		write(t, root, "docs/architecture/invariants/"+name+".md", "---\nstatus: "+status+"\n---\n\n# "+id+"\n\n## Statement\n\nTest rule.\n")
		write(t, root, "docs/architecture/invariants/"+name+".edikt.yaml", fmt.Sprintf(
			"schema_version: 2\ntopic: testing\npath: docs/architecture/invariants/%s.md\nsignals: [rule]\ndirectives:\n  - text: %q\n    intent: Keep the rule visible.\n    source_excerpts:\n      - line_start: 9\n        line_end: 9\n        quote: Test rule.\n", name, statement))
	}
	return root
}

func config(t *testing.T, root string, cap int) {
	t.Helper()
	body := "platforms: [claude, codex]\n"
	if cap != 0 {
		body += fmt.Sprintf("agents_md:\n  max_block_bytes: %d\n", cap)
	}
	write(t, root, ".edikt/config.yaml", body)
}

func compile(root string, check bool) (string, error) {
	var b bytes.Buffer
	_, err := govrun.RunTwoPhase(govrun.TwoPhaseOptions{ProjectRoot: root, CheckOnly: check, NoWait: true, OnLoss: "accept", Stdout: &b, Stderr: &b}, model.RealClock{})
	return b.String(), err
}

func compiled(t *testing.T, root string) string {
	t.Helper()
	out, err := compile(root, false)
	if err != nil {
		t.Fatalf("compile: %v\n%s", err, out)
	}
	return read(t, root, "AGENTS.md")
}

func snapshot(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out[rel] = sha256.Sum256(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func splitBlock(t *testing.T, block string) (string, string) {
	t.Helper()
	if strings.Count(block, start) != 1 || strings.Count(block, end) != 1 {
		t.Fatalf("expected exactly one complete block: %s", block)
	}
	i := strings.Index(block, anchor)
	if i < 0 {
		t.Fatal("no hash anchor")
	}
	lineEnd := strings.IndexByte(block[i:], '\n') + i
	j := strings.Index(block, end)
	if lineEnd < i || j <= lineEnd {
		t.Fatal("malformed block")
	}
	return block[i+len(anchor) : lineEnd], block[lineEnd+1 : j]
}

// TestBlockDelimitersAndHash fails at twophase.go:979, which emits no block.
func TestBlockDelimitersAndHash(t *testing.T) {
	block := compiled(t, fixture(t))
	if !strings.Contains(block, "Do not edit this block: a human changes the records and recompiles.\n") {
		t.Fatal("block must assign record changes and recompilation to a human")
	}
	hash, body := splitBlock(t, block)
	if hash != render.RegionSHA(body) {
		t.Fatalf("hash %s does not cover emitted bytes", hash)
	}
	if !strings.HasPrefix(block, start+anchor) || !strings.HasSuffix(block, end) {
		t.Fatal("wrong block boundaries")
	}
}

// TestBlockMatchesCore fails at merge.go:478 / twophase.go:979: canonical
// invariants reach only the existing core, never the Codex target.
func TestBlockMatchesCore(t *testing.T) {
	root := fixture(t)
	block := compiled(t, root)
	core := read(t, root, ".claude/rules/governance.md")
	re := regexp.MustCompile(`(?m)^- (.*) \(ref: (INV-[0-9]+)\)([.!?]*)$`)
	matches := re.FindAllStringSubmatch(core, -1)
	if len(matches) != 2 {
		t.Fatalf("core must contain two active invariants, got %d\n%s", len(matches), core)
	}
	var want []string
	for _, m := range matches {
		want = append(want, "- "+m[2]+": "+m[1]+m[3])
	}
	got := regexp.MustCompile("(?m)^- INV-[0-9]+: .*$").FindAllString(block, -1)
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("invariant mismatch\nwant %q\ngot %q", want, got)
	}
	pairs, err := sidecar.Discover(root, []string{"docs/architecture/decisions", "docs/architecture/invariants", "docs/guidelines"})
	if err != nil {
		t.Fatal(err)
	}
	active := pairs[:0:0]
	for _, p := range pairs {
		excluded, _ := sidecar.StatusExcluded(p.Kind, p.ParentPath)
		if !p.Skip && !excluded {
			active = append(active, p)
		}
	}
	coreData := phaseb.CollectAmbientCore(active)
	injected, err := agentsmd.Render(coreData, 16384, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(injected, "Retired Register") {
		t.Fatal("ambient block has a register section")
	}

	if got := regexp.MustCompile("(?m)^- INV-[0-9]+: .*$").FindAllString(injected, -1); !reflect.DeepEqual(want, got) {
		t.Fatal("injected render differs from core")
	}
	if strings.Contains(block, "INV-003") || strings.Contains(block, "intent:") {
		t.Fatal("revoked invariant or intent leaked")
	}
}

// TestBlockNamesNoSlashCommand fails at twophase.go:979: no block is measured.
func TestBlockNamesNoSlashCommand(t *testing.T) {
	block := compiled(t, fixture(t))
	own := strings.Split(block, "### Invariants")[0]
	if regexp.MustCompile("/edikt:[a-z]").MatchString(own) {
		t.Fatal("block's own text names a slash command")
	}
	if strings.Contains(own, "core route") {
		t.Fatal("unshipped skill instruction")
	}
}

func TestBlockAddressesAnyAgent(t *testing.T) {
	own, _, _ := strings.Cut(compiled(t, fixture(t)), "### Invariants")
	text := strings.Join(strings.Fields(own), " ")
	for _, want := range []string{
		"## edikt governance\n",
		"`.claude/rules/governance.md`",
		"`.claude/rules/governance/<topic>.md`, each headed by `paths:` globs.",
		"If you do not load rules by path, read the matching topic file before changing a file.",
		"`/edikt:*` are slash commands of the host that provides them. Do not run or imitate them.",
		"`.agents/skills/edikt-governance-authoring/SKILL.md`",
		"it says what qualifies as an ADR, invariant or guideline, and when the right answer is to record nothing.",
	} {
		if !strings.Contains(own, want) && !strings.Contains(text, want) {
			t.Errorf("block must retain neutral instruction %q", want)
		}
	}
}

func TestCodexBlockAndRenderedSkillsAgree(t *testing.T) {
	root := fixture(t)
	block := compiled(t, root)
	if !strings.Contains(block, "`edikt-governance-authoring`") {
		t.Error("block must name edikt-governance-authoring")
	}
	if !strings.Contains(block, "edikt-review") {
		t.Error("block must name edikt-review")
	}
	paths, err := filepath.Glob(filepath.Join(root, ".agents/skills/edikt-*/SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Error("compile rendered no Codex skills")
	}
	rendered := make(map[string]bool)
	for _, path := range paths {
		rendered[filepath.Base(filepath.Dir(path))] = true
	}
	named := make(map[string]bool)
	for _, name := range regexp.MustCompile(`\bedikt-[a-z0-9]+(?:-[a-z0-9]+)*\b`).FindAllString(block, -1) {
		named[name] = true
	}
	for name := range named {
		if !rendered[name] {
			t.Errorf("block names %q, but compile did not render that Codex skill", name)
		}
	}
	for name := range rendered {
		if !named[name] {
			t.Errorf("rendered Codex skill %q is not named in the block", name)
		}
	}
}

func TestBlockHandBackDecisionOnlyAfterCompliantWork(t *testing.T) {
	block := strings.Join(strings.Fields(compiled(t, fixture(t))), " ")
	const want = "When the work needs a new or changed ADR, invariant or guideline, do the compliant part of the task first, then hand back only the decision that needs a human, written as one question."
	if !strings.Contains(block, want) {
		t.Fatalf("block must contain the approved hand-back sentence %q", want)
	}
}

// TestBlockOmitsEmptyRegister fails at twophase.go:979: no block is emitted.
func TestBlockOmitsEmptyRegister(t *testing.T) {
	if strings.Contains(compiled(t, fixture(t)), "### Retired") {
		t.Fatal("empty Register heading")
	}
}

// TestBlockOverCapFailsAndWritesNothing fails at twophase.go:979: no size
// preflight exists; compile accepts an undersized cap.
func TestBlockOverCapFailsAndWritesNothing(t *testing.T) {
	root := fixture(t)
	block := compiled(t, root)
	write(t, root, ".agents/skills/user/SKILL.md", "user skill\n")
	path := "docs/architecture/invariants/INV-001-test.edikt.yaml"
	write(t, root, path, strings.Replace(read(t, root, path), "Rule 1", "Rule X", 1))
	config(t, root, len(block)-1)
	before := snapshot(t, root)
	out, err := compile(root, false)
	want := fmt.Sprintf("AGENTS.md block is %d bytes, over agents_md.max_block_bytes (%d)", len(block), len(block)-1)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want %q, got %v\n%s", want, err, out)
	}
	if !reflect.DeepEqual(before, snapshot(t, root)) {
		t.Fatal("over-cap compile changed project bytes")
	}
}

// TestBlockAtCapPasses fails at twophase.go:979: no sized block is emitted.
func TestBlockAtCapPasses(t *testing.T) {
	root := fixture(t)
	block := compiled(t, root)
	config(t, root, len(block))
	out, err := compile(root, false)
	if err != nil {
		t.Fatalf("exact cap: %v\n%s", err, out)
	}
	if got := read(t, root, "AGENTS.md"); got != block {
		t.Fatal("block was truncated or altered")
	}
	if !strings.Contains(out, fmt.Sprintf("AGENTS.md block: %d bytes of %d (agents_md.max_block_bytes)", len(block), len(block))) {
		t.Fatal("size line missing")
	}
}

// TestBlockHashMismatchRefused fails at twophase.go:333: existing block is
// never verified before compile writes.
func TestBlockHashMismatchRefused(t *testing.T) {
	root := fixture(t)
	block := compiled(t, root)
	write(t, root, "AGENTS.md", strings.Replace(block, "hard constraints", "hard constraintS", 1))
	path := "docs/architecture/invariants/INV-001-test.edikt.yaml"
	write(t, root, path, strings.Replace(read(t, root, path), "Rule 1", "Rule X", 1))
	before := snapshot(t, root)
	_, err := compile(root, false)
	if err == nil || !strings.Contains(err.Error(), "AGENTS.md") || !strings.Contains(err.Error(), "hash mismatch") {
		t.Fatalf("expected hash mismatch: %v", err)
	}
	if !reflect.DeepEqual(before, snapshot(t, root)) {
		t.Fatal("integrity failure wrote files")
	}
}

// TestBlockRecreatedAfterDelete fails at twophase.go:979: compile emits no block.
func TestBlockRecreatedAfterDelete(t *testing.T) {
	root := fixture(t)
	first := compiled(t, root)
	if err := os.Remove(filepath.Join(root, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if got := compiled(t, root); got != first {
		t.Fatal("recreated block differs")
	}
}

// TestBlockDeterministic fails at twophase.go:979: no block is emitted.
func TestBlockDeterministic(t *testing.T) {
	root := fixture(t)
	first := compiled(t, root)
	p := filepath.Join(root, "AGENTS.md")
	old := time.Unix(1000, 0)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := compiled(t, root); got != first {
		t.Fatal("non-deterministic block")
	}
	after, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(after.ModTime()) {
		t.Fatal("unchanged file was rewritten")
	}
}

// TestBlockCreatesFileWhenAbsent fails at twophase.go:979: no block is emitted.
func TestBlockCreatesFileWhenAbsent(t *testing.T) {
	block := compiled(t, fixture(t))
	hash, body := splitBlock(t, block)
	if block != start+anchor+hash+"\n"+body+end {
		t.Fatal("absent file contains bytes outside block")
	}
}

// TestBlockInsertedAtTopKeepsUserBytes fails at twophase.go:979: user file
// receives no block.
func TestBlockInsertedAtTopKeepsUserBytes(t *testing.T) {
	for _, user := range []string{"", "# My project\r\n\nUnicode é\x00trailer"} {
		t.Run(fmt.Sprintf("bytes-%d", len(user)), func(t *testing.T) {
			root := fixture(t)
			write(t, root, "AGENTS.md", user)
			full := compiled(t, root)
			if !strings.HasPrefix(full, start) || !strings.HasSuffix(full, "\n\n"+user) {
				t.Fatalf("user bytes or placement changed: %q", full)
			}
			block := strings.TrimSuffix(full, "\n"+user)
			splitBlock(t, block)
		})
	}
}

// TestBlockRewrittenInPlace fails at twophase.go:979: no block is emitted.
func TestBlockRewrittenInPlace(t *testing.T) {
	root := fixture(t)
	block := compiled(t, root)
	prefix, suffix := "user preface\r\n", "\nuser tail\x00"
	write(t, root, "AGENTS.md", prefix+block+suffix)
	path := "docs/architecture/invariants/INV-001-test.edikt.yaml"
	write(t, root, path, strings.Replace(read(t, root, path), "Unicode é", "Unicode Ω", 1))
	got := compiled(t, root)
	if !strings.HasPrefix(got, prefix+start) || !strings.HasSuffix(got, end+suffix) || !strings.Contains(got, "Unicode Ω") {
		t.Fatalf("in-place replacement failed: %q", got)
	}
}

// TestBlockCheckComparesWithoutWriting fails at twophase.go:788: only the
// existing target participates in freshness.
func TestBlockCheckComparesWithoutWriting(t *testing.T) {
	root := fixture(t)
	compiled(t, root)
	if out, err := compile(root, true); err != nil {
		t.Fatalf("fresh check: %v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(root, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, root)
	out, err := compile(root, true)
	if err == nil || !strings.Contains(err.Error()+out, "AGENTS.md") {
		t.Fatalf("missing block not stale: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(before, snapshot(t, root)) {
		t.Fatal("check wrote files")
	}
}

// TestBlockMalformedRefused fails at twophase.go:333: malformed regions are
// ignored. Each malformed case must leave the whole tree unchanged.
func TestBlockMalformedRefused(t *testing.T) {
	for _, kind := range []string{"duplicate", "no-end", "no-anchor", "bad-anchor", "orphan-end", "reversed"} {
		t.Run(kind, func(t *testing.T) {
			root := fixture(t)
			block := compiled(t, root)
			switch kind {
			case "duplicate":
				block += block
			case "no-end":
				block = strings.TrimSuffix(block, end)
			case "no-anchor":
				block = regexp.MustCompile("(?m)^\\[edikt:agents:sha256\\]: # .*\n").ReplaceAllString(block, "")
			case "bad-anchor":
				block = strings.Replace(block, anchor, anchor+"x", 1)
			case "orphan-end":
				block = end
			case "reversed":
				block = end + start
			}
			write(t, root, "AGENTS.md", block)
			before := snapshot(t, root)
			_, err := compile(root, false)
			if err == nil || !strings.Contains(err.Error(), "AGENTS.md") {
				t.Fatalf("accepted malformed block: %v", err)
			}
			if !reflect.DeepEqual(before, snapshot(t, root)) {
				t.Fatal("malformed block compile wrote files")
			}
		})
	}
}

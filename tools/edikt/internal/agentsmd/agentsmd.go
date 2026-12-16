// Package agentsmd renders and preserves the root managed instruction block.
package agentsmd

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
	"github.com/diktahq/edikt/tools/edikt/internal/render"
)

const (
	start  = "[edikt:agents:start]: #"
	end    = "[edikt:agents:end]: #"
	anchor = "[edikt:agents:sha256]: # "
)

var hashPattern = regexp.MustCompile("^[0-9a-f]{64}$")

// Render produces the mandatory block in full or fails with its measured size.
func Render(core phaseb.AmbientCore, cap int, hooksEnabled bool) (string, error) {
	block, err := render.RenderAgents(render.AgentsView{
		HooksEnabled: hooksEnabled,
		HostDir:      adapter.HostDir, Invariants: core.Invariants,
		SkillOnlyRoutes: core.SkillOnlyRoutes,
		SkillRoutePath:  filepath.ToSlash(filepath.Join(adapter.HostDir, "skills", "<topic>", "SKILL.md")),
	})
	if err != nil {
		return "", err
	}
	if len(block) > cap {
		return "", fmt.Errorf("AGENTS.md block is %d bytes, over agents_md.max_block_bytes (%d)", len(block), cap)
	}
	return block, nil
}

// File holds the exact bytes to compare or write after the main merge succeeds.
type File struct {
	path       string
	before     string
	after      string
	BlockBytes int
	mode       os.FileMode
	remove     bool
}

// Prepare verifies the live block before rendering and preserves every user byte.
func Prepare(root string, core phaseb.AmbientCore, cap int, hooksEnabled bool) (*File, error) {
	path := filepath.Join(root, "AGENTS.md")
	mode := os.FileMode(0644)
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("AGENTS.md must be a regular file")
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("AGENTS.md: %w", err)
	}
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read AGENTS.md: %w", err)
	}
	original := string(b)
	lo, hi, found, err := region(original)
	if err != nil {
		return nil, err
	}
	block, err := Render(core, cap, hooksEnabled)
	if err != nil {
		return nil, err
	}
	after := block
	switch {
	case found:
		after = original[:lo] + block + original[hi:]
	case info != nil:
		after = block + "\n" + original
	}
	return &File{path: path, before: original, after: after, BlockBytes: len(block), mode: mode}, nil
}

// Stale reports a missing or differing block without changing the user file.
func (f *File) Stale() bool { return f.remove || f.before != f.after }

// Write uses an adjacent temporary file and avoids touching unchanged output.
func (f *File) Write() error {
	if !f.Stale() {
		return nil
	}
	if f.remove {
		if err := os.Remove(f.path); err != nil {
			return fmt.Errorf("remove %s: %w", f.path, err)
		}
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".agents-md-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", f.path, err)
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(f.mode); err != nil {
		tmp.Close()
		return fmt.Errorf("chmod %s: %w", f.path, err)
	}
	if _, err := tmp.WriteString(f.after); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", f.path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", f.path, err)
	}
	if err := os.Rename(tmp.Name(), f.path); err != nil {
		return fmt.Errorf("replace %s: %w", f.path, err)
	}
	return nil
}

// region returns the actual byte bounds only after verifying the inline anchor.
func region(s string) (lo, hi int, found bool, err error) {
	// Count whole marker lines, accepting CRLF without normalising hashed bytes.
	var starts, ends, anchors []int
	offset := 0
	for _, line := range strings.SplitAfter(s, "\n") {
		text := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		switch {
		case text == start:
			starts = append(starts, offset)
		case text == end:
			ends = append(ends, offset)
		case strings.HasPrefix(text, "[edikt:agents:sha256]: #"):
			anchors = append(anchors, offset)
		}
		offset += len(line)
	}
	if len(starts) == 0 && len(ends) == 0 && len(anchors) == 0 {
		return 0, 0, false, nil
	}
	bad := func(cause string) (int, int, bool, error) {
		return 0, 0, false, fmt.Errorf("AGENTS.md: %s; delete the block and recompile", cause)
	}
	if len(starts) != 1 || len(ends) != 1 {
		return bad(fmt.Sprintf("malformed block: %d start markers, %d end markers", len(starts), len(ends)))
	}
	lo = starts[0]
	endStart := ends[0]
	if endStart < lo {
		return bad("end marker precedes start marker")
	}
	if len(anchors) != 1 {
		return bad("block must contain exactly one sha256 anchor")
	}
	anchorStart := anchors[0]
	startEnd := strings.IndexByte(s[lo:], '\n') + lo + 1
	if startEnd <= lo || anchorStart != startEnd || anchorStart >= endStart {
		return bad("sha256 anchor must follow start marker")
	}
	anchorEnd := strings.IndexByte(s[anchorStart:], '\n') + anchorStart
	if anchorEnd < anchorStart || anchorEnd >= endStart {
		return bad("malformed sha256 anchor")
	}
	line := strings.TrimSuffix(s[anchorStart:anchorEnd], "\r")
	if !strings.HasPrefix(line, anchor) {
		return bad("malformed sha256 anchor")
	}
	hash := strings.TrimPrefix(line, anchor)
	if !hashPattern.MatchString(hash) {
		return bad("malformed sha256 anchor")
	}
	if render.RegionSHA(s[anchorEnd+1:endStart]) != hash {
		return bad("hash mismatch")
	}
	hi = endStart + len(end)
	if hi < len(s) && s[hi] == '\r' {
		hi++
	}
	if hi < len(s) && s[hi] == '\n' {
		hi++
	}
	return lo, hi, true, nil
}

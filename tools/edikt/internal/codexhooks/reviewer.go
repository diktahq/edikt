package codexhooks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/diktahq/edikt/tools/edikt/internal/ediktpaths"
)

// ReviewerAgentPath is the single project-relative generated definition.
const ReviewerAgentPath = ".codex/agents/edikt-reviewer.toml"

const reviewerMarker = "# edikt:generated sha256:"

// RenderReviewerAgent reads the same installed template used for agent
// installation. No reviewer prose is embedded in the binary. Only the captured
// name, description and developer_instructions fields are emitted; sandbox and
// model settings are inherited from the invoking session.
func RenderReviewerAgent(root string) ([]byte, error) {
	path, err := ediktpaths.ResolveTemplate(root, "agents/edikt-reviewer.md")
	if err != nil {
		return nil, fmt.Errorf("%s: shared reviewer template: %w", ReviewerAgentPath, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read shared reviewer template: %w", err)
	}
	body := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(body, "---\n") {
		return nil, fmt.Errorf("%s: shared reviewer template has no frontmatter", ReviewerAgentPath)
	}
	_, body, ok := strings.Cut(body[4:], "\n---\n")
	if !ok || strings.TrimSpace(body) == "" || len(body) > 4096 || !utf8.ValidString(body) {
		return nil, fmt.Errorf("%s: shared reviewer template needs closed frontmatter and a UTF-8 body of 1-4096 bytes", ReviewerAgentPath)
	}
	// JSON string escaping is valid in a TOML basic string, including newlines,
	// quotes, backslashes and control characters. Avoid Go-only \x escapes.
	instructions, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode reviewer instructions: %w", err)
	}
	// TOML also forbids a literal DEL character, which JSON leaves unescaped.
	instructions = bytes.ReplaceAll(instructions, []byte{0x7f}, []byte(`\u007f`))
	payload := []byte("name = \"edikt-reviewer\"\ndescription = \"Governance reviewer; inherits the session sandbox and model.\"\ndeveloper_instructions = " + string(instructions) + "\n")
	return append([]byte(reviewerMarker+contentHash(payload)+"\n"), payload...), nil
}

// CheckReviewerAgent reports reconciliation drift without writing anything.
// route must already be resolved. Ownership faults are errors, never drift.
func CheckReviewerAgent(root, route string) (bool, error) {
	project, err := openProject(root)
	if err != nil {
		return false, err
	}
	defer project.Close()
	change, err := prepareReviewer(project, root, route)
	return change.stale(), err
}

// CompileReviewerAgent reconciles the declared path, including owned removal
// on the launcher route. Callers serialize this with the other compile outputs.
func CompileReviewerAgent(root, route string) error {
	project, err := openProject(root)
	if err != nil {
		return err
	}
	defer project.Close()
	change, err := prepareReviewer(project, root, route)
	if err != nil || !change.stale() {
		return err
	}
	if change.after == nil {
		return project.Remove(ReviewerAgentPath)
	}
	if err := project.MkdirAll(".codex/agents", 0755); err != nil {
		return fmt.Errorf("create reviewer directory: %w", err)
	}
	temp, err := stage(project, change)
	if err != nil {
		return err
	}
	defer project.Remove(temp)
	if err := project.Rename(temp, ReviewerAgentPath); err != nil {
		return fmt.Errorf("replace %s: %w", ReviewerAgentPath, err)
	}
	return nil
}

func prepareReviewer(project *os.Root, root, route string) (fileChange, error) {
	change := fileChange{path: ReviewerAgentPath, mode: 0644}
	bad := func(reason string) (fileChange, error) {
		return change, &OwnershipError{ReviewerAgentPath, reason}
	}
	if route != "subagent" && route != "launcher" {
		return change, fmt.Errorf("%s: unresolved review route %q", ReviewerAgentPath, route)
	}
	for _, dir := range []string{".codex", ".codex/agents"} {
		info, err := project.Lstat(dir)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return change, fmt.Errorf("inspect %s: %w", ReviewerAgentPath, err)
		}
		if !info.IsDir() {
			if route == "launcher" && dir == ".codex" {
				return change, nil // no owned artifact can be established here
			}
			return bad(dir + " must be a regular directory")
		}
	}
	info, err := project.Lstat(ReviewerAgentPath)
	if err != nil && !os.IsNotExist(err) {
		return change, fmt.Errorf("inspect %s: %w", ReviewerAgentPath, err)
	}
	if os.IsNotExist(err) {
		err = nil
		info = nil
	}
	if info != nil {
		if !info.Mode().IsRegular() {
			return bad("must be a regular file")
		}
		change.before, err = regularBytes(project, ReviewerAgentPath)
		if err != nil {
			return bad(err.Error())
		}
		change.exists, change.mode = true, info.Mode().Perm()
		line, payload, _ := bytes.Cut(change.before, []byte("\n"))
		if !bytes.HasPrefix(line, []byte(reviewerMarker)) {
			if route == "launcher" {
				change.after = change.before // user-owned; never adopt or remove
				return change, nil
			}
			return bad("missing edikt marker")
		}
		hash := strings.TrimPrefix(string(line), reviewerMarker)
		if !hashPattern.MatchString(hash) || len(payload) == 0 || hash != contentHash(payload) {
			return bad("content hash mismatch")
		}
	}
	if route == "subagent" {
		change.after, err = RenderReviewerAgent(root)
	}
	return change, err
}

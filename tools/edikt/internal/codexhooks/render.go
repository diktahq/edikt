// Package codexhooks renders and reconciles the project's owned hooks file.
package codexhooks

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/diktahq/edikt/tools/edikt/internal/protectedset"
)

const (
	// HooksPath is the project-relative registration file.
	HooksPath = protectedset.HooksPath
	// MarkerPath is separate because the host rejects extra registration keys.
	MarkerPath = ".codex/hooks.json.edikt"
)

type hookCommand struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

type hookGroup struct {
	Matcher string        `json:"matcher"`
	Hooks   []hookCommand `json:"hooks"`
}

// Struct fields pin the order as well as the complete event and command set.
type hooksFile struct {
	Hooks struct {
		SessionStart []hookGroup `json:"SessionStart"`
		PreToolUse   []hookGroup `json:"PreToolUse"`
	} `json:"hooks"`
}

type ownershipMarker struct {
	Owner  string `json:"owner"`
	SHA256 string `json:"sha256"`
}

// Render returns the same registration bytes for every project and invocation.
// It uses only fields accepted in the captured host probe.
func Render() ([]byte, error) {
	var file hooksFile
	file.Hooks.SessionStart = []hookGroup{{
		Matcher: ".*",
		Hooks:   []hookCommand{{"command", "edikt hook run session-start --host codex", 10}},
	}}
	file.Hooks.PreToolUse = []hookGroup{{
		Matcher: "^(apply_patch|Edit|Write)$",
		Hooks:   []hookCommand{{"command", "edikt hook run pre-tool-use --host codex", 10}},
	}}
	return marshal(file)
}

func renderMarker(content []byte) ([]byte, error) {
	return marshal(ownershipMarker{Owner: "edikt", SHA256: contentHash(content)})
}

func contentHash(content []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(content))
}

func marshal(value any) ([]byte, error) {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("render hooks: %w", err)
	}
	return append(b, '\n'), nil
}

package adapter

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

var reviewHost = regexp.MustCompile(`^claude$`)

// ReviewEnvelope extracts the measured host reply. The caller hands the bytes
// to the ordinary verdict validator; transport success is never a verdict.
func ReviewEnvelope(host string, data []byte) ([]byte, error) {
	if host == "codex" {
		return codexReview(data)
	}
	if !reviewHost.MatchString(host) {
		return nil, errors.New("host not supported yet")
	}
	var envelope struct {
		Reply   string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, errors.New("invalid review output envelope")
	}
	if envelope.IsError || strings.TrimSpace(envelope.Reply) == "" {
		return nil, errors.New("review output envelope has no successful reply")
	}
	return []byte(envelope.Reply), nil
}

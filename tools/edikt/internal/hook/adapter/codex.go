package adapter

import (
	"encoding/json"
	"errors"
)

// codexReview passes the output file itself to the shared verdict validator.
// This transport has no envelope and never supplies a source label.
func codexReview(data []byte) ([]byte, error) {
	if len(data) == 0 || !json.Valid(data) {
		return nil, errors.New("no verdict: absent, empty or invalid review output")
	}
	return data, nil
}

// CodexHost selects the interactive hook wire protocol.
const CodexHost = "codex"

// DefaultHost is the existing hook host, distinct from a process spawn target.
var DefaultHost = HostID[:len(HostID)-len("-code")]

// ValidHost closes the dispatch selector over the supported hook protocols.
func ValidHost(host string) bool {
	return host == "" || host == DefaultHost || host == CodexHost
}

// ParseCodex decodes only vocabulary present in retained hook captures.
func ParseCodex(raw []byte) (Payload, error) {
	p := Payload{raw: raw, present: map[string]bool{}}
	if len(trimSpace(raw)) == 0 {
		return p, nil
	}
	var wire struct {
		Event          string         `json:"hook_event_name"`
		SessionID      string         `json:"session_id"`
		TurnID         string         `json:"turn_id"`
		Cwd            string         `json:"cwd"`
		Source         string         `json:"source"`
		ToolName       string         `json:"tool_name"`
		ToolInput      map[string]any `json:"tool_input"`
		TranscriptPath string         `json:"transcript_path"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return Payload{}, err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return Payload{}, err
	}
	if keys == nil {
		return Payload{}, errors.New("hook payload must be an object")
	}
	p.Event, p.SessionID, p.TurnID = wire.Event, wire.SessionID, wire.TurnID
	p.Cwd, p.Source, p.ToolName = wire.Cwd, wire.Source, wire.ToolName
	p.ToolInput, p.TranscriptPath = wire.ToolInput, wire.TranscriptPath
	for field, key := range map[string]string{
		"Event": "hook_event_name", "SessionID": "session_id", "TurnID": "turn_id",
		"Cwd": "cwd", "Source": "source", "ToolName": "tool_name",
		"ToolInput": "tool_input", "TranscriptPath": "transcript_path",
	} {
		_, p.present[field] = keys[key]
	}
	p.Command, p.present["Command"] = p.Field("command")
	return p, nil
}

// EncodeCodex refuses any response that cannot be represented by the two
// observed supported shapes. In particular Text never bypasses serialization.
func EncodeCodex(event string, r Response) ([]byte, error) {
	if r.IsZero() {
		return nil, nil
	}
	if r.Block || r.ContinueTrue || r.Text != "" || r.NoTrailingNewline || (r.Message != "" && event != "SessionStart") {
		return nil, errors.New("unsupported hook response")
	}
	var output any
	switch event {
	case "SessionStart":
		if (r.Context == "" && r.Message == "") || r.Decision != DecisionUnset || r.Reason != "" {
			return nil, errors.New("unsupported session response")
		}
		if r.Context != "" {
			output = struct {
				Event   string `json:"hookEventName"`
				Context string `json:"additionalContext"`
			}{event, r.Context}
		}
	case "PreToolUse":
		if r.Decision != DecisionDeny || r.Reason == "" || r.Context != "" {
			return nil, errors.New("unsupported permission response")
		}
		output = struct {
			Event    string `json:"hookEventName"`
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		}{event, string(r.Decision), r.Reason}
	default:
		return nil, errors.New("unsupported hook event")
	}
	return json.Marshal(struct {
		Message string `json:"systemMessage,omitempty"`
		Output  any    `json:"hookSpecificOutput,omitempty"`
	}{r.Message, output})
}

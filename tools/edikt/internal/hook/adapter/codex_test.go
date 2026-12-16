package adapter_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/hook"
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
)

func TestCodexOutputsOnlySupportedShapes(t *testing.T) {
	for _, tc := range []struct {
		event    string
		response adapter.Response
		want     string
	}{
		{"SessionStart", adapter.Response{Context: "hello"}, `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"hello"}}`},
		{"SessionStart", adapter.Response{Message: "status"}, `{"systemMessage":"status"}`},
		{"SessionStart", adapter.Response{Message: "status", Context: "hello"}, `{"systemMessage":"status","hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"hello"}}`},
		{"PreToolUse", adapter.Response{Decision: adapter.DecisionDeny, Reason: "protected"}, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"protected"}}`},
	} {
		got, err := adapter.EncodeCodex(tc.event, tc.response)
		var actual, expected map[string]any
		parseErr := json.Unmarshal(got, &actual)
		wantErr := json.Unmarshal([]byte(tc.want), &expected)
		if err != nil || parseErr != nil || wantErr != nil || !reflect.DeepEqual(actual, expected) {
			t.Fatalf("%s: %s, %v", tc.event, got, err)
		}
	}
}

func TestCodexDecodesObservedPayloads(t *testing.T) {
	root := "../../../../.."
	base := filepath.Join(root, "docs/internal/reviews/2026-11-01-interactive-codex-probes/logs/project-json")
	for _, event := range []string{"SessionStart", "PreToolUse"} {
		raw, err := os.ReadFile(filepath.Join(base, event+".payload.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		count, patches := 0, 0
		for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
			var wire map[string]any
			if err := json.Unmarshal(line, &wire); err != nil {
				t.Fatal(err)
			}
			p, err := adapter.ParseCodex(line)
			if err != nil {
				t.Fatal(err)
			}
			if p.Event != wire["hook_event_name"] || p.SessionID != wire["session_id"] || p.Cwd != wire["cwd"] {
				t.Fatalf("lost observed fields: %+v", p)
			}
			if v, ok := wire["turn_id"]; ok {
				if p.TurnID != v || !p.Present("TurnID") {
					t.Fatal("lost turn")
				}
			}
			if v, ok := wire["source"]; ok {
				if p.Source != v || !p.Present("Source") {
					t.Fatal("lost source")
				}
			}
			if p.ToolName == "apply_patch" {
				patches++
				command := wire["tool_input"].(map[string]any)["command"]
				if p.Command != command || !p.Present("Command") {
					t.Fatal("lost patch command")
				}
			}
			count++
		}
		if count == 0 || (event == "PreToolUse" && patches == 0) {
			t.Fatal("no captured subject")
		}
	}
	p, err := adapter.ParseCodex([]byte("{}"))
	if err != nil || p.Present("TurnID") || p.Present("Command") {
		t.Fatal("invented field")
	}
}

func dispatch(t *testing.T, raw string, h hook.Handler) (string, []hookmatch.Record, int) {
	t.Helper()
	reg := hook.NewRegistry()
	reg.RegisterForHost(adapter.CodexHost, "fixture", h)
	var out bytes.Buffer
	var records []hookmatch.Record
	code := hook.Dispatch(hook.Options{Name: "fixture", Host: adapter.CodexHost, Event: "PreToolUse", Registry: reg, Stdin: strings.NewReader(raw), Stdout: &out, Journal: func(r hookmatch.Record) error { records = append(records, r); return nil }})
	return out.String(), records, code
}

func TestInternalFailureExitsZeroAndJournals(t *testing.T) {
	for _, raw := range []string{"{", "null", "[]", "1", strings.Repeat("x", 1<<20)} {
		out, records, code := dispatch(t, raw, func(*hook.Invocation) hook.Result { t.Fatal("invalid payload ran"); return hook.Result{} })
		if code != 0 || out != "" || len(records) != 1 || records[0].Outcome != string(hookmatch.OutcomePayloadUnparseable) {
			t.Fatalf("%d %q %+v", code, out, records)
		}
	}
}

func TestNoOutputCodexFailsOpenOn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("EDIKT_HOME", filepath.Join(home, ".edikt"))
	t.Setenv("EDIKT_ROOT", "")
	responses := []adapter.Response{
		{Decision: adapter.DecisionAsk, Reason: "ask"}, {Block: true, Reason: "stop"},
		{Text: "{\"unknown\":true}"}, {Message: "unsupported"}, {ContinueTrue: true},
		{Decision: adapter.DecisionAllow}, {Decision: adapter.DecisionDeny},
		{Decision: adapter.DecisionDeny, Reason: "ok", Text: "bad"},
	}
	for _, r := range responses {
		for _, event := range []string{"SessionStart", "PreToolUse", "Stop"} {
			out, err := adapter.EncodeCodex(event, r)
			if event == "SessionStart" && r == (adapter.Response{Message: "unsupported"}) {
				var payload map[string]any
				if err != nil || json.Unmarshal(out, &payload) != nil || len(payload) != 1 || payload["systemMessage"] != r.Message {
					t.Fatalf("session status not accepted: %s %v", out, err)
				}
				continue
			}
			if err == nil || len(out) != 0 {
				t.Fatalf("unsafe response %s %+v: %s %v", event, r, out, err)
			}
		}
		out, records, code := dispatch(t, "{}", func(*hook.Invocation) hook.Result { return hook.Result{Response: r} })
		if out != "" || code != 0 || len(records) != 1 || records[0].Outcome != string(hookmatch.OutcomePanicRecovered) {
			t.Fatalf("unsafe dispatch %q %d %+v", out, code, records)
		}
	}
	// Fault inputs against every registered handler for this host.
	for _, name := range []string{"session-start", "pre-tool-use"} {
		for _, raw := range []string{"", "{", strings.Repeat("x", 1<<20)} {
			var out bytes.Buffer
			var records []hookmatch.Record
			code := hook.Dispatch(hook.Options{Name: name, Host: adapter.CodexHost, Stdin: strings.NewReader(raw), Stdout: &out, Journal: func(r hookmatch.Record) error { records = append(records, r); return nil }})
			if code != 0 || len(records) != 1 {
				t.Fatalf("%s fault: %d %s %+v", name, code, out.String(), records)
			}
			if name == "session-start" && out.Len() != 0 {
				var payload map[string]string
				if err := json.Unmarshal(out.Bytes(), &payload); err != nil || len(payload) != 1 {
					t.Fatalf("invalid session fault response: %s (%v)", &out, err)
				}
				message := payload["systemMessage"]
				reason := strings.TrimSuffix(strings.TrimPrefix(message, "edikt: DEGRADED ("), ")")
				outcome, ok := hookmatch.ParseSessionOutcome(reason)
				if !ok || outcome == hookmatch.SessionRan || message != "edikt: DEGRADED ("+reason+")" {
					t.Fatalf("session fault claimed success or emitted an unsafe reason: %q", message)
				}
			} else if out.Len() != 0 {
				t.Fatalf("%s fault emitted output: %s", name, &out)
			}
		}
	}
}

func TestCodexSystemMessageRejectedOutsideSessionStart(t *testing.T) {
	for _, event := range []string{"PreToolUse", "PostToolUse", "Stop", "UserPromptSubmit", "SessionEnd", "SubagentStart", "SubagentStop", "", "Unknown"} {
		out, err := adapter.EncodeCodex(event, adapter.Response{Message: "status"})
		if err == nil || len(out) != 0 {
			t.Fatalf("%s accepted systemMessage: %s %v", event, out, err)
		}
	}
}

func TestHandlerPanicRecoversExitZero(t *testing.T) {
	out, records, code := dispatch(t, "{}", func(*hook.Invocation) hook.Result { panic("forced") })
	if code != 0 || out != "" || len(records) != 1 || records[0].Outcome != string(hookmatch.OutcomePanicRecovered) || records[0].ExitCode == nil || *records[0].ExitCode != 0 {
		t.Fatalf("%d %q %+v", code, out, records)
	}
}

func TestCodexFaultExitSuppressesDeny(t *testing.T) {
	out, records, code := dispatch(t, "{}", func(*hook.Invocation) hook.Result {
		return hook.Result{ExitCode: 2, Response: adapter.Response{Decision: adapter.DecisionDeny, Reason: "must not escape a fault"}}
	})
	if out != "" || code != 0 || len(records) != 1 || records[0].Outcome != string(hookmatch.OutcomePanicRecovered) {
		t.Fatalf("%q %d %+v", out, code, records)
	}
}

func TestCodexLargePayload(t *testing.T) {
	raw, err := json.Marshal(map[string]any{"tool_input": map[string]any{"command": strings.Repeat("x", 1<<20)}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := adapter.ParseCodex(raw)
	if err != nil || len(p.Command) != (1<<20) || !p.Present("Command") {
		t.Fatalf("large decode: %d %v", len(p.Command), err)
	}
}

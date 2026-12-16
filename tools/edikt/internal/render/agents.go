package render

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"
	"text/template"

	"github.com/diktahq/edikt/tools/edikt/internal/compile"
)

//go:embed templates/agents.md.tmpl
var agentsTmplSrc string

// AgentsView supplies already-selected ambient rules.
type AgentsView struct {
	HooksEnabled    bool
	HostDir         string
	Invariants      []compile.Rule
	SkillOnlyRoutes []string
	SkillRoutePath  string
}

// RenderAgents renders first, then hashes the emitted body, never a model of it.
func RenderAgents(v AgentsView) (string, error) {
	v.Invariants = append([]compile.Rule(nil), v.Invariants...)
	for i := range v.Invariants {
		r := &v.Invariants[i]
		suffix := " (ref: " + r.Source + ")"
		tagStart := strings.LastIndex(r.Text, suffix)
		if tagStart < 0 || strings.Trim(r.Text[tagStart+len(suffix):], ".!?") != "" {
			return "", fmt.Errorf("ambient rule %q lacks its source tail", r.Source)
		}
		r.Text = r.Text[:tagStart] + r.Text[tagStart+len(suffix):]
	}
	tmpl, err := template.New("agents").Parse(agentsTmplSrc)
	if err != nil {
		return "", fmt.Errorf("parse AGENTS.md template: %w", err)
	}
	var b bytes.Buffer
	if err := tmpl.Execute(&b, v); err != nil {
		return "", fmt.Errorf("render AGENTS.md: %w", err)
	}
	out := b.String()
	const prefix = "[edikt:agents:sha256]: # "
	anchorStart := strings.Index(out, prefix)
	if anchorStart < 0 {
		return "", fmt.Errorf("AGENTS.md template has no hash anchor")
	}
	bodyStart := strings.IndexByte(out[anchorStart:], '\n') + anchorStart + 1
	bodyEnd := strings.LastIndex(out, "[edikt:agents:end]: #")
	if bodyEnd < bodyStart {
		return "", fmt.Errorf("AGENTS.md template has malformed region")
	}
	return out[:anchorStart] + prefix + RegionSHA(out[bodyStart:bodyEnd]) + out[bodyStart-1:], nil
}

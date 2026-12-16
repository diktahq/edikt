package render

import (
	"bytes"
	_ "embed"
	"fmt"
	"text/template"
)

//go:embed templates/codex-skill-governance-authoring.md.tmpl
var codexAuthoringSrc string

// RenderCodexAuthoring renders the short repository skill, including frontmatter.
func RenderCodexAuthoring(authoringSkillPath string) (string, error) {
	tmpl, err := template.New("codex-authoring").Parse(codexAuthoringSrc)
	if err != nil {
		return "", fmt.Errorf("parse Codex authoring template: %w", err)
	}
	var out bytes.Buffer
	if err := tmpl.Execute(&out, struct{ AuthoringSkillPath string }{authoringSkillPath}); err != nil {
		return "", fmt.Errorf("render Codex authoring skill: %w", err)
	}
	return out.String(), nil
}

//go:embed templates/codex-skill-review.md.tmpl
var codexReviewSrc string

// RenderCodexReview supplies the installed launcher path independently of cwd.
func RenderCodexReview(launcherPath string) (string, error) {
	tmpl, err := template.New("codex-review").Parse(codexReviewSrc)
	if err != nil {
		return "", fmt.Errorf("parse Codex review template: %w", err)
	}
	var out bytes.Buffer
	if err := tmpl.Execute(&out, struct{ LauncherPath string }{launcherPath}); err != nil {
		return "", fmt.Errorf("render Codex review skill: %w", err)
	}
	return out.String(), nil
}

package agentsmd

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/render"
	"gopkg.in/yaml.v3"
)

// Skill is a repository skill rendered as a regular SKILL.md file.
type Skill struct {
	Name        string
	Description string
	Body        string
}

// Skills returns the complete set of shipped repository skills.
func Skills() ([]Skill, error) {
	path := filepath.ToSlash(filepath.Join(adapter.HostDir, "skills", "edikt-governance-authoring", "SKILL.md"))
	source, err := render.RenderCodexAuthoring(path)
	if err != nil {
		return nil, err
	}
	authoring, err := parseSkill(source)
	if err != nil {
		return nil, err
	}
	source, err = render.RenderCodexReview("${EDIKT_ROOT:-${EDIKT_HOME:-$HOME/.edikt}}/current/templates/hooks/review-launch.sh")
	if err != nil {
		return nil, err
	}
	reviewer, err := parseSkill(source)
	if err != nil {
		return nil, err
	}
	return []Skill{authoring, reviewer}, nil
}

func parseSkill(source string) (Skill, error) {
	parts := strings.SplitN(source, "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		return Skill{}, fmt.Errorf("Codex skill lacks frontmatter")
	}
	var front struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	dec := yaml.NewDecoder(strings.NewReader(parts[1]))
	dec.KnownFields(true)
	if err := dec.Decode(&front); err != nil {
		return Skill{}, fmt.Errorf("Codex skill frontmatter: %w", err)
	}
	return Skill{Name: front.Name, Description: front.Description, Body: parts[2]}, nil
}

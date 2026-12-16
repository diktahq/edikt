package govrun

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"gopkg.in/yaml.v3"
)

const defaultAgentsBlockBytes = 16384

var hooksBoolPattern = regexp.MustCompile(`^(true|True|TRUE|false|False|FALSE)$`)

// validateCodexConfig preserves YAML shapes until the compile boundary, so
// explicit null, scalars, and non-integer caps cannot masquerade as defaults.
func (cfg ediktConfig) validateCodexConfig() (enabled bool, cap int, hooksEnabled bool, err error) {
	cap = defaultAgentsBlockBytes
	host := strings.TrimPrefix(adapter.HostDir, ".")
	p := cfg.platformsNode
	if p.Kind != 0 {
		if p.Kind != yaml.SequenceNode {
			return false, 0, false, configValueError("platforms", p)
		}
		hasHost := false
		for _, token := range p.Content {
			if token.Kind != yaml.ScalarNode || token.Tag != "!!str" || (token.Value != host && token.Value != "codex") {
				return false, 0, false, configValueError("platforms", p)
			}
			hasHost = hasHost || token.Value == host
			enabled = enabled || token.Value == "codex"
		}
		if !hasHost {
			return false, 0, false, configValueError("platforms", p)
		}
	}
	a := cfg.agentsMDNode
	if a.Kind != 0 {
		if a.Kind != yaml.MappingNode {
			return false, 0, false, configValueError("agents_md", a)
		}
		for i := 0; i < len(a.Content); i += 2 {
			if a.Content[i].Value != "max_block_bytes" {
				continue
			}
			n := *a.Content[i+1]
			if n.Kind != yaml.ScalarNode || n.Tag != "!!int" {
				return false, 0, false, configValueError("agents_md.max_block_bytes", n)
			}
			var value int
			if err := n.Decode(&value); err != nil || value <= 0 {
				return false, 0, false, configValueError("agents_md.max_block_bytes", n)
			}
			cap = value
		}
	}
	c := cfg.codexNode
	if c.Kind != 0 {
		if c.Kind != yaml.MappingNode {
			return false, 0, false, configValueError("codex", c)
		}
		if _, err := cfg.codexReviewRoute(); err != nil {
			return false, 0, false, err
		}
		for i := 0; i < len(c.Content); i += 2 {
			if c.Content[i].Value != "hooks" {
				continue
			}
			h := *c.Content[i+1]
			if h.Kind != yaml.MappingNode {
				return false, 0, false, configValueError("codex.hooks", h)
			}
			for j := 0; j < len(h.Content); j += 2 {
				if h.Content[j].Value != "enabled" {
					continue
				}
				n := *h.Content[j+1]
				if n.Kind != yaml.ScalarNode || n.Tag != "!!bool" || !hooksBoolPattern.MatchString(n.Value) {
					return false, 0, false, configValueError("codex.hooks.enabled", n)
				}
				if err := n.Decode(&hooksEnabled); err != nil {
					return false, 0, false, configValueError("codex.hooks.enabled", n)
				}
			}
		}
	}
	return enabled, cap, hooksEnabled, nil
}

// codexReviewRoute reads only the supported nested key. Top-level review
// harness/model settings remain reserved and are deliberately not decoded.
func (cfg ediktConfig) codexReviewRoute() (string, error) {
	c := cfg.codexNode
	if c.Kind == 0 {
		return "auto", nil
	}
	if c.Kind != yaml.MappingNode {
		return "", configValueError("codex", c)
	}
	for i := 0; i < len(c.Content); i += 2 {
		if c.Content[i].Value != "review" {
			continue
		}
		r := c.Content[i+1]
		if r.Kind != yaml.MappingNode {
			return "", configValueError("codex.review", *r)
		}
		for j := 0; j < len(r.Content); j += 2 {
			if r.Content[j].Value != "route" {
				continue
			}
			n := r.Content[j+1]
			if n.Kind != yaml.ScalarNode || n.Tag != "!!str" {
				return "", configValueError("codex.review.route", *n)
			}
			if err := codexhooks.ValidateReviewRoute(n.Value); err != nil {
				return "", err
			}
			return n.Value, nil
		}
	}
	return "auto", nil
}

// ResolveCodexReviewRoute resolves the configured route against observations
// supplied by the caller; it never reads the reserved harness/model keys.
func (cfg ediktConfig) ResolveCodexReviewRoute(observed codexhooks.ReviewContext) (string, error) {
	route, err := cfg.codexReviewRoute()
	if err != nil {
		return "", err
	}
	return codexhooks.ResolveReviewRoute(route, observed.InstalledCodexVersion, codexhooks.VerifiedVersions(), observed.Unattended, observed.RunningHarness, observed.ConfiguredHarness)
}

func configValueError(key string, n yaml.Node) error {
	value := n.Value
	if n.Kind != yaml.ScalarNode {
		n.Style = yaml.FlowStyle
		b, err := yaml.Marshal(&n)
		if err != nil {
			return fmt.Errorf("%s: rejected value %q: %w", key, value, err)
		}
		value = strings.TrimSpace(string(b))
	}
	return fmt.Errorf("%s: rejected value %q", key, value)
}

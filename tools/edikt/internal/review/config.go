package review

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// InCI identifies the two supported CI markers.
func InCI() bool { return os.Getenv("CI") == "true" || os.Getenv("GITHUB_ACTIONS") == "true" }

type Config struct {
	Mode         string `json:"mode"`
	Loop         string `json:"loop"`
	ModeSource   string `json:"mode_source"`
	LoopSource   string `json:"loop_source"`
	Rounds       int    `json:"rounds"`
	BudgetTokens int    `json:"budget_tokens"`
}

// ResolveConfig reads only the resolved config tree and the local owner override.
func ResolveConfig(governanceRoot, diffRoot string, base Base) (Config, error) {
	cfg := Config{Mode: "standard", ModeSource: "default", Rounds: 2, BudgetTokens: 150000}
	if base.ConfigTree != "" {
		files, err := ListAt(diffRoot, base.ConfigTree)
		if err != nil {
			return cfg, err
		}
		if slices.Contains(files, ".edikt/config.yaml") {
			data, err := ReadAt(diffRoot, base.ConfigTree, ".edikt/config.yaml")
			if err != nil {
				return cfg, err
			}
			var doc struct {
				Review yaml.Node `yaml:"review"`
			}
			dec := yaml.NewDecoder(bytes.NewReader(data))
			if err = dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
				return cfg, fmt.Errorf("config: %w", err)
			}
			if err = dec.Decode(new(any)); err != io.EOF {
				return cfg, errors.New("config: expected one YAML document")
			}
			if doc.Review.Kind != 0 {
				if doc.Review.Kind != yaml.MappingNode {
					return cfg, errors.New("config: review must be a mapping")
				}
				seen := map[string]bool{}
				for i := 0; i < len(doc.Review.Content); i += 2 {
					key, value := doc.Review.Content[i].Value, doc.Review.Content[i+1]
					if seen[key] {
						return cfg, fmt.Errorf("config: duplicate review key %q", key)
					}
					seen[key] = true
					switch key {
					case "mode":
						if value.Tag != "!!str" {
							return cfg, errors.New("config: mode must be standard or off")
						}
						cfg.Mode = value.Value
						cfg.ModeSource = "base config"
					case "loop":
						if value.Tag != "!!str" || (value.Value != "standard" && value.Value != "off") {
							return cfg, errors.New("config: loop must be standard or off")
						}
						cfg.Loop = value.Value
						cfg.LoopSource = "base config"
					case "rounds":
						if value.Tag != "!!int" || value.Decode(&cfg.Rounds) != nil {
							return cfg, errors.New("config: rounds must be 1-5")
						}
					case "budget_tokens":
						if value.Tag != "!!int" || value.Decode(&cfg.BudgetTokens) != nil {
							return cfg, errors.New("config: budget_tokens must be positive")
						}
					default:
						return cfg, fmt.Errorf("config: unknown review key %q", key)
					}
				}
			}
		}
	}
	if err := cfg.validate(); err != nil {
		return cfg, err
	}
	// Local owner overrides are not trusted inputs in a PR checkout.
	if InCI() {
		cfg.followMode()
		return cfg, nil
	}
	root, err := os.OpenRoot(governanceRoot)
	if err != nil {
		return cfg, err
	}
	defer root.Close()
	data, err := root.ReadFile(".edikt/state/review/mode")
	if err == nil {
		cfg.Mode = strings.TrimSpace(string(data))
		cfg.ModeSource = "owner state"
	} else if !errors.Is(err, os.ErrNotExist) {
		return cfg, fmt.Errorf("mode override: %w", err)
	}
	data, err = root.ReadFile(".edikt/state/review/mode-loop")
	if err == nil {
		cfg.Loop = strings.TrimSpace(string(data))
		cfg.LoopSource = "owner state"
		if cfg.Loop != "standard" && cfg.Loop != "off" {
			return cfg, errors.New("config: loop must be standard or off")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return cfg, fmt.Errorf("loop mode override: %w", err)
	}
	cfg.followMode()
	return cfg, cfg.validate()
}
func (cfg *Config) followMode() {
	if cfg.LoopSource == "" {
		cfg.Loop = cfg.Mode
		cfg.LoopSource = "review.mode (" + cfg.ModeSource + ")"
	}
}

func (cfg Config) validate() error {
	if cfg.Mode != "standard" && cfg.Mode != "off" {
		return errors.New("config: mode must be standard or off")
	}
	if cfg.Loop != "" && cfg.Loop != "standard" && cfg.Loop != "off" {
		return errors.New("config: loop must be standard or off")
	}
	if cfg.Rounds < 1 || cfg.Rounds > 5 {
		return errors.New("config: rounds must be 1-5")
	}
	if cfg.BudgetTokens <= 0 {
		return errors.New("config: budget_tokens must be positive")
	}
	return nil
}

// SetMode is called only after the command's independent terminal check.
func SetMode(governanceRoot, mode string) error { return SetScopedMode(governanceRoot, mode, "") }

func SetScopedMode(governanceRoot, mode, scope string) error {
	name := "mode"
	if scope == "loop" {
		name = "mode-loop"
	} else if scope != "" {
		return errors.New("scope must be loop")
	}
	if mode != "standard" && mode != "off" {
		return errors.New("mode must be standard or off")
	}
	root, err := openState(governanceRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	return atomicFile(root, name, []byte(mode+"\n"))
}

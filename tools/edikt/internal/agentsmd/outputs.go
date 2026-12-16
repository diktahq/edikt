package agentsmd

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
	"gopkg.in/yaml.v3"
)

const generatedMarker = "<!-- edikt:generated -->"

var skillNamePattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Outputs is a fully validated set of changes, prepared before either target writes.
type Outputs struct {
	Block  *File
	files  []*File
	drifts []phaseb.FreshnessDrift
	root   string
}

// PrepareOutputs verifies all existing targets before preparing any writes.
func PrepareOutputs(root string, core phaseb.AmbientCore, cap int, enabled bool, skills []Skill, hooksEnabled bool) (*Outputs, error) {
	return prepareOutputs(root, core, cap, enabled, skills, hooksEnabled, false)
}

// Compare reports every stale Codex output without writing. It shares the render
// and removal plan with compile and can also be used by diagnostic callers.
func Compare(root string, core phaseb.AmbientCore, cap int, enabled bool, skills []Skill, hooksEnabled bool) ([]phaseb.FreshnessDrift, error) {
	out, err := prepareOutputs(root, core, cap, enabled, skills, hooksEnabled, true)
	if err != nil {
		return nil, err
	}
	return out.drifts, nil
}

func prepareOutputs(root string, core phaseb.AmbientCore, cap int, enabled bool, skills []Skill, hooksEnabled, check bool) (*Outputs, error) {
	out := &Outputs{root: root}
	var block *File
	var err error
	if enabled {
		block, err = Prepare(root, core, cap, hooksEnabled)
	} else {
		block, err = prepareRemoval(root)
	}
	if err != nil {
		if !check {
			return nil, err
		}
		out.drift("AGENTS.md", "content", err.Error())
	}
	out.Block = block
	out.add(block)

	desired := make(map[string]string)
	if enabled {
		for _, skill := range skills {
			if !skillNamePattern.MatchString(skill.Name) || len(skill.Name) > 64 {
				return nil, fmt.Errorf("invalid skill name %q", skill.Name)
			}
			if _, exists := desired[skill.Name]; exists {
				return nil, fmt.Errorf("duplicate skill name %q", skill.Name)
			}
			front, err := yaml.Marshal(struct {
				Name        string `yaml:"name"`
				Description string `yaml:"description"`
			}{skill.Name, skill.Description})
			if err != nil {
				return nil, fmt.Errorf("render skill %s: %w", skill.Name, err)
			}
			desired[skill.Name] = "---\n" + string(front) + "---\n" + generatedMarker + "\n" + skill.Body
		}
	}
	// Never follow a directory symlink, including an ancestor of SKILL.md.
	for _, rel := range []string{".agents", ".agents/skills"} {
		if err := regularDir(filepath.Join(root, rel)); err != nil {
			if !enabled {
				// Compile only owns files in real directories. Do not walk a
				// shared tree through a symlink when looking for removals.
				return out, nil
			}
			if !check {
				return nil, err
			}
			out.drift(rel, "type", err.Error())
			return out, nil
		}
	}
	base := filepath.Join(root, ".agents", "skills")
	names := make(map[string]bool)
	for name := range desired {
		names[name] = true
	}
	entries, err := os.ReadDir(base)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %w", base, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			names[entry.Name()] = true
		}
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)
	for _, name := range ordered {
		path := filepath.Join(base, name, "SKILL.md")
		rel := filepath.ToSlash(filepath.Join(".agents", "skills", name, "SKILL.md"))
		want, targeted := desired[name]
		if err := regularDir(filepath.Dir(path)); err != nil {
			if !check {
				return nil, err
			}
			out.drift(rel, "type", err.Error())
			continue
		}
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			if targeted {
				out.add(&File{path: path, after: want, mode: 0644})
			}
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("inspect %s: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			if !targeted {
				continue
			}
			if !check {
				return nil, fmt.Errorf("%s must be a regular generated file", path)
			}
			out.drift(rel, "type", "expected a regular generated file")
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		marked := hasGeneratedMarker(string(data))
		if targeted && !marked {
			if !check {
				return nil, fmt.Errorf("%s lacks %s; refusing to overwrite user file", path, generatedMarker)
			}
			out.drift(rel, "content", "file lacks generated marker")
			continue
		}
		if !marked {
			continue
		}
		out.add(&File{path: path, before: string(data), after: want, mode: info.Mode().Perm(), remove: !targeted})
	}
	return out, nil
}

func regularDir(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect %s: %w", path, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s must be a regular directory", path)
	}
	return nil
}

func hasGeneratedMarker(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSuffix(line, "\r") == generatedMarker {
			return true
		}
	}
	return false
}

func (o *Outputs) drift(path, kind, detail string) {
	o.drifts = append(o.drifts, phaseb.FreshnessDrift{Path: path, Kind: kind, Details: []string{detail}})
}

func (o *Outputs) add(f *File) {
	if f == nil {
		return
	}
	o.files = append(o.files, f)
	if f.Stale() {
		rel, _ := filepath.Rel(o.root, f.path)
		detail := "content differs from fresh render"
		if f.remove || f.after == "" {
			detail = "removal pending"
		}
		o.drift(filepath.ToSlash(rel), "content", detail)
	}
}

// Write applies the validated plan, atomically replacing only changed files.
func (o *Outputs) Write() error {
	for _, f := range o.files {
		if !f.Stale() {
			continue
		}
		if f != o.Block && !f.remove {
			if err := os.MkdirAll(filepath.Dir(f.path), 0755); err != nil {
				return fmt.Errorf("create skill directory: %w", err)
			}
		}
		if err := f.Write(); err != nil {
			return err
		}
		if f != o.Block && f.remove {
			dir := filepath.Dir(f.path)
			entries, err := os.ReadDir(dir)
			if err != nil {
				return fmt.Errorf("read %s: %w", dir, err)
			}
			if len(entries) == 0 {
				if err := os.Remove(dir); err != nil {
					return fmt.Errorf("remove %s: %w", dir, err)
				}
			}
		}
	}
	return nil
}

func prepareRemoval(root string) (*File, error) {
	path := filepath.Join(root, "AGENTS.md")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("AGENTS.md: %w", err)
	}
	if !info.Mode().IsRegular() {
		// Compile never writes a non-regular instruction file, so there is
		// no owned block to remove here. In particular, do not follow links.
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read AGENTS.md: %w", err)
	}
	before := string(data)
	lo, hi, found, err := region(before)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	// A newly inserted top block owns one separator newline. Existing blocks
	// elsewhere keep all surrounding user bytes.
	if lo == 0 && strings.HasPrefix(before[hi:], "\n") {
		hi++
	}
	after := before[:lo] + before[hi:]
	return &File{path: path, before: before, after: after, mode: info.Mode().Perm(), remove: after == ""}, nil
}

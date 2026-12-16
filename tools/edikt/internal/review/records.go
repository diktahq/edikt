package review

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/globmatch"
	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/parse"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"gopkg.in/yaml.v3"
)

type Record struct {
	ID           string
	Kind         string
	Path         string
	Title        string
	Text         string
	Full         bool
	SupersededBy string
	Rules        []RuleQuote
}

type RuleQuote struct {
	ID    string
	Quote string
}

type RoutedRecords struct {
	Records   []Record
	RuleEdits []string
}

var filenameID = regexp.MustCompile(`^(ADR|INV|GL)-[0-9]+`)
var supersedingID = regexp.MustCompile(`(?:ADR|INV|GL)-[A-Za-z0-9-]+`)

// Keep quote precedence identical to every other sidecar reader, including
// support for the older single-anchor shape.
type quotedRule struct {
	Directive sidecar.Directive `yaml:",inline"`
}

func appendQuotes(rules []RuleQuote, entries []quotedRule) []RuleQuote {
	for _, entry := range entries {
		anchors := entry.Directive.Anchors()
		if len(anchors) > 0 {
			rules = append(rules, RuleQuote{ID: entry.Directive.ID, Quote: anchors[0].Quote})
		}
	}
	return rules
}

// RouteRecords reads governance exclusively from the resolved base trees.
// Changed governance remains in the diff; only its base version can govern.
func RouteRecords(root string, base Base, changed []ChangedFile) (RoutedRecords, error) {
	var result RoutedRecords
	files, err := ListAt(root, base.RecordsTree)
	if err != nil {
		return result, err
	}
	known := make(map[string]bool, len(files))
	for _, p := range files {
		known[p] = true
	}
	var config []byte
	if base.ConfigTree != "" {
		configFiles, err := ListAt(root, base.ConfigTree)
		if err != nil {
			return result, err
		}
		if slices.Contains(configFiles, ".edikt/config.yaml") {
			config, err = ReadAt(root, base.ConfigTree, ".edikt/config.yaml")
			if err != nil {
				return result, err
			}
		}
	}
	dirs, err := govrun.GovernanceDirsFromConfig(config)
	if err != nil {
		return result, fmt.Errorf("config .edikt/config.yaml: %w", err)
	}
	for i, dir := range dirs {
		dir = strings.TrimRight(dir, "/")
		dirs[i] = dir
		if !validTreePath(dir) {
			return result, fmt.Errorf("governance directory: invalid repo-relative path %q", dir)
		}
	}
	kinds := []string{"adr", "inv", "guideline"}
	seen := map[string]bool{}
	for _, p := range files {
		if !strings.HasSuffix(p, ".md") {
			continue
		}
		kind := ""
		for i, dir := range dirs {
			if strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/") {
				kind = kinds[i]
				break
			}
		}
		if kind == "" {
			continue
		}
		data, err := ReadAt(root, base.RecordsTree, p)
		if err != nil {
			return result, err
		}
		skip, _ := sidecar.IsSkipListedBytes(p, data)
		doc, err := parse.LoadDocumentBytes(p, data)
		if err != nil {
			if skip {
				continue
			}
			return result, err
		}
		status := doc.Frontmatter.Status
		if status == "" {
			status = doc.BoldStatus
		}
		superseded := strings.HasPrefix(strings.ToLower(strings.TrimSpace(status)), "superseded")
		// Retired records still supply the neutral pointer required by review.
		if skip && !superseded {
			continue
		}
		id := doc.Frontmatter.ID
		if id == "" {
			if kind == "guideline" {
				id = strings.TrimSuffix(path.Base(p), ".md")
			} else {
				id = filenameID.FindString(path.Base(p))
			}
		}
		if !recordPattern.MatchString(id) {
			return result, fmt.Errorf("record %s: invalid or absent id", p)
		}
		if seen[id] {
			return result, fmt.Errorf("record %s: duplicate id %s", p, id)
		}
		seen[id] = true
		rec := Record{ID: id, Kind: kind, Path: p, Title: doc.Frontmatter.Title, Text: doc.Body}
		if superseded {
			var header struct {
				SupersededBy string `yaml:"superseded_by"`
			}
			if strings.HasPrefix(doc.Body, "---\n") {
				front, _, _ := strings.Cut(strings.TrimPrefix(doc.Body, "---\n"), "\n---")
				if err := yaml.Unmarshal([]byte(front), &header); err != nil {
					return result, err
				}
			}
			rec.SupersededBy = header.SupersededBy
			if rec.SupersededBy == "" {
				rec.SupersededBy = supersedingID.FindString(status)
			}
			if rec.SupersededBy == "" {
				rec.SupersededBy = "unspecified"
			}
			rec.Text = ""
			result.Records = append(result.Records, rec)
			continue
		}
		if !doc.IsIncluded(kind) {
			continue
		}
		rec.Full = kind == "inv"
		sidePath := strings.TrimSuffix(p, ".md") + ".edikt.yaml"
		if known[sidePath] {
			data, err := ReadAt(root, base.RecordsTree, sidePath)
			if err != nil {
				return result, err
			}
			var sc struct {
				Paths            []string     `yaml:"paths"`
				Directives       []quotedRule `yaml:"directives"`
				Prohibitions     []quotedRule `yaml:"prohibitions"`
				ManualDirectives []yaml.Node  `yaml:"manual_directives"`
			}
			if err := yaml.Unmarshal(data, &sc); err != nil {
				return result, fmt.Errorf("sidecar %s: %w", sidePath, err)
			}
			for _, glob := range sc.Paths {
				for _, f := range changed {
					if globmatch.Match(glob, f.Path) {
						rec.Full = true
					}
				}
			}
			rec.Rules = appendQuotes(rec.Rules, sc.Directives)
			rec.Rules = appendQuotes(rec.Rules, sc.Prohibitions)
			for _, node := range sc.ManualDirectives {
				// Legacy strings have no id or quote. Object entries also need
				// a quote before they can stamp a sentence's rule id.
				if node.Kind != yaml.MappingNode {
					continue
				}
				var entry quotedRule
				if err := node.Decode(&entry); err != nil {
					return result, fmt.Errorf("sidecar %s: %w", sidePath, err)
				}
				rec.Rules = appendQuotes(rec.Rules, []quotedRule{entry})
			}
		}
		result.Records = append(result.Records, rec)
	}
	if !base.Empty {
		for _, f := range changed {
			rule := f.Path == ".edikt/config.yaml" || f.Path == ".edikt/review-waivers.yaml" || strings.HasSuffix(f.Path, ".edikt.yaml")
			for _, dir := range dirs {
				rule = rule || strings.HasPrefix(f.Path, dir+"/") && strings.HasSuffix(f.Path, ".md")
			}
			if rule {
				result.RuleEdits = append(result.RuleEdits, f.Path)
			}
		}
	}
	slices.SortFunc(result.Records, func(a, b Record) int { return strings.Compare(a.ID, b.ID) })
	slices.Sort(result.RuleEdits)
	result.RuleEdits = slices.Compact(result.RuleEdits)
	return result, nil
}

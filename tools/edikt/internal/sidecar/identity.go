package sidecar

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type sidecarFields Sidecar

type manualDirective struct {
	ID   string `yaml:"id"`
	Text string `yaml:"text"`
}

// UnmarshalYAML projects manual objects to text while retaining their identities.
// The remaining document still passes through a strict decoder.
func (s *Sidecar) UnmarshalYAML(node *yaml.Node) error {
	clone := *node
	clone.Content = append([]*yaml.Node(nil), node.Content...)
	var ids []string
	var version int
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == "schema_version" {
			if err := node.Content[i+1].Decode(&version); err != nil {
				return err
			}
		}
	}
	if version != SchemaVersionV3 {
		var fields sidecarFields
		if err := decodeStrictNode(node, &fields); err != nil {
			return err
		}
		*s = Sidecar(fields)
		return nil
	}
	for i := 0; i+1 < len(clone.Content); i += 2 {
		if clone.Content[i].Value != "manual_directives" {
			continue
		}
		list := *clone.Content[i+1]
		if list.Kind != yaml.SequenceNode {
			return fmt.Errorf("manual_directives: want a list")
		}
		list.Content = append([]*yaml.Node(nil), list.Content...)
		for j, entry := range list.Content {
			var m manualDirective
			if entry.Kind != yaml.MappingNode {
				return fmt.Errorf("manual_directives[%d]: want an id/text object", j)
			}
			if err := decodeStrictNode(entry, &m); err != nil {
				return fmt.Errorf("manual_directives[%d]: %w", j, err)
			}
			ids = append(ids, m.ID)
			list.Content[j] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: m.Text}
		}
		clone.Content[i+1] = &list
	}
	var fields sidecarFields
	if err := decodeStrictNode(&clone, &fields); err != nil {
		return err
	}
	*s = Sidecar(fields)
	s.ManualDirectiveIDs = ids
	return nil
}

func decodeStrictNode(node *yaml.Node, target any) error {
	quoteBlockScalars(node)
	raw, err := yaml.Marshal(node)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	return dec.Decode(target)
}

// yaml.v3 re-emits block nodes with incorrect indentation indicators when
// their values start with spaces. Quote them during strict decoding so the
// intermediate YAML preserves the already-decoded value byte for byte.
func quoteBlockScalars(node *yaml.Node) {
	if node.Kind == yaml.ScalarNode &&
		(node.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || strings.Contains(node.Value, "\n")) {
		node.Style = yaml.DoubleQuotedStyle
	}
	for _, child := range node.Content {
		quoteBlockScalars(child)
	}
}

var ruleIDPattern = regexp.MustCompile(`^(ADR|INV|GL)-[A-Za-z0-9-]+\.R[0-9]+$`)

// Stop at the first complete numeric segment, before the filename's slug.
var recordIDPattern = regexp.MustCompile(`^((?:ADR|INV|GL)(?:-[A-Z0-9]+)*?-[0-9]+)(?:-|\.|$)`)
var guidelineSlugPattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
var manualIDPattern = regexp.MustCompile(`^(ADR|INV|GL)-[A-Za-z0-9-]+\.M[0-9]+$`)

func (s *Sidecar) validateIdentities() error {
	if s.NextRuleSeq < 1 || s.NextManualSeq < 1 {
		return fmt.Errorf("next_rule_seq and next_manual_seq must be integers >= 1")
	}
	for i, d := range s.Directives {
		if !ruleIDPattern.MatchString(d.ID) {
			return fmt.Errorf("directives[%d].id: missing or malformed rule identity", i)
		}
	}
	for i, p := range s.Prohibitions {
		if !ruleIDPattern.MatchString(p.ID) {
			return fmt.Errorf("prohibitions[%d].id: missing or malformed rule identity", i)
		}
	}
	if len(s.ManualDirectiveIDs) != len(s.ManualDirectives) {
		return fmt.Errorf("manual_directives: identity/text count mismatch")
	}
	for i, id := range s.ManualDirectiveIDs {
		if !manualIDPattern.MatchString(id) || strings.TrimSpace(s.ManualDirectives[i]) == "" {
			return fmt.Errorf("manual_directives[%d]: missing or malformed identity/text", i)
		}
	}
	return nil
}

func recordID(s *Sidecar) string {
	path := s.Path
	if path == "" {
		path = s.SourcePath
	}
	name := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".edikt.yaml"), ".md")
	if match := recordIDPattern.FindStringSubmatch(name); match != nil {
		return match[1]
	}
	// Unnumbered filenames name guidelines. Keep their entire slug, including
	// case, and reject characters the rule identity grammar cannot represent.
	if !strings.HasPrefix(name, "ADR-") && !strings.HasPrefix(name, "INV-") {
		slug := strings.TrimPrefix(name, "GL-")
		if guidelineSlugPattern.MatchString(slug) {
			return "GL-" + slug
		}
	}
	return ""
}

// HasRecordID reports whether a parent path names a record that ids can carry.
func HasRecordID(path string) bool {
	return recordID(&Sidecar{Path: path}) != ""
}

// MintRuleID takes the next sequence value without consulting live rules.
func MintRuleID(s *Sidecar) string {
	id := fmt.Sprintf("%s.R%d", recordID(s), s.NextRuleSeq)
	s.NextRuleSeq++
	return id
}

// MintManualID takes the next independent manual sequence value.
func MintManualID(s *Sidecar) string {
	id := fmt.Sprintf("%s.M%d", recordID(s), s.NextManualSeq)
	s.NextManualSeq++
	return id
}

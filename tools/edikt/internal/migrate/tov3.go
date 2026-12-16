package migrate

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"gopkg.in/yaml.v3"
)

// Cases is the ordered vocabulary of migration outcomes.
var Cases = []string{"clean", "quote-not-found", "quote-ambiguous", "no-source-sentence"}

// RuleCase classifies one automatic rule without changing its anchors.
type RuleCase struct{ ID, Case string }

// Report describes one sidecar. Clean rules are retained here but not printed.
type Report struct {
	ID, Path          string
	Changed, Excluded bool
	Rules             []RuleCase
}

func (r Report) String() string {
	if r.Excluded {
		return fmt.Sprintf("excluded %s %s\n", r.ID, r.Path)
	}
	var out strings.Builder
	for _, rule := range r.Rules {
		if rule.Case != "clean" {
			fmt.Fprintf(&out, "%s %s %s\n", rule.Case, rule.ID, r.Path)
		}
	}
	return out.String()
}

// ToV3 adds identities and counters to a v2 sidecar, preserving unrelated bytes.
// A v3 file is only inspected; its report, including exclusions, is repeatable.
func ToV3(path string) (Report, error) { return toV3(path, false) }

// PreviewToV3 uses the same conversion and validation without writing any file.
func PreviewToV3(path string) (Report, error) { return toV3(path, true) }

func toV3(path string, dryRun bool) (Report, error) {
	report := Report{Path: path}
	fi, err := os.Lstat(path)
	if err != nil {
		return report, err
	}
	if !fi.Mode().IsRegular() {
		return report, fmt.Errorf("%s: sidecar must be a regular file", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return report, err
	}
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return report, fmt.Errorf("parse %s: %w", path, err)
	}
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return report, fmt.Errorf("%s: sidecar root must be a mapping", path)
	}
	doc := root.Content[0]
	version := v3MapValue(doc, "schema_version")
	if version == nil || (version.Value != "2" && version.Value != "3") {
		return report, fmt.Errorf("%s: expected schema_version 2 or 3; run migrate lift first", path)
	}
	sc, err := sidecar.Load(path)
	if err != nil {
		return report, err
	}
	identity := &sidecar.Sidecar{Path: sc.Path, NextRuleSeq: 1, NextManualSeq: 1}
	if !sidecar.HasRecordID(sc.Path) {
		return report, fmt.Errorf("%s: parent path %q has no record identity; guideline slugs must match [A-Za-z0-9-]+", path, sc.Path)
	}
	report.ID = strings.TrimSuffix(sidecar.MintRuleID(identity), ".R1")
	identity.NextRuleSeq = 1
	parentPath := strings.TrimSuffix(path, ".edikt.yaml") + ".md"
	parent, err := os.ReadFile(parentPath)
	if err != nil {
		return report, fmt.Errorf("read parent %s: %w", parentPath, err)
	}
	report.Excluded, _ = sidecar.IsSkipListedBytes(parentPath, parent)
	kind := ""
	prefix, _, _ := strings.Cut(report.ID, "-")
	switch prefix {
	case "ADR":
		kind = sidecar.KindADR
	case "INV":
		kind = sidecar.KindInvariant
	case "GL":
		kind = sidecar.KindGuideline
	}
	if excluded, _ := sidecar.StatusExcluded(kind, parentPath); excluded {
		report.Excluded = true
	}
	edits := v3Edits{raw: raw}
	addRule := func(node *yaml.Node, id, text string, anchors []sidecar.SourceExcerpt) error {
		caseName := classifyV3Rule(text, anchors, string(parent), sc.MigrationPreserved != nil)
		if !report.Excluded {
			report.Rules = append(report.Rules, RuleCase{id, caseName})
		}
		if version.Value == "3" {
			return nil
		}
		fields := []string{"id", id}
		if !report.Excluded && (caseName == "quote-not-found" || caseName == "quote-ambiguous") {
			fields = append(fields, "carried", "true")
		}
		return edits.prependFields(node, fields)
	}
	for _, key := range []string{"directives", "prohibitions"} {
		list := v3MapValue(doc, key)
		if list == nil {
			continue
		}
		for i, node := range list.Content {
			id := sidecar.MintRuleID(identity)
			if key == "directives" {
				d := sc.Directives[i]
				if version.Value == "3" {
					id = d.ID
				}
				err = addRule(node, id, d.Text, d.Anchors())
			} else {
				p := sc.Prohibitions[i]
				if version.Value == "3" {
					id = p.ID
				}
				err = addRule(node, id, p.Text, p.Anchors())
			}
			if err != nil {
				return report, fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	if version.Value == "3" {
		return report, nil
	}
	if list := v3MapValue(doc, "manual_directives"); list != nil {
		for _, node := range list.Content {
			if err := edits.wrapManual(node, sidecar.MintManualID(identity), list.Style&yaml.FlowStyle != 0); err != nil {
				return report, fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	start := edits.offset(version)
	end, err := edits.scalarEnd(version)
	if err != nil {
		return report, err
	}
	value := "3"
	if version.Style == yaml.SingleQuotedStyle {
		value = "'3'"
	}
	if version.Style == yaml.DoubleQuotedStyle {
		value = `"3"`
	}
	edits.replace(start, end, value)
	version.Value = "3"
	if err := edits.prependFields(doc, []string{"next_rule_seq", strconv.Itoa(identity.NextRuleSeq), "next_manual_seq", strconv.Itoa(identity.NextManualSeq)}); err != nil {
		return report, err
	}
	out, err := edits.apply()
	if err != nil {
		return report, err
	}
	// Decode the proposed bytes before replacing the source, including the
	// v3 identity contract. No partial conversion is ever written.
	var converted sidecar.Sidecar
	if err := yaml.Unmarshal(out, &converted); err != nil {
		return report, fmt.Errorf("validate migrated %s: %w", path, err)
	}
	if err := converted.Validate(); err != nil {
		return report, fmt.Errorf("validate migrated %s: %w", path, err)
	}
	if !slices.Equal(sc.ManualDirectives, converted.ManualDirectives) {
		return report, fmt.Errorf("validate migrated %s: manual_directives text changed", path)
	}
	report.Changed = true
	if !dryRun {
		if err := AtomicWriteNoFollow(path, out, fi.Mode().Perm()); err != nil {
			return report, err
		}
	}
	return report, nil
}

func classifyV3Rule(text string, anchors []sidecar.SourceExcerpt, body string, skeleton bool) string {
	fallback := len(anchors) > 0
	ambiguous, missing := false, false
	for _, a := range anchors {
		// Locate every anchor even when a higher-priority case already applies.
		n := len(sidecar.Locate(a.Quote, body))
		ambiguous = ambiguous || n > 1
		missing = missing || n == 0
		fallback = fallback && sidecar.ClassifyExcerpt(a, text, nil) == sidecar.ExcerptSelfQuoting
	}
	switch {
	case skeleton || fallback:
		return "no-source-sentence"
	case ambiguous:
		return "quote-ambiguous"
	case missing:
		return "quote-not-found"
	default:
		return "clean"
	}
}

func v3MapValue(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

type v3Edit struct {
	start, end int
	text       string
}
type v3Edits struct {
	raw   []byte
	edits []v3Edit
}

func (e *v3Edits) offset(node *yaml.Node) int {
	start := 0
	for line := 1; line < node.Line; line++ {
		start += bytes.IndexByte(e.raw[start:], '\n') + 1
	}
	for col := 1; col < node.Column; col++ {
		_, n := utf8.DecodeRune(e.raw[start:])
		start += n
	}
	return start
}
func (e *v3Edits) replace(start, end int, text string) {
	e.edits = append(e.edits, v3Edit{start, end, text})
}
func (e *v3Edits) newline() string {
	if bytes.Contains(e.raw, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

// prependFields changes the node tree and records insertions at its original
// coordinates. It never re-encodes an existing mapping or scalar.
func (e *v3Edits) prependFields(node *yaml.Node, fields []string) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("rule must be a mapping")
	}
	var text strings.Builder
	var nodes []*yaml.Node
	flow := node.Style&yaml.FlowStyle != 0
	for i := 0; i < len(fields); i += 2 {
		if v3MapValue(node, fields[i]) != nil {
			return fmt.Errorf("v2 already contains %s", fields[i])
		}
		fmt.Fprintf(&text, "%s: %s", fields[i], fields[i+1])
		if flow {
			text.WriteString(", ")
		} else {
			text.WriteString(e.newline())
			text.WriteString(strings.Repeat(" ", node.Column-1))
		}
		nodes = append(nodes, &yaml.Node{Kind: yaml.ScalarNode, Value: fields[i]}, &yaml.Node{Kind: yaml.ScalarNode, Value: fields[i+1]})
	}
	pos := e.offset(node)
	if flow {
		pos++
	}
	e.replace(pos, pos, text.String())
	node.Content = append(nodes, node.Content...)
	return nil
}

func (e *v3Edits) wrapManual(node *yaml.Node, id string, flow bool) error {
	if node.Kind != yaml.ScalarNode || node.Tag != "!!str" {
		return fmt.Errorf("v2 manual directive must be text")
	}
	start := e.offset(node)
	if flow {
		end, err := e.flowScalarEnd(node)
		if err != nil {
			return err
		}
		e.replace(start, start, "{id: "+id+", text: ")
		e.replace(end, end, "}")
		return nil
	}
	indent := strings.Repeat(" ", node.Column-1)
	e.replace(start, start, "id: "+id+e.newline()+indent+"text: ")
	// Continuation lines belong to the original sequence scalar until the
	// indentation returns to the dash. Shift only scalar content, preserving
	// comments and the literal/folded value after adding the text mapping key.
	firstNL := bytes.IndexByte(e.raw[start:], '\n')
	if firstNL < 0 {
		return nil
	}
	limit := len(e.raw)
	if node.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 {
		var err error
		limit, err = e.scalarEnd(node)
		if err != nil {
			return err
		}
	}
	block := node.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0
	for at := start + firstNL + 1; at < limit; {
		n := bytes.IndexByte(e.raw[at:], '\n')
		end := len(e.raw)
		if n >= 0 {
			end = at + n + 1
		}
		line := e.raw[at:end]
		trim := bytes.TrimSpace(line)
		spaces := len(line) - len(bytes.TrimLeft(line, " "))
		if len(trim) > 0 && spaces <= node.Column-3 {
			break
		}
		// In a block scalar, spaces beyond the indentation are content,
		// including on lines that consist entirely of spaces.
		continuation := len(trim) > 0 && trim[0] != '#'
		if block {
			continuation = spaces > 0
		}
		if continuation {
			e.replace(at, at, "  ")
		}
		at = end
	}
	return nil
}

// A flow plain scalar can span lines and contain comments. Its decoded
// value has neither the comments nor the original whitespace boundaries.
func (e *v3Edits) flowScalarEnd(node *yaml.Node) (int, error) {
	if node.Style != 0 {
		return e.scalarEnd(node)
	}
	end := e.offset(node)
	for i := end; i < len(e.raw); {
		r, width := utf8.DecodeRune(e.raw[i:])
		if strings.ContainsRune(",]}", r) {
			return end, nil
		}
		if r == '#' && (i == 0 || unicode.IsSpace(rune(e.raw[i-1]))) {
			n := bytes.IndexByte(e.raw[i:], '\n')
			if n < 0 {
				return end, nil
			}
			i += n + 1
			continue
		}
		if !unicode.IsSpace(r) {
			end = i + width
		}
		i += width
	}
	return end, nil
}

// scalarEnd finds the lexical boundary rather than estimating it from the
// decoded value, which loses escapes, quote style and block indentation.
func (e *v3Edits) scalarEnd(node *yaml.Node) (int, error) {
	start := e.offset(node)
	if start >= len(e.raw) {
		return 0, fmt.Errorf("invalid scalar offset")
	}
	if node.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 {
		quote := e.raw[start]
		for i := start + 1; i < len(e.raw); i++ {
			if quote == '"' && e.raw[i] == '\\' {
				i++
				continue
			}
			if e.raw[i] != quote {
				continue
			}
			if quote == '\'' && i+1 < len(e.raw) && e.raw[i+1] == '\'' {
				i++
				continue
			}
			return i + 1, nil
		}
		return 0, fmt.Errorf("unterminated scalar")
	}
	// Remaining callers need the single-line numeric schema scalar.
	end := start
	for end < len(e.raw) {
		c := e.raw[end]
		if c == '\r' || c == '\n' || c == ',' || c == ']' || c == '}' || (c == '#' && (end == start || e.raw[end-1] == ' ' || e.raw[end-1] == '\t')) {
			break
		}
		end++
	}
	for end > start && (e.raw[end-1] == ' ' || e.raw[end-1] == '\t') {
		end--
	}
	return end, nil
}
func (e *v3Edits) apply() ([]byte, error) {
	sort.SliceStable(e.edits, func(i, j int) bool { return e.edits[i].start < e.edits[j].start })
	var out bytes.Buffer
	pos := 0
	for _, edit := range e.edits {
		if edit.start < pos || edit.end < edit.start || edit.end > len(e.raw) {
			return nil, fmt.Errorf("overlapping YAML edits")
		}
		out.Write(e.raw[pos:edit.start])
		out.WriteString(edit.text)
		pos = edit.end
	}
	out.Write(e.raw[pos:])
	return out.Bytes(), nil
}

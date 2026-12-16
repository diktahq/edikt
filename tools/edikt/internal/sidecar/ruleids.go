package sidecar

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// IDFinding is a duplicate identity or a counter that would reuse an identity.
type IDFinding struct {
	ID            string
	Counter       string
	Next, Highest int
}

func (f IDFinding) String() string {
	if f.ID != "" {
		return "rule-id-duplicate " + f.ID
	}
	return fmt.Sprintf("rule-id-counter-low %s: %d <= highest used %d", f.Counter, f.Next, f.Highest)
}

func identitySequence(id string) int {
	_, suffix, ok := strings.Cut(id, ".")
	if !ok || len(suffix) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(suffix[1:])
	return n
}

// CheckRuleIDs checks both rule kinds together and manual identities separately.
// The counter is the next value to mint, so equality with the maximum is stale.
func CheckRuleIDs(sc *Sidecar) []IDFinding {
	if sc == nil || sc.SchemaVersion != SchemaVersionV3 {
		return nil
	}
	var findings []IDFinding
	seen := map[string]bool{}
	maxRule, maxManual := 0, 0
	check := func(id string, highest *int) {
		if seen[id] {
			findings = append(findings, IDFinding{ID: id})
		}
		seen[id] = true
		*highest = max(*highest, identitySequence(id))
	}
	for _, d := range sc.Directives {
		check(d.ID, &maxRule)
	}
	for _, p := range sc.Prohibitions {
		check(p.ID, &maxRule)
	}
	for _, id := range sc.ManualDirectiveIDs {
		check(id, &maxManual)
	}
	for _, c := range []struct {
		name          string
		next, highest int
	}{{"next_rule_seq", sc.NextRuleSeq, maxRule}, {"next_manual_seq", sc.NextManualSeq, maxManual}} {
		if c.next <= c.highest {
			findings = append(findings, IDFinding{Counter: c.name, Next: c.next, Highest: c.highest})
		}
	}
	return findings
}

// RepairRuleIDs edits identity and counter nodes in YAML file order. Scalar
// replacements use the nodes' source positions, preserving all unrelated bytes,
// including comments, quoting, flow mappings and block scalar indentation.
// It returns the original bytes when no repair is needed.
func RepairRuleIDs(raw []byte) ([]byte, []string, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return nil, nil, err
	}
	if len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("sidecar root is not a mapping")
	}
	doc := root.Content[0]
	if v := mapValue(doc, "schema_version"); v == nil || v.Value != "3" {
		return raw, nil, nil
	}
	type counter struct {
		node          *yaml.Node
		next, highest int
	}
	rule := &counter{node: mapValue(doc, "next_rule_seq")}
	manual := &counter{node: mapValue(doc, "next_manual_seq")}
	for _, c := range []*counter{rule, manual} {
		if c.node == nil {
			return nil, nil, fmt.Errorf("missing identity counter")
		}
		if err := c.node.Decode(&c.next); err != nil {
			return nil, nil, err
		}
	}
	type entry struct {
		node    *yaml.Node
		counter *counter
	}
	var entries []entry
	for i := 0; i+1 < len(doc.Content); i += 2 {
		key, list := doc.Content[i].Value, doc.Content[i+1]
		c := rule
		switch key {
		case "directives", "prohibitions":
		case "manual_directives":
			c = manual
		default:
			continue
		}
		for _, item := range list.Content {
			id := mapValue(item, "id")
			if id == nil || id.Kind != yaml.ScalarNode {
				return nil, nil, fmt.Errorf("%s: identity must be a scalar", key)
			}
			entries = append(entries, entry{id, c})
			c.highest = max(c.highest, identitySequence(id.Value))
		}
	}
	type replacement struct {
		node     *yaml.Node
		old, new string
	}
	var replacements []replacement
	set := func(node *yaml.Node, value string) {
		if node.Value != value {
			replacements = append(replacements, replacement{node, node.Value, value})
			node.Value = value
		}
	}
	for _, c := range []*counter{rule, manual} {
		c.next = max(c.next, c.highest+1)
	}
	seen := map[string]bool{}
	var changes []string
	for _, e := range entries {
		old := e.node.Value
		if seen[old] {
			prefix, _, _ := strings.Cut(old, ".")
			kind := "R"
			if e.counter == manual {
				kind = "M"
			}
			id := fmt.Sprintf("%s.%s%d", prefix, kind, e.counter.next)
			e.counter.next++
			set(e.node, id)
			changes = append(changes, fmt.Sprintf("renumbered %s -> %s", old, id))
		}
		seen[old] = true
	}
	for _, c := range []*counter{rule, manual} {
		set(c.node, strconv.Itoa(c.next))
	}
	if len(replacements) == 0 {
		return raw, nil, nil
	}
	// Later source offsets are applied first, so earlier node coordinates stay valid.
	sort.Slice(replacements, func(i, j int) bool {
		a, b := replacements[i].node, replacements[j].node
		if a.Line != b.Line {
			return a.Line > b.Line
		}
		return a.Column > b.Column
	})
	out := append([]byte(nil), raw...)
	for _, r := range replacements {
		start := 0
		for line := 1; line < r.node.Line; line++ {
			n := strings.IndexByte(string(raw[start:]), '\n')
			if n < 0 {
				return nil, nil, fmt.Errorf("invalid scalar line")
			}
			start += n + 1
		}
		// yaml columns count Unicode characters, rather than UTF-8 bytes.
		line := string(raw[start:])
		runes := []rune(line)
		if r.node.Column < 1 || r.node.Column > len(runes) {
			return nil, nil, fmt.Errorf("invalid scalar column")
		}
		start += len(string(runes[:r.node.Column-1]))
		end := start
		value := r.new
		switch r.node.Style {
		case yaml.SingleQuotedStyle:
			value = "'" + r.new + "'"
			end = start + len("'"+strings.ReplaceAll(r.old, "'", "''")+"'")
		case yaml.DoubleQuotedStyle:
			value = strconv.Quote(r.new)
			end = start + 1
			for end < len(raw) {
				if raw[end] == '\\' {
					end += 2
					continue
				}
				if raw[end] == '"' {
					end++
					break
				}
				end++
			}
		default:
			for end < len(raw) && !strings.ContainsRune(" \t\r\n,]}#", rune(raw[end])) {
				end++
			}
		}
		if end > len(out) {
			return nil, nil, fmt.Errorf("invalid scalar range")
		}
		out = append(out[:start], append([]byte(value), out[end:]...)...)
	}
	return out, changes, nil
}

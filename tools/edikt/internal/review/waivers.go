package review

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const waiverPath = ".edikt/review-waivers.yaml"

var findingIDPattern = regexp.MustCompile(`^F[0-9]+$`)

type Waiver struct {
	RuleKey  string `yaml:"rule_key"`
	File     string `yaml:"file"`
	Class    string `yaml:"class"`
	Code     string `yaml:"code"`
	Reason   string `yaml:"reason"`
	ReviewID string `yaml:"review_id"`
	Date     string `yaml:"date"`
}

func ruleKey(f EvaluatedFinding, quote string) string {
	id := f.Record
	if f.RuleID != nil {
		id = *f.RuleID
	}
	return id + " " + normalText(quote)
}
func lineBounds(span string) (int, int) {
	a, b, pair := strings.Cut(span, "-")
	first, _ := strconv.Atoi(a)
	last := first
	if pair {
		last, _ = strconv.Atoi(b)
	}
	return first, last
}
func citedCode(data []byte, span string) string {
	if !rangeInside(span, data) {
		return ""
	}
	first, last := lineBounds(span)
	return normalText(strings.Join(strings.Split(string(data), "\n")[first-1:last], "\n"))
}
func readWaivers(data []byte) ([]Waiver, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	var ws []Waiver
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&ws); err != nil {
		return nil, fmt.Errorf("waivers: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, errors.New("waivers: expected one YAML document")
	}
	for _, w := range ws {
		if w.RuleKey == "" || !validTreePath(w.File) || w.Class == "" || normalText(w.Code) == "" || !validReason(w.Reason) || w.ReviewID == "" || w.Date == "" {
			return nil, errors.New("waivers: incomplete entry")
		}
	}
	return ws, nil
}
func waiversAt(s Session, tree string) ([]Waiver, error) {
	if tree == "" {
		return nil, nil
	}
	files, err := ListAt(s.DiffRoot, tree)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(files, waiverPath) {
		return nil, nil
	}
	data, err := ReadAt(s.DiffRoot, tree, waiverPath)
	if err != nil {
		return nil, err
	}
	return readWaivers(data)
}
func validReason(reason string) bool {
	if !utf8.ValidString(reason) || strings.TrimSpace(reason) == "" || utf8.RuneCountInString(reason) > 300 || strings.Contains(reason, "```") || strings.Contains(reason, "~~~") {
		return false
	}
	for _, r := range reason {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// Waive is called only after the command has checked the owner's terminal.
func (svc Service) Waive(req Request, id, reason string) Result {
	if !validReason(reason) {
		return failure(errors.New("reason must be 1-300 plain-text characters"))
	}
	if !findingIDPattern.MatchString(id) {
		return failure(errors.New("invalid finding id"))
	}
	if req.Lane == "" {
		req.Lane = "local"
	}
	if err := ValidateLane(req.Lane); err != nil {
		return failure(err)
	}
	gov, err := resolvedPath(svc.GovernanceRoot)
	if err != nil {
		return failure(err)
	}
	diff := req.Worktree
	if diff == "" {
		diff = gov
	}
	diff, err = resolvedPath(diff)
	if err != nil {
		return failure(err)
	}
	if _, err = ResolveBaseFrom(gov, diff); err != nil {
		return failure(err)
	}
	branch, err := reviewBranch(diff)
	if err != nil {
		return failure(err)
	}
	state, err := openState(gov)
	if err != nil {
		return failure(err)
	}
	defer state.Close()
	guard, err := stateTransaction(state)
	if err != nil {
		return failure(err)
	}
	defer guard.Close()
	var rs RoundState
	if err = readJSON(state, roundKey(Session{DiffRoot: diff, Branch: branch, Lane: req.Lane}), &rs); err != nil {
		return failure(errors.New("finding must be escalated"))
	}
	if rs.Status != "escalated" {
		return failure(errors.New("finding must be escalated"))
	}
	var found *OpenFinding
	for i := range rs.Open {
		if rs.Open[i].ID == id {
			found = &rs.Open[i]
			break
		}
	}
	if found == nil || found.RuleKey == "" || found.Code == "" {
		return failure(errors.New("no waivable escalated finding"))
	}
	root, err := os.OpenRoot(diff)
	if err != nil {
		return failure(err)
	}
	defer root.Close()
	data, err := root.ReadFile(waiverPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return failure(err)
	}
	ws, err := readWaivers(data)
	if err != nil {
		return failure(err)
	}
	ws = append(ws, Waiver{RuleKey: found.RuleKey, File: found.File, Class: found.Class, Code: found.Code, Reason: reason, ReviewID: rs.ReviewID, Date: time.Now().UTC().Format(time.RFC3339)})
	data, err = yaml.Marshal(ws)
	if err != nil {
		return failure(err)
	}
	if err = atomicFile(root, waiverPath, data); err != nil {
		return failure(err)
	}
	return result(0, "waiver-written", id+"; applies only when committed at the diff base")
}

// codeMatch searches token sequences while retaining their original line
// numbers, so movement and whitespace changes are accepted without allowing a
// waiver to cover another occurrence elsewhere in the file.
func codeMatch(data []byte, code, span string) (bool, bool) {
	var words []string
	var lines []int
	for i, line := range strings.Split(string(data), "\n") {
		for _, w := range strings.Fields(line) {
			words = append(words, w)
			lines = append(lines, i+1)
		}
	}
	needle := strings.Fields(code)
	first, last := lineBounds(span)
	exists, overlap := false, false
	if len(needle) == 0 {
		return false, false
	}
	for i := 0; i+len(needle) <= len(words); i++ {
		if slices.Equal(words[i:i+len(needle)], needle) {
			exists = true
			if lines[i] <= last && lines[i+len(needle)-1] >= first {
				overlap = true
			}
		}
	}
	return exists, overlap
}
func applyWaivers(s Session, open []OpenFinding, e *Evaluation) ([]OpenFinding, []string, error) {
	base, err := waiversAt(s, s.Base.ConfigTree)
	if err != nil {
		return nil, nil, err
	}
	current, err := waiversAt(s, s.Tree)
	if err != nil {
		return nil, nil, err
	}
	activeKeys := map[string]bool{}
	for _, sentence := range s.Input.Sentences {
		if !sentence.Rule {
			continue
		}
		ef := EvaluatedFinding{Finding: Finding{Record: sentence.Record}, RuleID: sentence.RuleID}
		quote := sentence.Text
		if sentence.RuleID != nil {
			if !sentence.QuoteExists {
				continue
			}
			quote = sentence.FirstQuote
		}
		activeKeys[ruleKey(ef, quote)] = true
	}
	var notes []string
	kept := []OpenFinding{}
	for _, f := range open {
		if f.RuleKey == "" {
			kept = append(kept, f)
			continue
		}
		data, readErr := ReadAt(s.DiffRoot, s.Tree, f.File)
		waived := false
		candidates := append(slices.Clone(base), current...)
		seen := map[Waiver]bool{}
		for _, w := range candidates {
			if seen[w] {
				continue
			}
			seen[w] = true
			if w.File != f.File || w.Class != f.Class {
				continue
			}
			exists, overlap := codeMatch(data, w.Code, f.Where.LineRange)
			switch {
			case !activeKeys[w.RuleKey] || readErr != nil || !exists:
				notes = append(notes, "expired waiver "+f.ID)
			case w.RuleKey != f.RuleKey || !overlap:
				// Another location is a different finding, even under the same rule.
			case !slices.Contains(base, w):
				notes = append(notes, "unverified waiver "+f.ID)
			default:
				waived = true
			}
		}
		if waived {
			notes = append(notes, "waived "+f.ID)
			e.Findings = slices.DeleteFunc(e.Findings, func(x EvaluatedFinding) bool { return sameFinding(x, f.EvaluatedFinding) })
			e.GroundedFindings = slices.DeleteFunc(e.GroundedFindings, func(x EvaluatedFinding) bool { return sameFinding(x, f.EvaluatedFinding) })
		} else {
			kept = append(kept, f)
		}
	}
	return kept, notes, nil
}

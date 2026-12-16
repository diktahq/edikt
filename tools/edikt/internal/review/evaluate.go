package review

import (
	"bytes"
	"slices"
	"strconv"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/modal"
)

type RecordReceipt struct {
	Record string `json:"record"`
	State  string `json:"state"`
}

type EvaluatedFinding struct {
	Finding
	Grounded     bool    `json:"grounded"`
	FailedCheck  string  `json:"failed_check,omitempty"`
	Force        string  `json:"force"`
	RuleID       *string `json:"rule_id"`
	SentenceText string  `json:"sentence_text"`
	SentenceHash string  `json:"sentence_hash"`
}

type Evaluation struct {
	Outcome          string             `json:"outcome"`
	Reason           string             `json:"reason,omitempty"`
	Incomplete       bool               `json:"incomplete"`
	RecordsRead      []RecordReceipt    `json:"records_read"`
	Findings         []EvaluatedFinding `json:"findings"`
	GroundedFindings []EvaluatedFinding `json:"grounded_findings"`
}

// Evaluate grounds claims against issued sentences and immutable file text.
// Delivery receipts describe what was handed; opening an index copy is only a
// claim. Only GroundedFindings may enter send-back or escalation decisions.
func Evaluate(verdict Verdict, run *Run) Evaluation {
	result := Evaluation{Outcome: "not-reviewed", RecordsRead: []RecordReceipt{}, Findings: []EvaluatedFinding{}, GroundedFindings: []EvaluatedFinding{}}
	if run == nil || verdict.RunID != run.RunID {
		return result
	}
	if verdict.Status == "findings" && len(verdict.Findings) == 0 {
		result.Reason = "findings: at least one finding required"
		return result
	}
	if len(run.Records) == 0 {
		result.Incomplete = true
		result.Reason = "no records were found"
	}
	inline := slices.Contains(verdict.PartsRead, run.PromptNonce) && run.PromptNonce != ""
	for _, rec := range run.Records {
		state := rec.State
		switch state {
		case "handed":
			if !inline {
				if len(rec.Parts) == 0 {
					state = "not-delivered"
				}
				for _, name := range rec.Parts {
					delivered := false
					for _, p := range run.Parts {
						if p.Path == name && slices.Contains(verdict.PartsRead, p.Nonce) {
							delivered = true
						}
					}
					if !delivered {
						state = "not-delivered"
					}
				}
			}
		case "indexed":
			if slices.Contains(verdict.RecordsOpenedFromIndex, rec.Record) {
				state = "index-claimed"
			} else {
				continue
			}
		}
		if state == "not-delivered" {
			result.Incomplete = true
		}
		result.RecordsRead = append(result.RecordsRead, RecordReceipt{Record: rec.Record, State: state})
	}
	// Every part or its inline equivalent must attest delivery, including the diff.
	if !inline {
		for _, part := range run.Parts {
			if !slices.Contains(verdict.PartsRead, part.Nonce) {
				result.Incomplete = true
			}
		}
	}
	for _, finding := range verdict.Findings {
		evaluated := EvaluatedFinding{Finding: finding}
		sentence, exists := run.Sentences[finding.Sentence]
		switch {
		case !exists || !sentenceIssued(sentence, verdict, run):
			evaluated.FailedCheck = "sentence-handed"
		case sentence.Record != finding.Record:
			evaluated.FailedCheck = "record"
		case !sentence.Rule:
			evaluated.FailedCheck = "rule-sentence"
		default:
			status := ""
			for _, file := range run.ChangedFiles {
				if file.Path == finding.Where.File {
					status = file.Status
					break
				}
			}
			if status == "" {
				evaluated.FailedCheck = "changed-file"
			} else {
				tree := run.Tree
				if status == "D" {
					tree = run.Base.Tree
				}
				text, err := ReadAt(run.DiffRoot, tree, finding.Where.File)
				if err != nil || !rangeInside(finding.Where.LineRange, text) {
					evaluated.FailedCheck = "line-range"
				}
			}
		}
		if evaluated.FailedCheck == "" {
			evaluated.Grounded = true
			evaluated.SentenceText, evaluated.SentenceHash = sentence.Text, sentence.Hash
			evaluated.Force = "should"
			if sentence.InvariantStatement || modal.Class(sentence.Text) == "MUST" {
				evaluated.Force = "must"
			}
			evaluated.RuleID = sentence.RuleID
			result.GroundedFindings = append(result.GroundedFindings, evaluated)
		}
		result.Findings = append(result.Findings, evaluated)
	}
	switch {
	case verdict.Status == "not_reviewed":
		result.Outcome = "not-reviewed"
	case verdict.Status != "clean" && verdict.Status != "findings":
		result.Outcome = "not-reviewed"
	case result.Incomplete:
		result.Outcome = "incomplete"
	case len(verdict.Findings) > 0 && len(result.GroundedFindings) == 0:
		result.Outcome = "no-grounded-findings"
	case len(result.GroundedFindings) > 0:
		result.Outcome = "findings"
	default:
		result.Outcome = "clean"
	}
	return result
}

func sentenceIssued(sentence Sentence, verdict Verdict, run *Run) bool {
	if strings.HasPrefix(sentence.Part, "index/") {
		key := strings.TrimSuffix(strings.TrimPrefix(sentence.Part, "index/"), ".md")
		return run.Index[key] != "" && slices.Contains(verdict.RecordsOpenedFromIndex, sentence.Record)
	}
	for _, part := range run.Parts {
		if part.Path == sentence.Part {
			return true
		}
	}
	return false
}

func rangeInside(span string, text []byte) bool {
	if !linePattern.MatchString(span) {
		return false
	}
	first, last, pair := strings.Cut(span, "-")
	a, err := strconv.ParseUint(first, 10, 64)
	if err != nil || a == 0 {
		return false
	}
	b := a
	if pair {
		b, err = strconv.ParseUint(last, 10, 64)
		if err != nil || b < a {
			return false
		}
	}
	lines := bytes.Count(text, []byte{'\n'})
	if len(text) > 0 && text[len(text)-1] != '\n' {
		lines++
	}
	return b <= uint64(lines) // #nosec G115 -- bytes.Count is non-negative; the optional increment counts an unterminated line, so lines stays between 0 and len(text).
}

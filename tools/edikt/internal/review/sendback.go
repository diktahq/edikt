package review

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

func safeText(text string, limit int) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	text = strings.ReplaceAll(text, "```", "[rejected: code fence]")
	text = strings.ReplaceAll(text, "~~~", "[rejected: code fence]")
	if len(text) > limit {
		text = text[:limit]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
	}
	return text
}

// SendBackText never trusts a model's sentence text or interpolates a command.
func SendBackText(f EvaluatedFinding, run *Run) string {
	if !f.Grounded || !validTreePath(f.Where.File) || (f.Force != "must" && f.Force != "should") {
		return ""
	}
	if f.Class == "hidden-from-review" {
		return "hidden-from-review must " + safeText(f.Where.File, MaxPathBytes) + ": make this code visible in the diff"
	}
	if run == nil || !recordPattern.MatchString(f.Record) || !sentencePattern.MatchString(f.Sentence) || !linePattern.MatchString(f.Where.LineRange) {
		return ""
	}
	sentence, ok := run.Sentences[f.Sentence]
	if !ok || !sentence.Rule || sentence.Record != f.Record {
		return ""
	}
	return fmt.Sprintf("%s %s %s %s:%s | %s | problem: %s | fix: %s", safeText(f.Record, MaxIdentifierBytes), f.Sentence, f.Force, safeText(f.Where.File, MaxPathBytes), safeText(f.Where.LineRange, 64), safeText(sentence.Text, 4000), safeText(f.Problem, 2000), safeText(f.Fix, 2000))
}

// Diagnostic is safe for direct display of errors received at the command boundary.
func Diagnostic(text string) string { return safeText(text, MaxReasonBytes) }

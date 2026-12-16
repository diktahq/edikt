package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
)

func renderFixture(t *testing.T, in RenderInput) *Run {
	t.Helper()
	if in.RunID == "" {
		in.RunID = "fixture"
	}
	if in.BudgetTokens == 0 {
		in.BudgetTokens = 100000
	}
	run, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func renderRecord(id, kind, text string) Record {
	return Record{ID: id, Kind: kind, Text: text, Full: true}
}

// Mutation checked: flushing every physical line failed the wrapped paragraph
// and list item; the table row and long sentence stayed green. Restored afterward.
func TestRenderSentences(t *testing.T) {
	isolate(t)
	long := "Code MUST " + strings.Repeat("x", 1900) + "."
	text := "# Overview\n\nPlain context. Another context? `Context` here.\n\n## Decision\n\nThe service MUST retain\nthe original\ncontract. Another decision! Third decision? `Fourth decision`.\n\n- One MUST keep the item. Two sentences stay together.\n  Wrapped item continues.\n\n| Field | MUST remain stable. Another sentence. |\n\n```go\n// MUST never number code\n```\n\n## Context\n\n" + long + "\n"
	run := renderFixture(t, RenderInput{Records: RoutedRecords{Records: []Record{renderRecord("ADR-001", "adr", text)}}})
	for i, want := range []string{"The service MUST retain the original contract.", "- One MUST keep the item. Two sentences stay together. Wrapped item continues.", "| Field | MUST remain stable. Another sentence. |", long} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			found := false
			for key, s := range run.Sentences {
				if s.Text == want {
					found = true
					if !strings.Contains(run.Prompt, key+" [ADR-001] "+want+"\n") {
						t.Fatalf("not one rendered line: %q", want)
					}
					h := sha256.Sum256([]byte(want))
					if s.Hash != hex.EncodeToString(h[:]) {
						t.Fatal("wrong sentence hash")
					}
				}
			}
			if !found {
				t.Fatalf("sentence missing: %q in %+v", want, run.Sentences)
			}
		})
	}
	for _, s := range run.Sentences {
		if strings.Contains(s.Text, "Plain context") || strings.Contains(s.Text, "number code") {
			t.Fatalf("context numbered: %+v", s)
		}
	}
	if !strings.Contains(run.Prompt, "// MUST never number code\n") {
		t.Fatal("code context omitted")
	}
}

func TestRenderSentencesUnicodeAndHeadings(t *testing.T) {
	isolate(t)
	run := renderFixture(t, RenderInput{Records: RoutedRecords{Records: []Record{renderRecord("ADR-001", "adr", "# MUST retain this heading\n\n## Decision\nFirst decision. Égalité remains. `Third decision`.\n\n## Context\n\n~~~text\nMUST keep this context unnumbered.\n~~~\n")}}})
	want := []string{"# MUST retain this heading", "First decision.", "Égalité remains.", "`Third decision`."}
	texts := []string{}
	for _, s := range run.Sentences {
		texts = append(texts, s.Text)
	}
	slices.Sort(want)
	slices.Sort(texts)
	if !slices.Equal(want, texts) {
		t.Fatalf("sentences %q, want %q", texts, want)
	}
}

func TestRenderDeterministic(t *testing.T) {
	isolate(t)
	in := RenderInput{RunID: "same", Records: RoutedRecords{Records: []Record{renderRecord("INV-001", "inv", "## Statement\nKeep this.\n"), {ID: "ADR-001", Kind: "adr", Text: "## Decision\nCode MUST persist.\n"}}}, Diff: "diff data\n"}
	a, b := renderFixture(t, in), renderFixture(t, in)
	strip := regexp.MustCompile(`nonce: [0-9a-f]{32}`)
	if strip.ReplaceAllString(a.Prompt, "nonce: X") != strip.ReplaceAllString(b.Prompt, "nonce: X") || a.README != b.README || !reflect.DeepEqual(a.Index, b.Index) || !reflect.DeepEqual(a.Sentences, b.Sentences) {
		t.Fatal("render changed beyond nonces")
	}
	if a.Prompt == b.Prompt {
		t.Fatal("nonce reused")
	}
	dir := filepath.Join(t.TempDir(), "run")
	if err := a.Write(dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"README.md": a.README, "prompt.md": a.Prompt, "index/ADR-001.md": a.Index["ADR-001"]} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestPartLimits(t *testing.T) {
	isolate(t)
	for _, text := range []string{strings.Repeat("Code MUST hold.\n\n", 1800), strings.Repeat("Code MUST "+strings.Repeat("x", 1900)+".\n\n", 45)} {
		run := renderFixture(t, RenderInput{Records: RoutedRecords{Records: []Record{renderRecord("INV-001", "inv", text)}}, BudgetTokens: 1000000})
		if len(run.Parts) < 3 {
			t.Fatalf("not split: %d", len(run.Parts))
		}
		for _, p := range run.Parts {
			if len(p.Content) > 24_000 || strings.Count(p.Content, "\n") > 600 {
				t.Fatalf("part exceeds caps: %d bytes %d lines", len(p.Content), strings.Count(p.Content, "\n"))
			}
		}
	}
	_, err := Render(RenderInput{RunID: "huge", BudgetTokens: 100000, Records: RoutedRecords{Records: []Record{renderRecord("INV-001", "inv", "## Statement\nMUST "+strings.Repeat("x", 25000))}}})
	if !errors.Is(err, ErrOverBudget) {
		t.Fatalf("oversized unsplittable sentence: want ErrOverBudget, got %v", err)
	}
}

func TestPartNonces(t *testing.T) {
	isolate(t)
	run := renderFixture(t, RenderInput{Records: RoutedRecords{Records: []Record{renderRecord("INV-001", "inv", strings.Repeat("Keep this.\n\n", 1300))}}})
	seen := map[string]bool{}
	last := -1
	for _, p := range run.Parts {
		if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(p.Nonce) || seen[p.Nonce] || !strings.HasSuffix(p.Content, "nonce: "+p.Nonce+"\n") {
			t.Fatalf("bad nonce: %+v", p)
		}
		seen[p.Nonce] = true
		at := strings.Index(run.README, p.Path)
		if at <= last {
			t.Fatal("parts missing or unordered in README")
		}
		last = at
	}
	if seen[run.PromptNonce] || !strings.HasSuffix(run.Prompt, "nonce: "+run.PromptNonce+"\n") || strings.Count(run.Prompt, "nonce: ") != 1 {
		t.Fatal("inline prompt nonce contract")
	}
}

func TestBudget(t *testing.T) {
	isolate(t)
	in := RenderInput{RunID: "budget", Diff: "small diff\n", Records: RoutedRecords{Records: []Record{renderRecord("INV-001", "inv", "## Statement\nKeep it.\n"), renderRecord("ADR-001", "adr", "## Decision\nMUST "+strings.Repeat("large ", 200)+".\n"), renderRecord("ADR-002", "adr", "## Decision\nMUST "+strings.Repeat("small ", 50)+".\n")}}}
	full := renderFixture(t, in)
	in.BudgetTokens = (full.InputBytes - 700) / 4
	run := renderFixture(t, in)
	if run.InputBytes != len(run.Prompt) {
		t.Fatalf("budget measured %d bytes, emitted %d", run.InputBytes, len(run.Prompt))
	}
	if run.InputBytes > in.BudgetTokens*4 || !strings.Contains(run.Index["ADR-001"], "MUST large") || run.Index["ADR-002"] != "" {
		t.Fatalf("wrong eviction: %+v", run.Records)
	}
	result := Evaluate(Verdict{RunID: run.RunID, Status: "clean", PartsRead: []string{run.PromptNonce}}, run)
	if result.Outcome != "incomplete" || !result.Incomplete {
		t.Fatalf("dropped record called clean: %+v", result)
	}
	in.BudgetTokens = 1
	run, err := Render(in)
	if !errors.Is(err, ErrOverBudget) || run != nil {
		t.Fatalf("over budget produced a run: %+v %v", run, err)
	}
}

func evaluationFixture(t *testing.T) (*Run, Verdict, string) {
	t.Helper()
	r := repo(t)
	put(t, r, "keep.go", "one\ntwo\n")
	put(t, r, "gone.go", "one\ntwo\nthree\n")
	b := save(t, r)
	put(t, r, "keep.go", "one\ntwo\nthree\n")
	if err := os.Remove(filepath.Join(r, "gone.go")); err != nil {
		t.Fatal(err)
	}
	tree := snap(t, r)
	changed, err := ChangedFiles(r, b, tree)
	if err != nil {
		t.Fatal(err)
	}
	run := renderFixture(t, RenderInput{DiffRoot: r, Base: Base{Tree: b}, Tree: tree, ChangedFiles: changed, Records: RoutedRecords{Records: []Record{renderRecord("INV-001", "inv", "## Statement\nKeep this.\n")}}})
	key := ""
	for k, s := range run.Sentences {
		if s.Text == "Keep this." {
			key = k
		}
	}
	if key == "" {
		t.Fatal("missing rule")
	}
	v := Verdict{RunID: run.RunID, Status: "findings", PartsRead: []string{run.PromptNonce}, Findings: []Finding{{Record: "INV-001", Sentence: key, Class: "violation", Where: Location{File: "keep.go", LineRange: "1-3"}, Problem: "problem", Fix: "fix"}}}
	return run, v, key
}

// Mutation checked: bypassing record ownership failed finding 2 while valid
// finding 0 and deleted-file finding 6 stayed green. Restored afterward.
func TestGrounding(t *testing.T) {
	isolate(t)
	run, v, key := evaluationFixture(t)
	valid := v.Findings[0]
	v.Findings = []Finding{valid, valid, valid, valid, valid, valid, valid}
	v.Findings[1].Sentence = "S9999"
	v.Findings[2].Record = "INV-999"
	v.Findings[3].Where.File = "other.go"
	v.Findings[4].Where.LineRange = "4-5"
	run.Sentences["S9000"] = Sentence{Record: "INV-001", Text: "context", Part: run.Sentences[key].Part}
	v.Findings[5].Sentence = "S9000"
	v.Findings[6].Where = Location{File: "gone.go", LineRange: "1-3"}
	got := Evaluate(v, run)
	checks := []string{"", "sentence-handed", "record", "changed-file", "line-range", "rule-sentence", ""}
	for i, f := range got.Findings {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			if f.Grounded != (i == 0 || i == 6) || f.FailedCheck != checks[i] {
				t.Fatalf("finding %d: %+v", i, f)
			}
		})
	}
	if len(got.GroundedFindings) != 2 {
		t.Fatalf("ungrounded relayed: %+v", got)
	}
}

func TestAllUngrounded(t *testing.T) {
	isolate(t)
	run, v, _ := evaluationFixture(t)
	v.Findings[0].Sentence = "S9999"
	if got := Evaluate(v, run); got.Outcome != "no-grounded-findings" || len(got.GroundedFindings) != 0 {
		t.Fatalf("%+v", got)
	}
}

// Mutation checked: using the snapshot for deletions failed valid while the
// out-of-bounds control stayed green. Restored afterward.
func TestDeletedFileGrounded(t *testing.T) {
	isolate(t)
	run, v, _ := evaluationFixture(t)
	v.Findings[0].Where = Location{File: "gone.go", LineRange: "2-3"}
	t.Run("valid", func(t *testing.T) {
		if got := Evaluate(v, run); !got.Findings[0].Grounded {
			t.Fatalf("%+v", got)
		}
	})
	v.Findings[0].Where.LineRange = "3-4"
	t.Run("outside", func(t *testing.T) {
		if got := Evaluate(v, run); got.Findings[0].Grounded {
			t.Fatal("past base EOF grounded")
		}
	})
	for _, span := range []string{"0", "0-1", "3-1", "18446744073709551616", "x"} {
		v.Findings[0].Where.LineRange = span
		if Evaluate(v, run).Findings[0].Grounded {
			t.Fatalf("bad span grounded: %s", span)
		}
	}
}

func TestPartsRead(t *testing.T) {
	isolate(t)
	records := []Record{}
	for i := 1; i <= 6; i++ {
		records = append(records, renderRecord(fmt.Sprintf("INV-%03d", i), "inv", "## Statement\nKeep "+strings.Repeat("x", 13000)+".\n"))
	}
	run := renderFixture(t, RenderInput{Records: RoutedRecords{Records: records}})
	if len(run.Parts) != 6 {
		t.Fatalf("want six parts: %d", len(run.Parts))
	}
	nonces := []string{}
	for _, p := range run.Parts[:5] {
		nonces = append(nonces, p.Nonce)
	}
	got := Evaluate(Verdict{RunID: run.RunID, Status: "clean", PartsRead: nonces}, run)
	if !got.Incomplete || got.Outcome != "incomplete" {
		t.Fatalf("%+v", got)
	}
	for _, rec := range got.RecordsRead {
		want := "handed"
		if rec.Record == "INV-006" {
			want = "not-delivered"
		}
		if rec.State != want {
			t.Fatalf("receipt %+v", rec)
		}
	}
	got = Evaluate(Verdict{RunID: run.RunID, Status: "clean", PartsRead: []string{run.PromptNonce}}, run)
	if got.Incomplete || got.Outcome != "clean" {
		t.Fatalf("inline delivery %+v", got)
	}
}

func TestNoncesClaimDelivery(t *testing.T) {
	isolate(t)
	run, v, _ := evaluationFixture(t)
	v.PartsRead = []string{"invented"}
	got := Evaluate(v, run)
	if !got.Incomplete || got.RecordsRead[0].State != "not-delivered" {
		t.Fatalf("%+v", got)
	}
	data, err := json.Marshal(struct {
		Run    *Run
		Result Evaluation
	}{run, got})
	if err != nil {
		t.Fatal(err)
	}
	for _, phrase := range []string{"read in full", "was read"} {
		if strings.Contains(strings.ToLower(string(data)), phrase) {
			t.Fatalf("unsupported reading claim: %s", phrase)
		}
	}
	run = renderFixture(t, RenderInput{Records: RoutedRecords{Records: []Record{{ID: "ADR-001", Kind: "adr", Text: "## Decision\nMUST persist.\n"}}}})
	v = Verdict{RunID: run.RunID, Status: "clean", PartsRead: []string{run.PromptNonce}, RecordsOpenedFromIndex: []string{"ADR-001"}}
	if got := Evaluate(v, run); got.RecordsRead[0].State != "index-claimed" {
		t.Fatalf("%+v", got)
	}
	v.RecordsOpenedFromIndex = nil
	if got := Evaluate(v, run); len(got.RecordsRead) != 0 || got.Incomplete {
		t.Fatalf("unclaimed index entry is not a delivery claim: %+v", got)
	}
}

func TestDerivedForce(t *testing.T) {
	isolate(t)
	for i, tc := range []struct{ kind, section, text, want string }{{"inv", "Statement", "Keep everything.", "must"}, {"adr", "Decision", "Code MUST NOT fail.", "must"}, {"adr", "Decision", "Code SHOULD stay but MUST persist.", "must"}, {"adr", "Decision", "Code SHOULD persist.", "should"}, {"adr", "Decision", "Retain everything.", "should"}, {"adr", "Context", "Code must never disappear.", "must"}, {"adr", "Decision", "Code may move but MUST persist.", "must"}, {"adr", "Context", "No component may bypass this.", "must"}} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			run, v, _ := evaluationFixture(t)
			id := "ADR-001"
			if tc.kind == "inv" {
				id = "INV-001"
			}
			rendered := renderFixture(t, RenderInput{Records: RoutedRecords{Records: []Record{renderRecord(id, tc.kind, "## "+tc.section+"\n"+tc.text+"\n")}}})
			rendered.DiffRoot, rendered.Base, rendered.Tree, rendered.ChangedFiles = run.DiffRoot, run.Base, run.Tree, run.ChangedFiles
			keys := []string{}
			for k := range rendered.Sentences {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			v.RunID = rendered.RunID
			v.PartsRead = []string{rendered.PromptNonce}
			v.Findings[0].Record = id
			v.Findings[0].Sentence = keys[len(keys)-1]
			got := Evaluate(v, rendered)
			if !got.Findings[0].Grounded || got.Findings[0].Force != tc.want || got.Findings[0].RuleID != nil {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestRenderSentencesMarkup(t *testing.T) {
	isolate(t)
	for _, kind := range []string{"adr", "inv"} {
		for _, markup := range []string{"|---|---|", "| :--- | ---: |", "---", "<!-- Code MUST stay hidden. -->", "<!--\nCode MUST stay hidden.\n-->"} {
			t.Run(kind+"/"+markup, func(t *testing.T) {
				section, id := "Decision", "ADR-001"
				if kind == "inv" {
					section, id = "Statement", "INV-001"
				}
				run := renderFixture(t, RenderInput{Records: RoutedRecords{Records: []Record{renderRecord(id, kind, "## "+section+"\n"+markup+"\n| Keep | this row |\n")}}})
				if len(run.Sentences) != 1 {
					t.Fatalf("markup numbered: %+v", run.Sentences)
				}
				for _, s := range run.Sentences {
					if s.Text != "| Keep | this row |" {
						t.Fatalf("real row lost: %+v", s)
					}
				}
				if !strings.Contains(run.Prompt, markup) {
					t.Fatal("markup context lost")
				}
			})
		}
	}
}

func TestEvaluateNoRecords(t *testing.T) {
	isolate(t)
	run := renderFixture(t, RenderInput{Diff: "code change\n"})
	got := Evaluate(Verdict{RunID: run.RunID, Status: "clean", PartsRead: []string{run.PromptNonce}}, run)
	// Check the serialized result so this test is red before Reason is added.
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if got.Outcome != "incomplete" || !got.Incomplete || !strings.Contains(strings.ToLower(result.Reason), "no records were found") {
		t.Fatalf("empty review: %s", data)
	}
}

func TestEvaluateEmptyFindings(t *testing.T) {
	isolate(t)
	run, v, _ := evaluationFixture(t)
	v.Findings = nil
	got := Evaluate(v, run)
	if got.Outcome != "not-reviewed" {
		t.Fatalf("malformed findings verdict: %+v", got)
	}
}

func TestIndexLimits(t *testing.T) {
	isolate(t)
	for _, tc := range []struct{ name, text string }{
		{"lines", strings.Repeat("Code MUST hold.\n\n", 900)},
		{"bytes", strings.Repeat("Code MUST "+strings.Repeat("x", 1900)+".\n\n", 45)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := renderRecord("ADR-001", "adr", tc.text)
			rec.Full = false
			run := renderFixture(t, RenderInput{Records: RoutedRecords{Records: []Record{rec}}})
			dir := filepath.Join(t.TempDir(), "run")
			if err := run.Write(dir); err != nil {
				t.Fatal(err)
			}
			var paths []string
			err := filepath.WalkDir(filepath.Join(dir, "index"), func(p string, d os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() {
					return nil
				}
				data, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				if len(data) > 24_000 || strings.Count(string(data), "\n") > 600 {
					t.Errorf("index exceeds caps: %d bytes, %d lines", len(data), strings.Count(string(data), "\n"))
				}
				relative, err := filepath.Rel(dir, p)
				if err != nil {
					return err
				}
				paths = append(paths, filepath.ToSlash(relative))
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(paths) < 2 {
				t.Fatal("index not split")
			}
			for _, p := range paths {
				if !strings.Contains(run.Prompt, p) {
					t.Errorf("index file not discoverable: %s", p)
				}
			}
			for _, s := range run.Sentences {
				if !slices.Contains(paths, s.Part) {
					t.Fatalf("sentence points outside index chunks: %+v", s)
				}
				data, err := os.ReadFile(filepath.Join(dir, s.Part))
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(data), s.Text) {
					t.Fatalf("wrong chunk: %+v", s)
				}
				v := Verdict{RecordsOpenedFromIndex: []string{s.Record}}
				if !sentenceIssued(s, v, run) {
					t.Fatalf("index sentence not issued: %+v", s)
				}
			}
		})
	}
}

func TestIndexOversizedLine(t *testing.T) {
	isolate(t)
	rec := renderRecord("ADR-001", "adr", "## Decision\nMUST "+strings.Repeat("x", 24_001))
	rec.Full = false
	run, err := Render(RenderInput{RunID: "huge-index", BudgetTokens: 100000, Records: RoutedRecords{Records: []Record{rec}}})
	if !errors.Is(err, ErrOverBudget) || run != nil {
		t.Fatalf("unsplittable index line: run returned %t, err %v", run != nil, err)
	}
}

func TestRenderSentencesInlineComments(t *testing.T) {
	isolate(t)
	for _, text := range []string{
		"Keep <!-- Code MUST be hidden. --> this rule.",
		"Keep <!-- Code MUST\nbe hidden. --> this rule.",
		"<!-- first --> <!-- Code MUST\nbe hidden. -->\nKeep this rule.",
	} {
		t.Run(text, func(t *testing.T) {
			run := renderFixture(t, RenderInput{Records: RoutedRecords{Records: []Record{renderRecord("INV-001", "inv", "## Statement\n"+text+"\n")}}})
			if len(run.Sentences) != 1 {
				t.Fatalf("comment affected sentences: %+v", run.Sentences)
			}
			for _, s := range run.Sentences {
				if s.Text != "Keep this rule." {
					t.Fatalf("comment in rule: %+v", s)
				}
			}
			if !strings.Contains(run.Prompt, "<!--") {
				t.Fatal("comment context lost")
			}
		})
	}
}

func TestReviewerLineRangeInstructions(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	template, err := os.ReadFile("../../../../templates/agents/edikt-reviewer.md")
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "templates/agents/edikt-reviewer.md", string(template))
	if err := codexhooks.CompileReviewerAgent(root, "subagent"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, codexhooks.ReviewerAgentPath))
	if err != nil {
		t.Fatal(err)
	}
	var instructions string
	for line := range strings.SplitSeq(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "developer_instructions = "); ok {
			if err := json.Unmarshal([]byte(value), &instructions); err != nil {
				t.Fatal(err)
			}
		}
	}
	run := renderFixture(t, RenderInput{Diff: "diff --git a/code.go b/code.go\n"})
	dir := filepath.Join(t.TempDir(), "run")
	if err := run.Write(dir); err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for name, output := range map[string]string{
		"generated agent instructions": instructions,
		"run README":                   string(readme),
	} {
		t.Run(name, func(t *testing.T) {
			want := `line_range is a JSON string for one line ("42") or an inclusive span ("42-58"), never an array or a number.`
			if !strings.Contains(strings.Join(strings.Fields(output), " "), want) {
				t.Fatalf("%s does not state the line_range string format", name)
			}
		})
	}
}

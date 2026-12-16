package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

const RunTimeoutSeconds = 1200

var lanePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var modelPattern = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,128}$`)

type Request struct {
	Lane, Trigger, Worktree string
	Loop                    bool
	SystemPrompt            func() (string, error)
}
type Service struct{ GovernanceRoot string }
type Session struct {
	RunID          string     `json:"run_id"`
	Lane           string     `json:"lane"`
	Trigger        string     `json:"trigger"`
	DiffRoot       string     `json:"diff_root"`
	Branch         string     `json:"branch"`
	Base           Base       `json:"base"`
	Tree           string     `json:"tree"`
	Round          int        `json:"round"`
	ReviewID       string     `json:"review_id"`
	Previous       RoundState `json:"previous"`
	Responses      []string   `json:"responses"`
	TimeoutSeconds int        `json:"timeout_s"`
	CreatedAt      time.Time  `json:"created_at"`
	Consumed       bool       `json:"consumed"`
	Config         Config     `json:"config"`
	Input          *Run       `json:"input"`
	SystemPrompt   string     `json:"-"`
}
type LaunchLock struct {
	Tree      string    `json:"tree"`
	Round     int       `json:"round"`
	ExpiresAt time.Time `json:"expires_at"`
	RunID     string    `json:"run_id"`
}
type Result struct {
	Code       int         `json:"code"`
	Outcome    string      `json:"outcome"`
	Text       string      `json:"text"`
	Model      string      `json:"model,omitempty"`
	Evaluation *Evaluation `json:"evaluation,omitempty"`
}

func result(code int, outcome, reason string) Result {
	text := outcome
	if reason != "" {
		text += " " + safeText(reason, MaxReasonBytes)
	}
	return Result{Code: code, Outcome: outcome, Text: text}
}
func failure(err error) Result { return result(21, "not-reviewed", err.Error()) }
func ValidateLane(lane string) error {
	if !lanePattern.MatchString(lane) || lane == "." || lane == ".." {
		return errors.New("invalid lane")
	}
	return nil
}
func ValidateModel(model string) error {
	if model != "" && !modelPattern.MatchString(model) {
		return errors.New("invalid model")
	}
	return nil
}

// Outcome is ordered: binding findings win over incomplete delivery, which
// itself wins over advisory findings and any clean claim.
func Outcome(status string, e Evaluation) Result {
	if status != "clean" && status != "findings" {
		return result(21, "not-reviewed", e.Reason)
	}
	for _, f := range e.GroundedFindings {
		if f.Grounded && f.Force == "must" {
			reason := "sent back"
			if e.Incomplete {
				reason += "; incomplete"
			}
			return result(20, "findings", reason)
		}
	}
	if e.Incomplete {
		return result(21, "incomplete", e.Reason)
	}
	if len(e.GroundedFindings) > 0 {
		return result(0, "surfaced", "grounded should findings")
	}
	if status == "findings" {
		return result(24, "no-grounded-findings", "")
	}
	return result(0, "clean", "")
}
func openState(gov string) (*os.Root, error) {
	root, err := os.OpenRoot(gov)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	const dir = ".edikt/state/review"
	if err := root.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return root.OpenRoot(dir)
}
func atomicFile(root *os.Root, name string, data []byte) error {
	id := nonce()
	var err error
	tmp := filepath.Join(filepath.Dir(name), ".write-"+id)
	if err = root.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	return root.Rename(tmp, name)
}
func writeJSON(root *os.Root, name string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return atomicFile(root, name, b)
}
func readJSON(root *os.Root, name string, value any) error {
	b, err := root.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, value)
}
func cacheKey(s Session) string {
	h := sha256.Sum256([]byte(strings.Join([]string{s.DiffRoot, s.Branch, s.Lane, s.Tree, s.Base.Tree, s.Base.RecordsTree, s.Base.ConfigTree, fmt.Sprint(s.Round)}, "\x00")))
	return "results/" + hex.EncodeToString(h[:]) + ".json"
}

// stateTransaction serializes short filesystem transitions across lanes, whose
// dotted names can overlap each other's lock paths. The kernel releases this
// advisory lock on exit; the reviewer lifetime is protected separately.
func stateTransaction(root *os.Root) (*os.File, error) {
	if err := root.MkdirAll("run", 0700); err != nil {
		return nil, err
	}
	f, err := root.OpenFile(".transaction.guard", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, fmt.Errorf("state transaction: %w", err)
	}
	return f, nil
}

var snapshotTempPattern = regexp.MustCompile(`^\.(stage|old|record)-[0-9a-f]{32}$`)

// Called under the state transaction: no live writer can own these staging
// directories. Remove leftovers from interrupted prepares/records as well.
func removeSnapshotTemps(root *os.Root) error {
	dir, err := root.Open("run")
	if err != nil {
		return err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if snapshotTempPattern.MatchString(entry.Name()) {
			if err := root.RemoveAll("run/" + entry.Name()); err != nil {
				return err
			}
		}
	}
	return nil
}

// acquireLaunch never uses a pid: the prepare process exits before dispatch.
func acquireLaunch(root *os.Root, lane string, lock LaunchLock) error {
	path := "run/" + lane + ".lock"
	if err := root.MkdirAll("run", 0700); err != nil {
		return err
	}
	for attempt := 0; attempt < 3; attempt++ {
		f, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			b, e := json.Marshal(lock)
			if e == nil {
				_, e = f.Write(b)
			}
			e = errors.Join(e, f.Close())
			if e != nil {
				root.Remove(path)
			}
			return e
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		data, err := root.ReadFile(path)
		if err != nil {
			return err
		}
		var previous LaunchLock
		// Empty or corrupt locks cannot establish a live reviewer lease.
		if err := json.Unmarshal(data, &previous); err == nil && previous.ExpiresAt.After(time.Now()) {
			return errors.New("already running")
		}
		if err = root.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return errors.New("already running")
}
func releaseLaunch(root *os.Root, lane, runID string) error {
	var lock LaunchLock
	path := "run/" + lane + ".lock"
	if err := readJSON(root, path, &lock); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if lock.RunID != runID {
		return nil
	}
	return root.Remove(path)
}

func (svc Service) Prepare(req Request) (out Result) {
	if req.Lane == "" {
		req.Lane = "local"
	}
	if req.Trigger == "" {
		req.Trigger = "on-request"
	}
	if err := ValidateLane(req.Lane); err != nil {
		return failure(err)
	}
	if !slices.Contains([]string{"on-request", "pre-pr", "phase-end", "coordinator-step"}, req.Trigger) {
		return failure(errors.New("invalid trigger"))
	}
	if _, child := os.LookupEnv("EDIKT_REVIEW_CHILD"); child {
		return failure(errors.New("nested review child"))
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
	started := time.Now().UTC()
	s := Session{RunID: nonce(), ReviewID: nonce(), Lane: req.Lane, Trigger: req.Trigger, DiffRoot: diff, CreatedAt: started, Config: Config{Mode: "unknown"}}
	cached := false
	defer func() {
		if out.Code == 10 || cached {
			return
		}
		if e := AppendEvent(reviewEvent(gov, s, out, roundReport{}, "", time.Now())); e != nil {
			out = failure(fmt.Errorf("review event: %w", e))
		}
	}()
	base, err := ResolveBaseFrom(gov, diff)
	if err != nil {
		return failure(err)
	}
	s.Base = base
	cfg, err := ResolveConfig(gov, diff, base)
	if err != nil {
		return failure(err)
	}
	if req.Loop {
		cfg.Mode = cfg.Loop
	}
	s.Config = cfg
	if cfg.Mode == "off" {
		if req.Loop {
			state, err := openState(gov)
			if err != nil {
				return failure(err)
			}
			defer state.Close()
			out := result(0, "off", "loop review off")
			if err := writeJSON(state, "lanes/"+req.Lane+".json", struct {
				Lane   string `json:"lane"`
				Result Result `json:"lane_result"`
			}{req.Lane, out}); err != nil {
				return failure(err)
			}
			return out
		}
		return result(0, "off", "")
	}
	if req.SystemPrompt != nil {
		s.SystemPrompt, err = req.SystemPrompt()
		if err != nil {
			return failure(err)
		}
	}
	state, err := openState(gov)
	if err != nil {
		return failure(err)
	}
	defer state.Close()
	transaction, err := stateTransaction(state)
	if err != nil {
		return failure(err)
	}
	defer transaction.Close()
	if err := removeSnapshotTemps(state); err != nil {
		return failure(err)
	}
	stage := "run/.stage-" + s.RunID
	if err := state.Mkdir(stage, 0700); err != nil {
		return failure(err)
	}
	defer state.RemoveAll(stage)
	store := snapshotObjects{governanceRoot: gov, dir: stage + "/objects"}
	previousStore := snapshotObjects{governanceRoot: gov, dir: "run/" + s.Lane + "/objects", optional: true}
	stores := []snapshotObjects{store, previousStore}
	tree, err := SnapshotTree(diff, store)
	if err != nil {
		return failure(err)
	}
	s.Tree = tree
	changed, err := ChangedFiles(diff, base.Tree, tree, stores...)
	if err != nil {
		return failure(err)
	}
	hidden, err := HiddenFromReview(diff, base.Tree, tree, stores...)
	if err != nil {
		return failure(err)
	}
	branch, err := reviewBranch(diff)
	if err != nil {
		return failure(err)
	}
	id := s.RunID
	s.Branch, s.Round, s.TimeoutSeconds = branch, 1, RunTimeoutSeconds
	rs, err := loadRounds(state, s)
	if err != nil {
		return failure(err)
	}
	restarting := false
	if rs.Status == "escalated" {
		if rs.EscalatedTree == tree {
			cached = true
			return escalation(rs)
		}
		restarting = true
		rs = RoundState{ReviewID: nonce(), Status: "open"}
	}
	if len(changed) == 0 && len(hidden) == 0 {
		return result(23, "nothing-to-review", "")
	}
	s.ReviewID = rs.ReviewID
	s.Round = rs.Round + 1
	s.Previous = rs
	badResponses := 0
	history := ""
	if rs.Round > 0 {
		var previous Session
		e := readJSON(state, "run/"+s.Lane+"/run.json", &previous)
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return failure(e)
		}
		var data []byte
		if previous.ReviewID == rs.ReviewID {
			data, e = state.ReadFile("run/" + s.Lane + "/responses.txt")
		}
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return failure(e)
		}
		s.Responses, badResponses = responseLines(data, rs.Open)
		var since []ChangedFile
		if len(rs.Rounds) > 0 {
			since, err = ChangedFiles(diff, rs.Rounds[len(rs.Rounds)-1].Tree, tree, stores...)
			if err != nil {
				return failure(err)
			}
		}
		history = roundHistory(rs, s.Responses, since)
	}
	if err = acquireLaunch(state, s.Lane, LaunchLock{Tree: tree, Round: s.Round, RunID: id, ExpiresAt: s.CreatedAt.Add(time.Duration(s.TimeoutSeconds) * time.Second)}); err != nil {
		return failure(err)
	}
	keep := false
	defer func() {
		if !keep {
			if e := releaseLaunch(state, s.Lane, id); e != nil {
				out = failure(e)
			}
		}
	}()
	var stored Result
	err = readJSON(state, cacheKey(s), &stored)
	if err == nil {
		if !restarting && rs.Round == 0 && ((stored.Code == 0 && slices.Contains([]string{"clean", "surfaced"}, stored.Outcome)) || (stored.Code == 24 && stored.Outcome == "no-grounded-findings")) {
			cached = true
			return stored
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return failure(fmt.Errorf("stored result: %w", err))
	}
	records, err := RouteRecords(diff, base, changed)
	if err != nil {
		return failure(err)
	}
	patch, err := Diff(diff, base.Tree, tree, stores...)
	if err != nil {
		return failure(err)
	}
	s.Input, err = Render(RenderInput{RunID: id, DiffRoot: diff, Base: base, Tree: tree, ChangedFiles: changed, Records: records, Diff: patch, BudgetTokens: cfg.BudgetTokens, History: history})
	if err != nil {
		if errors.Is(err, ErrOverBudget) {
			reason := err.Error()
			if base.Empty {
				reason += "; no upstream or clean base: the whole history is the diff; review on a branch"
			}
			return result(21, "over-budget", reason)
		}
		return failure(err)
	}
	retain := []string{base.Tree, base.RecordsTree}
	if base.ConfigTree != "" {
		retain = append(retain, base.ConfigTree)
	}
	if len(rs.Rounds) > 0 {
		retain = append(retain, rs.Rounds[len(rs.Rounds)-1].Tree)
	}
	if err := retainTrees(diff, retain, previousStore, store); err != nil {
		return failure(err)
	}
	if err = writeSession(state, s); err != nil {
		return failure(err)
	}
	keep = true
	detail := "dispatch needed"
	if badResponses > 0 {
		detail += fmt.Sprintf("; %d not understood", badResponses)
	}
	return result(10, "dispatch-needed", detail)
}

func writeSession(root *os.Root, s Session) error {
	dest := "run/" + s.Lane
	// Dotted lane names may coincide with another lane's lock or guard file.
	// A run directory may replace only a prior directory, never either lock.
	if info, err := root.Lstat(dest); err == nil {
		if !info.IsDir() {
			return errors.New("already running: lane path conflicts with a lock")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	stage := "run/.stage-" + s.RunID
	if err := root.Mkdir(stage, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	defer root.RemoveAll(stage)
	files := map[string]string{"README.md": s.Input.README, "prompt.md": s.Input.Prompt, "sysprompt": s.SystemPrompt}
	if len(s.Responses) > 0 {
		files["responses.txt"] = strings.Join(s.Responses, "\n") + "\n"
	}
	for _, p := range s.Input.Parts {
		files[p.Path] = p.Content
	}
	for id, content := range s.Input.Index {
		files["index/"+id+".md"] = content
	}
	for name, content := range files {
		if err := atomicFile(root, stage+"/"+name, []byte(content)); err != nil {
			return err
		}
	}
	for _, dir := range []string{"parts", "index"} {
		if err := root.MkdirAll(stage+"/"+dir, 0700); err != nil {
			return err
		}
	}
	if err := writeJSON(root, stage+"/run.json", s); err != nil {
		return err
	}
	old := "run/.old-" + s.RunID
	if err := root.Rename(dest, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	defer root.RemoveAll(old)
	return root.Rename(stage, dest)
}

func (svc Service) Record(lane, model string) (out Result) {
	return svc.record(lane, model, nil)
}

// RecordData validates a reply supplied by a caller through the same path as
// the run's verdict file. Input failures still consume the issued run.
func (svc Service) RecordData(lane, model string, data []byte, inputErr error) Result {
	return svc.record(lane, model, func() ([]byte, error) { return data, inputErr })
}

func (svc Service) record(lane, model string, input func() ([]byte, error)) (out Result) {
	if lane == "" {
		lane = "local"
	}
	if err := ValidateLane(lane); err != nil {
		return failure(err)
	}
	if err := ValidateModel(model); err != nil {
		return failure(err)
	}
	if model == "" {
		model = "unknown"
	}
	state, err := openState(svc.GovernanceRoot)
	if err != nil {
		return failure(err)
	}
	defer state.Close()
	transaction, err := stateTransaction(state)
	if err != nil {
		return failure(err)
	}
	defer transaction.Close()
	if err := removeSnapshotTemps(state); err != nil {
		return failure(err)
	}
	path := "run/" + lane + "/run.json"
	var s Session
	if err = readJSON(state, path, &s); err != nil {
		return result(21, "not-reviewed", "run-id-mismatch: no issued run")
	}
	if s.RunID == "" || s.Lane != lane || s.Input == nil || s.Input.RunID != s.RunID {
		return result(21, "not-reviewed", "run-id-mismatch: invalid issued run")
	}
	if s.Consumed {
		return result(21, "not-reviewed", "run-id-consumed")
	}
	if input == nil {
		input = func() ([]byte, error) { return state.ReadFile("run/" + lane + "/verdict.json") }
	}
	data, readErr := input()
	var envelope struct {
		RunID string `json:"run_id"`
	}
	if json.Unmarshal(data, &envelope) == nil && envelope.RunID != "" && envelope.RunID != s.RunID {
		return result(21, "not-reviewed", "run-id-mismatch")
	}
	s.Consumed = true
	var report roundReport
	defer func() {
		if p := recover(); p != nil {
			out = failure(fmt.Errorf("panic: %v", p))
		}
		if e := releaseLaunch(state, lane, s.RunID); e != nil {
			out = failure(e)
		}
		if e := writeRecap(state, s, out, report); e != nil {
			out = failure(fmt.Errorf("recap: %w", e))
		}
		event := reviewEvent(svc.GovernanceRoot, s, out, report, model, time.Now())
		if e := AppendEvent(event); e != nil {
			out = failure(fmt.Errorf("review event: %w", e))
		}
		if e := writeJSON(state, cacheKey(s), out); e != nil {
			out = failure(e)
		}
	}()
	if err = writeJSON(state, path, s); err != nil {
		return failure(err)
	}
	if readErr != nil {
		return failure(fmt.Errorf("verdict: %w", readErr))
	}
	if err = ValidateDiffRoot(svc.GovernanceRoot, s.DiffRoot); err != nil {
		return failure(err)
	}
	store := snapshotObjects{governanceRoot: svc.GovernanceRoot, dir: "run/" + lane + "/objects"}
	// Verify the issued objects before taking a fresh snapshot: otherwise the
	// snapshot could recreate missing evidence and hide its loss.
	if err := verifySnapshot(s.DiffRoot, s.Tree, store); err != nil {
		return failure(err)
	}
	if err := verifySnapshot(s.DiffRoot, s.Base.Tree); err != nil {
		return failure(err)
	}
	scratch := "run/.record-" + nonce()
	defer state.RemoveAll(scratch)
	current := snapshotObjects{governanceRoot: svc.GovernanceRoot, dir: scratch + "/objects"}
	tree, err := SnapshotTree(s.DiffRoot, current)
	if err != nil {
		return failure(err)
	}
	if tree != s.Tree {
		return result(21, "stale", "verdict discarded: tree changed")
	}
	verdict := DecodeVerdict(data)
	if verdict.Status == "not_reviewed" {
		reason := "invalid verdict"
		if verdict.Reason != nil {
			reason = *verdict.Reason
		}
		return result(21, "not-reviewed", reason)
	}
	e := Evaluate(verdict, s.Input)
	hidden, err := HiddenFromReview(s.DiffRoot, s.Base.Tree, s.Tree, store)
	if err != nil {
		return failure(err)
	}
	for _, p := range hidden {
		f := EvaluatedFinding{Finding: Finding{Class: "hidden-from-review", Where: Location{File: p}, Problem: "Code is hidden from review.", Fix: "Make the code visible in the diff."}, Grounded: true, Force: "must"}
		e.Findings = append(e.Findings, f)
		e.GroundedFindings = append(e.GroundedFindings, f)
	}
	out, err = finishRound(state, s, verdict, &e, &report)
	if err != nil {
		return failure(err)
	}
	out.Model = model
	out.Evaluation = &e
	if out.Outcome == "clean" {
		head, err := object(s.DiffRoot, "HEAD^{commit}")
		if err != nil {
			return failure(err)
		}
		headTree, err := object(s.DiffRoot, head+"^{tree}")
		if err != nil {
			return failure(err)
		}
		if headTree == s.Tree {
			if err = saveCleanBase(state, s, head); err != nil {
				return failure(err)
			}
		}
	}
	return out
}
func saveCleanBase(root *os.Root, s Session, commit string) error {
	// Different lanes may finish together; serialize this shared index as well.
	guard, err := root.OpenFile("last-clean.guard", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer guard.Close()
	if err = syscall.Flock(int(guard.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	var last LastClean
	if err := readJSON(root, "last-clean.json", &last); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entries := slices.DeleteFunc(last.Entries, func(e CleanBase) bool { return e.DiffRoot == s.DiffRoot && e.Branch == s.Branch })
	last.Entries = append(entries, CleanBase{DiffRoot: s.DiffRoot, Branch: s.Branch, Commit: commit})
	return writeJSON(root, "last-clean.json", last)
}

func reviewBranch(diff string) (string, error) {
	branch, err := gitText(diff, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		if _, err = object(diff, "HEAD^{commit}"); err != nil {
			return "", err
		}
		return "HEAD", nil
	}
	return branch, nil
}

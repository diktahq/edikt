package cmd

// upgrade_stale_plans.go — an unconsumed plan written by an older
// binary's schema can never be verified or consumed once the binary moves
// on (phasea verify refuses it by name — see the stale-schema-version
// message in internal/phasea/verify.go). Left in place it is a dead file a
// user has no way to distinguish from one still in flight. Project
// reconciliation removes it and says so, one line per plan.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/phasea"
)

// stalePlanFile is the minimal shape read from a plan file — just enough to
// decide staleness. Items are decoded separately: an older or unreadable
// item shape must retain the whole pin directory, never guess a live path.
type stalePlanFile struct {
	SchemaVersion int             `json:"schema_version"`
	PlanID        string          `json:"plan_id"`
	Items         json.RawMessage `json:"items"`
}

type stalePlanReceipt struct {
	Consumed bool `json:"consumed"`
}

// removeStalePlans deletes unconsumed phasea plan files (and their sibling
// receipt / restore-receipt state) under
// .edikt/state/phasea/ whose schema_version is older than the current
// binary writes.
//
// A plan already consumed (its receipt has consumed:true) is left alone —
// it is finished business, not stale, and its state is the audit record of
// completed work. A plan at the current schema_version is left alone too —
// it may still be mid-fan-out. A malformed plan file is skipped, not
// fatal: this is advisory housekeeping over runtime state, not a
// load-bearing parse. Pins are removed only after their exact bytes are safe
// at the live path; otherwise they (and the quarantine) survive.
func removeStalePlans(projectRoot string, out io.Writer) (int, error) {
	return pruneStalePlans(projectRoot, out, false)
}

// pruneStalePlans uses the same selection for preview and removal. In dry-run
// mode the count is what would be removed, and no filesystem mutation occurs.
func pruneStalePlans(projectRoot string, out io.Writer, dryRun bool) (int, error) {
	// Root confines both state cleanup and plan-supplied live paths, including
	// symlink ancestors, to this project. Lexical validation alone cannot do so.
	root, err := os.OpenRoot(projectRoot)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	dir := ".edikt/state/phasea"
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}

	removed := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".plan.json") {
			continue
		}
		id := strings.TrimSuffix(name, ".plan.json")
		if !stalePlanIDPattern.MatchString(id) {
			return removed, fmt.Errorf("invalid phasea plan filename %q", name)
		}
		planPath := dir + "/" + name
		pinsDir := dir + "/" + id + ".pins"
		if e.Type() != 0 {
			fmt.Fprintf(out, "  %s plan %s and whole pins directory %s: plan is not a regular file\n", staleAction(dryRun, "keep", "kept"), planPath, pinsDir)
			continue
		}
		data, rerr := root.ReadFile(planPath)
		if rerr != nil {
			fmt.Fprintf(out, "  %s plan %s and whole pins directory %s: plan unreadable (%v)\n", staleAction(dryRun, "keep", "kept"), planPath, pinsDir, rerr)
			continue
		}
		var plan stalePlanFile
		if jerr := json.Unmarshal(data, &plan); jerr != nil || plan.PlanID != id {
			fmt.Fprintf(out, "  %s plan %s and whole pins directory %s: plan unreadable or id mismatch\n", staleAction(dryRun, "keep", "kept"), planPath, pinsDir)
			continue
		}
		if plan.SchemaVersion >= phasea.SchemaVersionPlan {
			continue
		}

		receiptPath := dir + "/" + id + ".receipt.json"
		if rdata, rerr2 := root.ReadFile(receiptPath); rerr2 == nil {
			var receipt stalePlanReceipt
			if json.Unmarshal(rdata, &receipt) == nil && receipt.Consumed {
				continue
			}
		}

		pins, keepWhole, err := decideStalePins(root, pinsDir, plan.Items)
		if err != nil {
			return removed, fmt.Errorf("checking stale plan %s pins: %w", id, err)
		}

		details := []string{}
		keepPins := keepWhole != ""
		if keepPins {
			details = append(details, staleAction(dryRun, "keep", "kept")+" whole pins directory "+pinsDir+": "+keepWhole)
		}
		for _, pin := range pins {
			switch pin.state {
			case "absent":
				if !dryRun {
					if err := restoreStalePin(root, pin); err != nil {
						return removed, fmt.Errorf("restoring %s from retained pin %s: %w", pin.live, pin.path, err)
					}
				}
				details = append(details, staleAction(dryRun, "restore", "restored")+" "+pin.live+" from "+pin.path)
			case "identical":
				details = append(details, staleAction(dryRun, "remove", "removed")+" pin "+pin.path+" (live sidecar byte-identical: "+pin.live+")")
			case "different":
				keepPins = true
				details = append(details, staleAction(dryRun, "keep", "kept")+" pin "+pin.path+" (live sidecar differs or is not a regular file: "+pin.live+")")
			}
		}

		if !dryRun {
			// Only stale schemas reach write-back. loadPlanForVerb rejects them
			// before evaluation, so recovery cannot count as a fresh extraction.
			// Delete the plan before discarding any of its recovery snapshots.
			if err := root.Remove(planPath); err != nil {
				return removed, fmt.Errorf("removing stale plan %s: %w", id, err)
			}
			_ = root.Remove(receiptPath)
			_ = root.Remove(dir + "/" + id + ".restore.json")
			for _, pin := range pins {
				if pin.state != "different" {
					if err := root.Remove(pin.path); err != nil {
						return removed, fmt.Errorf("removing redundant pin %s: %w", pin.path, err)
					}
				}
			}
			if !keepPins {
				// Remove only an empty directory, never recursively discard an
				// unexamined snapshot. Keep quarantine as the rejected-write record.
				if err := root.Remove(pinsDir); err != nil && !os.IsNotExist(err) {
					return removed, fmt.Errorf("removing empty pins directory %s: %w", pinsDir, err)
				}
			}
		}
		suffix := ""
		if len(details) != 0 {
			suffix = "; " + strings.Join(details, "; ")
		}
		fmt.Fprintf(out, "  %s stale plan %s (schema v%d, this binary writes v%d)%s\n",
			staleAction(dryRun, "remove", "removed"), id, plan.SchemaVersion, phasea.SchemaVersionPlan, suffix)
		removed++
	}
	return removed, nil
}

var (
	stalePlanIDPattern      = regexp.MustCompile(`^pap-[0-9a-f]{12}$`)
	staleItemIDPattern      = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,80}$`)
	staleSidecarPathPattern = regexp.MustCompile(`^[A-Za-z0-9._/-]+\.edikt\.yaml$`)
)

type stalePinDecision struct {
	path, live, state string
	data              []byte
}

// decideStalePins is read-only and shared by preview and apply. Resolve every
// snapshot before acting: one unresolvable mapping retains the whole directory.
func decideStalePins(root *os.Root, pinsDir string, rawItems json.RawMessage) ([]stalePinDecision, string, error) {
	info, err := root.Lstat(pinsDir)
	if os.IsNotExist(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if !info.IsDir() {
		return nil, "pins path is not a directory", nil
	}
	entries, err := fs.ReadDir(root.FS(), pinsDir)
	if err != nil {
		return nil, "", err
	}
	if len(entries) == 0 {
		return nil, "", nil
	}
	var items []struct {
		ItemID         string `json:"item_id"`
		ExpectedOutput struct {
			Path string `json:"path"`
		} `json:"expected_output"`
	}
	if err := json.Unmarshal(rawItems, &items); err != nil || len(items) == 0 {
		return nil, "item-to-live-path mapping unreadable", nil
	}
	liveByID := make(map[string]string)
	seenPaths := make(map[string]bool)
	for _, item := range items {
		live := item.ExpectedOutput.Path
		if !staleItemIDPattern.MatchString(item.ItemID) || !staleSidecarPathPattern.MatchString(live) ||
			!filepath.IsLocal(live) || filepath.ToSlash(filepath.Clean(live)) != live ||
			liveByID[item.ItemID] != "" || seenPaths[live] {
			return nil, "item-to-live-path mapping missing, unsafe or ambiguous", nil
		}
		liveByID[item.ItemID] = live
		seenPaths[live] = true
	}
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), ".yaml")
		if !staleItemIDPattern.MatchString(id) || e.Name() != id+".yaml" || e.Type() != 0 || liveByID[id] == "" {
			return nil, "a pin has no readable item-to-live-path mapping or is not a regular file", nil
		}
	}
	var pins []stalePinDecision
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), ".yaml")
		pin := stalePinDecision{path: pinsDir + "/" + e.Name(), live: liveByID[id]}
		pin.data, err = root.ReadFile(pin.path)
		if err != nil {
			return nil, "", err
		}
		info, err := root.Lstat(pin.live)
		switch {
		case os.IsNotExist(err):
			pin.state = "absent"
		case err != nil:
			return nil, "", err
		case !info.Mode().IsRegular():
			pin.state = "different"
		default:
			live, err := root.ReadFile(pin.live)
			if err != nil {
				return nil, "", err
			}
			pin.state = "different"
			if bytes.Equal(live, pin.data) {
				pin.state = "identical"
			}
		}
		pins = append(pins, pin)
	}
	return pins, "", nil
}

func restoreStalePin(root *os.Root, pin stalePinDecision) error {
	if err := root.MkdirAll(filepath.Dir(pin.live), 0o755); err != nil {
		return err
	}
	// Exclusive creation never overwrites a live file appearing after preview,
	// and refuses even a dangling symlink. Keep the snapshot on every error.
	f, err := root.OpenFile(pin.live, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(pin.data)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = root.Remove(pin.live)
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	return nil
}

func staleAction(dryRun bool, infinitive, past string) string {
	if dryRun {
		return "would " + infinitive
	}
	return past
}

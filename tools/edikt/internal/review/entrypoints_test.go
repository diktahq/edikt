package review

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Scan every production source, including comments. A future envelope adapter
// must be added at the boundary rather than copied into the domain package.
func scanReviewCore(dir string) error {
	n := 0
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		n++
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// The required event duration tag is also a generic host-envelope key.
		// Permit only that tag in the event serializer; envelope parsing and
		// every other occurrence remain forbidden throughout the core.
		if filepath.Base(path) == "events.go" {
			data = bytes.ReplaceAll(data, []byte("`json:\"duration_ms\"`"), nil)
		}
		keys := []string{"api_error_status", "duration_api_ms", "duration_ms", "fast_mode_disabled_reason", "fast_mode_state", "first_content_frame_ms", "is_error", "modelUsage", "num_turns", "permission_denials", "queued_turn_count", "result", "result_index", "safety_stops", "session_id", "stop_reason", "subagent_stats", "subtype", "terminal_reason", "time_to_request_ms", "total_cost_usd", "ttft_ms", "ttft_stream_ms", "type", "usage", "uuid"}
		patterns := []string{"claude", "codex"}
		for _, key := range keys {
			patterns = append(patterns, `"`+key+`"`, `json:"`+key+`"`)
		}
		for _, key := range patterns {
			if strings.Contains(string(data), key) {
				return fmt.Errorf("%s names host vocabulary %s", path, key)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("nothing scanned")
	}
	return nil
}
func TestReviewCoreNamesNoHost(t *testing.T) {
	isolate(t)
	if err := scanReviewCore("."); err != nil {
		t.Fatal(err)
	}
	for _, seed := range []string{`package review; var host = "claude"`, "package review; var wire = `json:\"result\"`"} {
		dir := t.TempDir()
		entries, err := os.ReadDir(".")
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
				data, _ := os.ReadFile(e.Name())
				put(t, dir, e.Name(), string(data))
			}
		}
		put(t, dir, "seed.go", seed)
		if err := scanReviewCore(dir); err == nil {
			t.Fatal("seeded copy passed")
		}
	}
}
func TestOneRecordPathBothRoutes(t *testing.T) {
	// Both the verdict.json route and the adapter's extracted bytes enter one
	// validator; malformed and incomplete replies must agree too.
	for _, kind := range []string{"clean", "findings", "garbage", "incomplete"} {
		t.Run(kind, func(t *testing.T) {
			var results []Result
			for _, external := range []bool{false, true} {
				r := sessionRepo(t, "")
				svc := Service{r}
				if got := svc.Prepare(Request{}); got.Code != 10 {
					t.Fatal(got)
				}
				s := loadSession(t, r)
				sessionVerdict(t, r, s, "clean")
				if kind == "findings" {
					sessionVerdict(t, r, s, "findings")
				}
				path := filepath.Join(r, ".edikt/state/review/run/local/verdict.json")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if kind == "garbage" {
					data = []byte("garbage")
				}
				if kind == "incomplete" {
					data = bytes.ReplaceAll(data, []byte(s.Input.PromptNonce), []byte("missing"))
				}
				if external {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					results = append(results, svc.RecordData("local", "", data, nil))
				} else {
					put(t, r, ".edikt/state/review/run/local/verdict.json", string(data))
					results = append(results, svc.Record("local", ""))
				}
			}
			if results[0].Code != results[1].Code || results[0].Outcome != results[1].Outcome || results[0].Text != results[1].Text {
				t.Fatal(results)
			}
		})
	}
}

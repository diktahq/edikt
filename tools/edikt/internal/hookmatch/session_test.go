package hookmatch

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestSessionJournalDedupAcrossArchiveAndConcurrentStarts(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("EDIKT_ROOT", "")
	t.Setenv("EDIKT_HOME", filepath.Join(home, ".edikt"))
	t.Setenv("HOME", home)
	record := Record{Kind: KindHookRun, Hook: "session-start", SessionID: "session-a", Outcome: SessionRan.String(), SessionMetadata: SessionMetadata{Event: "SessionStart", EdiktVersion: "1.2.3", Nonce: "initial"}}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if _, err := AppendSession(root, record); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	summary, err := ReadSummary()
	if err != nil || summary.Total != 1 {
		t.Fatalf("duplicate starts: %+v %v", summary, err)
	}
	path, err := JournalPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(filepath.Dir(path), ArchiveDirName)
	if err := os.MkdirAll(archive, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(archive, "hook-journal-20261109T000000Z.jsonl.gz"))
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	if _, err := gz.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	record.Nonce = "second"
	prior, err := AppendSession(root, record)
	if err != nil || prior.Nonce != "initial" {
		t.Fatalf("lost archived nonce: %+v %v", prior, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("duplicate after archive: %v", err)
	}
	record.SessionID = "session-b"
	if _, err := AppendSession(root, record); err != nil {
		t.Fatal(err)
	}
	summary, err = ReadSummary()
	if err != nil || summary.Total != 1 {
		t.Fatalf("new session missing: %+v %v", summary, err)
	}
}

func sessionFixture(t *testing.T) (string, Record) {
	t.Helper()
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("EDIKT_ROOT", "")
	t.Setenv("EDIKT_HOME", filepath.Join(home, ".edikt"))
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	return root, Record{Kind: KindHookRun, Hook: "session-start", SessionID: "wanted", Outcome: SessionRan.String(), SessionMetadata: SessionMetadata{Event: "SessionStart", ProjectRootHash: fmt.Sprintf("%x", sha256.Sum256([]byte(canonical))), EdiktVersion: "1.2.3", Nonce: "original"}}
}

func sessionJSON(t *testing.T, r Record) []byte {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return append(data, '\n')
}

func TestSessionLookupSkipsAndReportsMalformedLines(t *testing.T) {
	root, wanted := sessionFixture(t)
	path, err := JournalPath()
	if err != nil {
		t.Fatal(err)
	}
	earlier := wanted
	earlier.SessionID = "other"
	data := append(sessionJSON(t, earlier), []byte("{torn\n")...)
	data = append(data, sessionJSON(t, wanted)...)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	wanted.Nonce = "replacement"
	got, err := AppendSession(root, wanted)
	if err != nil || got.Nonce != "original" || got.Outcome != "hook-ran" || got.Lookup == nil || got.Lookup.Malformed != 1 {
		t.Fatalf("malformed record degraded replay: %+v err=%v", got, err)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(data) {
		t.Fatal("replay appended a duplicate")
	}
	indexData, err := os.ReadFile(filepath.Join(filepath.Dir(path), "session-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var idx sessionIndex
	if err := json.Unmarshal(indexData, &idx); err != nil || idx.LastLookup == nil || idx.LastLookup.Malformed != 1 {
		t.Fatalf("skipped count not reported durably: %s %v", indexData, err)
	}
}

func TestSessionLookupReadsOnlyChangedHistory(t *testing.T) {
	root, record := sessionFixture(t)
	path, err := JournalPath()
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(filepath.Dir(path), ArchiveDirName)
	if err := os.MkdirAll(archive, 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte(strings.Repeat(`{"kind":"hook_run","hook":"pre-tool-use","outcome":"hook-ran"}`+"\n", 20000))
	for i := range 3 {
		f, err := os.Create(filepath.Join(archive, fmt.Sprintf("hook-journal-2026110%dT000000Z.jsonl.gz", i+1)))
		if err != nil {
			t.Fatal(err)
		}
		gz := gzip.NewWriter(f)
		if _, err := gz.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cold, err := AppendSession(root, record)
	if err != nil {
		t.Fatal(err)
	}
	if cold.Lookup == nil || cold.Lookup.BytesScanned != int64(4*len(data)) || cold.Lookup.ArchivesRead != 3 {
		t.Fatalf("cold lookup: %+v", cold.Lookup)
	}
	// First repeat incorporates the heartbeat just appended, without archives.
	if _, err := AppendSession(root, record); err != nil {
		t.Fatal(err)
	}
	warm, err := AppendSession(root, record)
	if err != nil || warm.Nonce != "original" || warm.Lookup == nil || warm.Lookup.BytesScanned != 0 || warm.Lookup.ArchivesRead != 0 {
		t.Fatalf("unchanged history reread: %+v %v", warm, err)
	}
	record.SessionID = "new-session"
	fresh, err := AppendSession(root, record)
	if err != nil || fresh.Lookup == nil || fresh.Lookup.BytesScanned != 0 || fresh.Lookup.ArchivesRead != 0 {
		t.Fatalf("new session rescanned history: %+v %v", fresh, err)
	}
	summary, err := ReadSummary()
	if err != nil || summary.ByHook["session-start"] != 2 {
		t.Fatalf("lost dedup: %+v %v", summary, err)
	}
	t.Logf("decoded history: cold=%d bytes / %d archives; warm=%d bytes / %d archives; new session=%d bytes; index input=%d bytes", cold.Lookup.BytesScanned, cold.Lookup.ArchivesRead, warm.Lookup.BytesScanned, warm.Lookup.ArchivesRead, fresh.Lookup.BytesScanned, fresh.Lookup.IndexBytes)
}

func TestSessionIndexRecoveryAndProjectIsolation(t *testing.T) {
	root, record := sessionFixture(t)
	first, err := AppendSession(root, record)
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if _, err := AppendSession(other, record); err != nil {
		t.Fatal(err)
	}
	path, err := JournalPath()
	if err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(filepath.Dir(path), "session-index.json")
	if err := os.Remove(indexPath); err != nil {
		t.Fatal(err)
	}
	record.Nonce = "replacement"
	recovered, err := AppendSession(root, record)
	if err != nil || recovered.Nonce != first.Nonce {
		t.Fatalf("index rebuild lost initial record: %+v %v", recovered, err)
	}
	summary, err := ReadSummary()
	if err != nil || summary.Total != 2 {
		t.Fatalf("rebuild duplicated records: %+v %v", summary, err)
	}
	for _, bad := range []string{"", "{}", `{"schema":2,"sources":{},"sessions":{}}`} {
		if err := os.WriteFile(indexPath, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := AppendSession(root, record); err == nil {
			t.Fatalf("corrupt index accepted: %q", bad)
		}
	}
}

func TestSessionLookupRevisitsTornTail(t *testing.T) {
	root, record := sessionFixture(t)
	path, err := JournalPath()
	if err != nil {
		t.Fatal(err)
	}
	later := record
	later.SessionID = "later"
	data := sessionJSON(t, later)
	cut := len(data) / 2
	if err := os.WriteFile(path, data[:cut], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := AppendSession(root, record); err != nil {
		t.Fatal(err)
	}
	summary, err := ReadSummary()
	if err != nil || summary.ByHook["session-start"] != 1 || summary.Malformed != 1 {
		t.Fatalf("torn tail swallowed new heartbeat: %+v %v", summary, err)
	}
	// Replace the now-malformed tail plus appended heartbeat with a completed
	// first line and the original heartbeat. This also exercises a same-inode rewrite.
	heartbeat := sessionJSON(t, record)
	if err := os.WriteFile(path, append(data, heartbeat...), 0600); err != nil {
		t.Fatal(err)
	}
	wanted := later
	wanted.Nonce = "replacement"
	got, err := AppendSession(root, wanted)
	if err != nil || got.Nonce != "original" {
		t.Fatalf("completed tail lost: %+v %v", got, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(append(data, heartbeat...)) {
		t.Fatalf("completed tail replay appended a duplicate: %v", err)
	}
}

func writeSessionArchive(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	if _, err := gz.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSessionLookupColdArchiveAndNewGeneration(t *testing.T) {
	root, record := sessionFixture(t)
	path, err := JournalPath()
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(filepath.Dir(path), ArchiveDirName)
	data := append([]byte("{torn\n"), sessionJSON(t, record)...)
	writeSessionArchive(t, filepath.Join(archive, "hook-journal-20261101T000000Z.jsonl.gz"), data)
	wanted := record
	wanted.Nonce = "replacement"
	got, err := AppendSession(root, wanted)
	if err != nil || got.Nonce != "original" || got.Lookup == nil || got.Lookup.ArchivesRead != 1 || got.Lookup.Malformed != 1 {
		t.Fatalf("cold archive replay: %+v %v", got, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("archive replay wrote live duplicate: %v", err)
	}
	later := record
	later.SessionID = "later"
	later.Nonce = "later-original"
	newData := sessionJSON(t, later)
	writeSessionArchive(t, filepath.Join(archive, "hook-journal-20261102T000000Z.jsonl.gz"), newData)
	later.Nonce = "later-replacement"
	got, err = AppendSession(root, later)
	if err != nil || got.Nonce != "later-original" || got.Lookup == nil || got.Lookup.ArchivesRead != 1 || got.Lookup.BytesScanned != int64(len(newData)) {
		t.Fatalf("new archive replay: %+v %v", got, err)
	}
}

func TestSessionLookupRecoversUncheckpointedAppend(t *testing.T) {
	root, record := sessionFixture(t)
	if _, err := AppendSession(root, record); err != nil {
		t.Fatal(err)
	}
	later := record
	later.SessionID = "later"
	later.Nonce = "uncheckpointed"
	// This is the state after journal append succeeded but index publication
	// did not. The next lookup must observe the tail and avoid another append.
	if err := Append(later); err != nil {
		t.Fatal(err)
	}
	wanted := later
	wanted.Nonce = "replacement"
	got, err := AppendSession(root, wanted)
	if err != nil || got.Nonce != "uncheckpointed" {
		t.Fatalf("lost pending append: %+v %v", got, err)
	}
	summary, err := ReadSummary()
	if err != nil || summary.Total != 2 {
		t.Fatalf("recovery duplicated journal record: %+v %v", summary, err)
	}
}

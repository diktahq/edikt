package hookmatch

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// SessionLookupStats measures this lookup, including a zero-byte warm lookup.
// BytesScanned counts decoded journal bytes; IndexBytes counts index input.
type SessionLookupStats struct {
	BytesScanned int64 `json:"bytes_scanned"`
	IndexBytes   int64 `json:"index_bytes"`
	Malformed    int   `json:"malformed"`
	FilesScanned int   `json:"files_scanned"`
	ArchivesRead int   `json:"archives_read"`
}

type sessionCursor struct {
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
	Size   int64  `json:"size"`
	Mtime  int64  `json:"mtime"`
}

type sessionIndex struct {
	LastLookup *SessionLookupStats      `json:"last_lookup"`
	Schema     int                      `json:"schema"`
	Sources    map[string]sessionCursor `json:"sources"`
	Sessions   map[string]Record        `json:"sessions"`
}

func sessionKey(r Record) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(r.ProjectRootHash+"\x00"+r.SessionID)))
}

// appendIndexedSession runs under session-journal.lock. The index is an atomic
// snapshot: a cursor is never published without all sessions it observed. If
// append succeeds but index publication fails, the next call reads that tail
// and recovers the same record. Missing indexes rebuild from retained history;
// corrupt indexes fail closed. No history is dropped to enforce a size cap.
//
// Parsing is bounded by new/replaced journal bytes plus the compact index of
// SessionStart records and source metadata, rather than all hook invocations.
// Archive metadata is still checked each time; unchanged archives aren't opened.
func appendIndexedSession(root, state string, record Record) (Record, error) {
	stats := &SessionLookupStats{}
	record.Lookup = stats
	indexPath, err := StatePathOutsideProject(root, filepath.Join(state, "session-index.json"))
	if err != nil {
		return record, fmt.Errorf("session index must be outside the project: %w", err)
	}
	idx := sessionIndex{Schema: 1, Sources: map[string]sessionCursor{}, Sessions: map[string]Record{}}
	data, err := os.ReadFile(indexPath)
	if err == nil {
		stats.IndexBytes = int64(len(data))
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		var loaded sessionIndex
		if d.Decode(&loaded) != nil || d.Decode(new(any)) != io.EOF || loaded.Schema != 1 || loaded.Sources == nil || len(loaded.Sessions) == 0 || loaded.LastLookup == nil {
			return record, fmt.Errorf("invalid session index")
		}
		idx = loaded
		for key, prior := range idx.Sessions {
			if key != sessionKey(prior) || prior.Kind != KindHookRun || prior.Event != "SessionStart" || prior.SessionID == "" || prior.ProjectRootHash == "" {
				return record, fmt.Errorf("invalid session index record")
			}
		}
	} else if !os.IsNotExist(err) {
		return record, err
	}

	paths := []string{filepath.Join(state, "hook-journal.jsonl")}
	entries, err := os.ReadDir(filepath.Join(state, ArchiveDirName))
	if err != nil && !os.IsNotExist(err) {
		return record, err
	}
	for _, entry := range entries {
		if sessionArchivePattern.MatchString(entry.Name()) {
			paths = append(paths, filepath.Join(state, ArchiveDirName, entry.Name()))
		}
	}
	retained := make(map[string]bool, len(paths))
	for _, path := range paths {
		retained[path] = true
		if _, err := StatePathOutsideProject(root, path); err != nil {
			return record, fmt.Errorf("session journal source must be outside the project: %w", err)
		}
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return record, err
		}
		if !info.Mode().IsRegular() {
			return record, fmt.Errorf("session journal source is not a regular file")
		}
		stat := info.Sys().(*syscall.Stat_t)
		device, err := sessionDeviceID(stat.Dev)
		if err != nil {
			return record, err
		}
		next := sessionCursor{Device: device, Inode: stat.Ino, Size: info.Size(), Mtime: info.ModTime().UnixNano()}
		prior, exists := idx.Sources[path]
		if exists && prior == next {
			continue
		}
		var offset int64
		compressed := strings.HasSuffix(path, ".gz")
		if exists && !compressed && prior.Device == next.Device && prior.Inode == next.Inode && prior.Size < next.Size {
			offset = prior.Size
		}
		consumed, err := findSessionRecords(path, offset, next.Size, stats, func(r Record) error {
			key := sessionKey(r)
			if _, found := idx.Sessions[key]; !found {
				idx.Sessions[key] = r
			}
			return nil
		})
		if err != nil {
			return record, err
		}
		if !compressed {
			next.Size = offset + consumed
		}
		idx.Sources[path] = next
	}
	for path := range idx.Sources {
		if !retained[path] {
			delete(idx.Sources, path)
		}
	}
	key := sessionKey(record)
	prior, found := idx.Sessions[key]
	if found {
		if _, ok := ParseSessionOutcome(prior.Outcome); !ok {
			return record, fmt.Errorf("invalid session journal outcome")
		}
		prior.Lookup = stats
		record = prior
	} else {
		if err := terminateSessionJournalTail(filepath.Join(state, "hook-journal.jsonl")); err != nil {
			return record, err
		}
		if err := Append(record); err != nil {
			return record, err
		}
		idx.Sessions[key] = record
	}
	idx.LastLookup = stats
	data, err = json.Marshal(idx)
	if err != nil {
		return record, err
	}
	tmp, err := os.CreateTemp(state, ".session-index-")
	if err != nil {
		return record, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return record, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return record, err
	}
	if err := tmp.Close(); err != nil {
		return record, err
	}
	if err := os.Rename(tmp.Name(), indexPath); err != nil {
		return record, err
	}
	return record, nil
}

// Darwin's device ID is int32; Linux's is uint64. Keep the sign check valid
// for both without narrowing an unsigned device ID through a signed type.
func sessionDeviceID[T ~int32 | ~uint64](device T) (uint64, error) {
	if device < 0 {
		return 0, fmt.Errorf("session journal source has negative device ID: %d", device)
	}
	return uint64(device), nil
}

// A torn last line must not swallow the next heartbeat into malformed JSON.
// Concurrent appenders can at worst leave an extra empty line, which readers
// already ignore. This runs before the ordinary journal append/rotation path.
func terminateSessionJournalTail(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0600)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return nil
	}
	var last [1]byte
	if _, err := f.ReadAt(last[:], info.Size()-1); err != nil {
		return err
	}
	if last[0] != '\n' {
		_, err = f.Write([]byte{'\n'})
		return err
	}
	return nil
}

func findSessionRecords(path string, offset, size int64, stats *SessionLookupStats, visit func(Record) error) (consumed int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return consumed, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return consumed, err
	}
	var reader io.Reader = io.LimitReader(f, size-offset)
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(reader)
		if err != nil {
			return consumed, err
		}
		defer gz.Close()
		reader = gz
		stats.ArchivesRead++
	}
	stats.FilesScanned++
	readerBuffer := bufio.NewReader(reader)
	for {
		line, readErr := readerBuffer.ReadBytes('\n')
		stats.BytesScanned += int64(len(line))
		// Do not checkpoint an unterminated tail. A writer can complete a
		// torn record later; the next scan must include its prefix again.
		if len(line) > 0 && line[len(line)-1] == '\n' {
			consumed += int64(len(line))
		}
		if len(bytes.TrimSpace(line)) != 0 {
			var r Record
			if json.Unmarshal(line, &r) != nil {
				stats.Malformed++
			} else if r.Kind == KindHookRun && r.Event == "SessionStart" {
				if r.SessionID == "" || r.ProjectRootHash == "" {
					stats.Malformed++
					continue
				}
				if err := visit(r); err != nil {
					return consumed, err
				}
			}
		}
		if readErr == io.EOF {
			return consumed, nil
		}
		if readErr != nil {
			return consumed, readErr
		}
	}
}

package codexhooks

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
	"github.com/diktahq/edikt/tools/edikt/internal/protectedset"
)

const denyLimit = 5

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var errGuardState = errors.New("guard state unavailable")

type guardCounter struct {
	Schema int  `json:"schema"`
	Denies *int `json:"denies"`
}

// The session id is hashed and never interpolated into a filename. Locks are
// nonblocking: a stalled process must not stall the editor behind it. A state
// failure is returned explicitly for the dispatcher's typed failure journal.
func countGuardDeny(root, session string) (count int, reportOnly bool, err error) {
	if !sessionIDPattern.MatchString(session) {
		return 0, false, errGuardState
	}
	canonical, err := protectedset.Resolve(root, root)
	if err != nil {
		return 0, false, errGuardState
	}
	state, err := hookmatch.StateDirOutsideProject(canonical)
	if err != nil {
		return 0, false, errGuardState
	}
	dir, err := hookmatch.StatePathOutsideProject(canonical, filepath.Join(state, "protected-denies"))
	if err != nil {
		return 0, false, errGuardState
	}
	key := contentHash([]byte(session))
	for _, name := range []string{key + ".lock", key + ".json"} {
		if _, err := hookmatch.StatePathOutsideProject(canonical, filepath.Join(dir, name)); err != nil {
			return 0, false, errGuardState
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return 0, false, errGuardState
	}
	// Opening through os.Root confines even a replaced descendant link.
	storage, err := os.OpenRoot(dir)
	if err != nil {
		return 0, false, errGuardState
	}
	defer storage.Close()
	lock, err := storage.OpenFile(key+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return 0, false, errGuardState
	}
	defer lock.Close()
	info, err := lock.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return 0, false, errGuardState
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return 0, false, errGuardState
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	name := key + ".json"
	f, err := storage.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err == nil {
		info, statErr := f.Stat()
		if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			f.Close()
			return 0, false, errGuardState
		}
		data, readErr := io.ReadAll(io.LimitReader(f, 1025))
		f.Close()
		if readErr != nil || len(data) > 1024 {
			return 0, false, errGuardState
		}
		var record guardCounter
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if d.Decode(&record) != nil || d.Decode(new(any)) != io.EOF || record.Schema != 1 || record.Denies == nil || *record.Denies < 1 || *record.Denies > denyLimit {
			return 0, false, errGuardState
		}
		count = *record.Denies
	} else if !os.IsNotExist(err) {
		return 0, false, errGuardState
	}
	if count >= denyLimit {
		return count, true, nil
	}
	count++
	data, err := json.Marshal(guardCounter{Schema: 1, Denies: &count})
	if err != nil {
		return 0, false, errGuardState
	}
	// A crashed writer's staging file must not disable later invocations.
	temp := key + "-" + rand.Text() + ".tmp"
	out, err := storage.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 0, false, errGuardState
	}
	defer storage.Remove(temp)
	_, writeErr := out.Write(data)
	syncErr := out.Sync()
	closeErr := out.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		return 0, false, errGuardState
	}
	if err := storage.Rename(temp, name); err != nil {
		return 0, false, errGuardState
	}
	return count, false, nil
}

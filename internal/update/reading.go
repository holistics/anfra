package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/holistics/anfra/internal/filelock"
	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/shared/jsonkit"
	"golang.org/x/mod/semver"
)

// Reading is kept per install rather than in the browser: serve moves port
// while another repo's runs, and a browser keeps its storage per port.
type Reading struct {
	// Previous is the release serve ran before the newest it has run.
	Previous string
	// ReadThrough is the newest release whose notes were read, with every one
	// before it.
	ReadThrough string
}

// notesRecord is release-notes.json. Running is the version anfra serve last
// started on, so the next one to start on a newer one knows what it replaced,
// whichever way the binary was replaced.
type notesRecord struct {
	Running     string `json:"running"`
	Previous    string `json:"previous,omitempty"`
	ReadThrough string `json:"read_through,omitempty"`
}

// notesLockWait bounds the wait for another anfra's change, which reads and
// writes a file of a few bytes.
const notesLockWait = 5 * time.Second

func notesRecordPath() string {
	return filepath.Join(home.Dir(), "release-notes.json")
}

func readNotesRecord() notesRecord {
	var r notesRecord
	data, err := os.ReadFile(notesRecordPath())
	if err == nil {
		_ = jsonkit.Unmarshal(data, &r)
	}
	return r
}

// writeNotesRecord replaces the record whole, through a rename, so a reader
// never meets half of it.
func writeNotesRecord(r notesRecord) error {
	p := notesRecordPath()
	data, err := jsonkit.Marshal(r)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), "release-notes-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// lockNotesRecord takes release-notes.lock: every serve on this install,
// whichever repo it serves, writes the one record.
func lockNotesRecord(ctx context.Context) (unlock func(), err error) {
	if err := os.MkdirAll(home.Dir(), 0o755); err != nil { //nolint:gosec // G301: anfra's home
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(home.Dir(), "release-notes.lock"), os.O_CREATE|os.O_RDWR, 0o644) //nolint:gosec // G302,G304: our own lock file
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, notesLockWait)
	defer cancel()
	if err := filelock.Lock(ctx, f); err != nil {
		f.Close()
		return nil, fmt.Errorf("lock %s: %w", f.Name(), err)
	}
	return func() {
		filelock.Unlock(f)
		f.Close()
	}, nil
}

// changeNotesRecord reads the record and writes what change made of it, under
// the lock, so no other anfra writes between the two. change reports whether
// it changed anything.
func changeNotesRecord(ctx context.Context, change func(*notesRecord) bool) (notesRecord, error) {
	unlock, err := lockNotesRecord(ctx)
	if err != nil {
		return notesRecord{}, err
	}
	defer unlock()
	r := readNotesRecord()
	if !change(&r) {
		return r, nil
	}
	return r, writeNotesRecord(r)
}

// RecordRun on the version already recorded changes nothing, so every repo's
// server agrees on what an update replaced. A prerelease or a build from source
// was never updated to, so it records nothing.
func RecordRun(ctx context.Context, version string) error {
	if !IsReleaseVersion(version) {
		return nil
	}
	_, err := changeNotesRecord(ctx, func(r *notesRecord) bool {
		if r.Running == version {
			return false
		}
		// A downgrade replaced nothing newer: the previous stays the one the
		// last update replaced.
		if r.Running != "" && semver.Compare(canonicalVersion(version), canonicalVersion(r.Running)) > 0 {
			r.Previous = r.Running
		}
		r.Running = version
		return true
	})
	return err
}

// CurrentReading reads the record without the lock: a write replaces it whole.
func CurrentReading() Reading {
	return readingOf(readNotesRecord())
}

// MarkReadThrough records that the notes were read up to version, and answers
// where that leaves the reader. A version older than one already read changes
// nothing: another page may have read further.
func MarkReadThrough(ctx context.Context, version string) (Reading, error) {
	r, err := changeNotesRecord(ctx, func(r *notesRecord) bool {
		if r.ReadThrough != "" && semver.Compare(canonicalVersion(version), canonicalVersion(r.ReadThrough)) <= 0 {
			return false
		}
		r.ReadThrough = version
		return true
	})
	if err != nil {
		return Reading{}, err
	}
	return readingOf(r), nil
}

func readingOf(r notesRecord) Reading {
	return Reading{Previous: r.Previous, ReadThrough: r.ReadThrough}
}

// IsReleaseVersion reports whether v names a release as the notes write it:
// 0.24.0, never v0.24.0, a prerelease or a build.
func IsReleaseVersion(v string) bool {
	c := "v" + v
	return semver.IsValid(c) && semver.Canonical(c) == c && semver.Prerelease(c) == ""
}

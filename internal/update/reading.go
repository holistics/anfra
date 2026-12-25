package update

import (
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/shared/jsonkit"
	"golang.org/x/mod/semver"
)

// Reading is kept per install rather than in the browser: serve moves port
// while another repo's runs, and a browser keeps its storage per port.
type Reading struct {
	Previous string   `json:"previous,omitempty"`
	Read     []string `json:"read"`
}

// notesRecord is release-notes.json. Running is the version anfra serve last
// started on, so the next one to start on a newer one knows what it replaced,
// whichever way the binary was replaced.
type notesRecord struct {
	Running  string   `json:"running"`
	Previous string   `json:"previous,omitempty"`
	Read     []string `json:"read,omitempty"`
}

// notesMu keeps one process's reads and writes of the record in order. Two
// servers writing at once can lose a read mark, which only shows its dot again,
// or the previous version, which leaves "Updated to" for the next start.
var notesMu sync.Mutex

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
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil { //nolint:gosec // G301: anfra's home
		return err
	}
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

// RecordRun records that anfra serve runs version. When it last ran another,
// that one becomes the previous, and marks of releases up to it go: no range
// of new releases reaches them any more. A server starting again on the same
// version changes nothing, so every repo's server agrees on what it replaced.
// A prerelease or a build from source records nothing: it was never updated
// to.
func RecordRun(version string) error {
	if !IsReleaseVersion(version) {
		return nil
	}
	notesMu.Lock()
	defer notesMu.Unlock()
	r := readNotesRecord()
	if r.Running == version {
		return nil
	}
	// A downgrade replaced nothing newer: what was read stays read for the
	// update that comes next.
	if r.Running != "" && semver.Compare(canonicalVersion(version), canonicalVersion(r.Running)) > 0 {
		r.Previous = r.Running
		r.Read = slices.DeleteFunc(r.Read, func(v string) bool {
			return semver.Compare(canonicalVersion(v), canonicalVersion(r.Previous)) <= 0
		})
	}
	r.Running = version
	return writeNotesRecord(r)
}

func CurrentReading() Reading {
	notesMu.Lock()
	defer notesMu.Unlock()
	return readingOf(readNotesRecord())
}

// MarkRead records that the reader opened the notes of versions, and answers
// where that leaves them.
func MarkRead(versions []string) (Reading, error) {
	notesMu.Lock()
	defer notesMu.Unlock()
	r := readNotesRecord()
	for _, v := range versions {
		if !slices.Contains(r.Read, v) {
			r.Read = append(r.Read, v)
		}
	}
	if err := writeNotesRecord(r); err != nil {
		return Reading{}, err
	}
	return readingOf(r), nil
}

func readingOf(r notesRecord) Reading {
	return Reading{Previous: r.Previous, Read: append([]string{}, r.Read...)}
}

// IsReleaseVersion reports whether v names a release as the notes write it:
// 0.24.0, never v0.24.0, a prerelease or a build.
func IsReleaseVersion(v string) bool {
	c := "v" + v
	return semver.IsValid(c) && semver.Canonical(c) == c && semver.Prerelease(c) == ""
}

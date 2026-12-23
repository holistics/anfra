package usagestats

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/holistics/anfra/shared/usagestats"
)

// What a folder of events keeps, waiting or sent: past either, the oldest files
// go.
const (
	keptFor   = 7 * 24 * time.Hour
	keptBytes = 1 << 20
)

// hourForm names a spool file after the hour its events were recorded in, UTC.
const hourForm = "2006-01-02T15"

// sentForm starts a sent batch's file name with when it was sent, UTC.
const sentForm = "2006-01-02T150405.000Z"

// timedFile is a file named after a time: an hour's events, or a batch sent.
type timedFile struct {
	path string
	time time.Time
	size int64
}

// timedFiles are dir's files named after a time in form, oldest first.
func timedFiles(dir, form string) []timedFile {
	entries, _ := os.ReadDir(dir)
	var files []timedFile
	for _, e := range entries {
		name := e.Name()
		if len(name) < len(form) {
			continue
		}
		t, err := time.Parse(form, name[:len(form)])
		if err != nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, timedFile{filepath.Join(dir, name), t, info.Size()})
	}
	slices.SortFunc(files, func(a, b timedFile) int { return a.time.Compare(b.time) })
	return files
}

// expired are the oldest of files, those past what's kept once more bytes are
// added.
func expired(files []timedFile, now time.Time, more int64) []timedFile {
	total := more
	for _, f := range files {
		total += f.size
	}
	n := 0
	for n < len(files) && (now.Sub(files[n].time) > keptFor || total > keptBytes) {
		total -= files[n].size
		n++
	}
	return files[:n]
}

// Records reports whether events are recorded now: not when the mode is off, or
// when this anfra has nowhere to send them.
func (s *Store) Records() bool {
	if !s.Available() || s.stopped() {
		return false
	}
	m, _ := s.Mode()
	return m != Off
}

// Record keeps an event for later, when events are recorded.
func (s *Store) Record(e usagestats.Event) {
	if !s.Records() {
		return
	}
	if _, err := s.installID(); err != nil {
		return
	}
	line, err := e.Line()
	if err != nil {
		return
	}
	s.trimSent(0)
	hour := s.now().UTC().Truncate(time.Hour)
	path := filepath.Join(s.spoolDir(), hour.Format(hourForm)+".jsonl")
	if !s.makeRoom(hour, int64(len(line))) {
		s.countDropped(hour, 1)
		return
	}
	if err := os.MkdirAll(s.spoolDir(), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: our own file
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(line) // in one write, so two processes' lines don't mix
}

// makeRoom deletes the spool's oldest files until it can take more bytes, and
// reports whether it can: not when the current hour's file alone is too big.
func (s *Store) makeRoom(hour time.Time, more int64) bool {
	for _, f := range expired(timedFiles(s.spoolDir(), hourForm), s.now(), more) {
		if f.time.Equal(hour) {
			return false
		}
		lines := readLines(f.path)
		if os.Remove(f.path) == nil {
			s.countDropped(f.time, len(lines))
		}
	}
	return true
}

// trimSent deletes the oldest copies of batches sent until those kept can take
// more bytes.
func (s *Store) trimSent(more int64) {
	for _, f := range expired(timedFiles(s.sentDir(), sentForm), s.now(), more) {
		_ = os.Remove(f.path)
	}
}

// countDropped counts n events of hour's file as dropped, when they were to be
// sent.
func (s *Store) countDropped(hour time.Time, n int) {
	if n > 0 && s.sends(hour) {
		s.updateState(func(st *state) { st.Dropped += int64(n) })
	}
}

// sends reports whether the events of hour's file are ones to send: the mode is
// on, and the hour didn't begin before the user chose that, if they did.
func (s *Store) sends(hour time.Time) bool {
	if m, _ := s.Mode(); m != On {
		return false
	}
	st, err := s.settings()
	return err == nil && !hour.Before(st.ChosenAt)
}

// readyFiles are the spool's files a sender may read: of hours that have ended,
// so nothing writes to them still. Not an empty one, left when a write failed:
// it has nothing to send, so senders would start for it again and again.
func (s *Store) readyFiles() []timedFile {
	hour := s.now().UTC().Truncate(time.Hour)
	return slices.DeleteFunc(timedFiles(s.spoolDir(), hourForm), func(f timedFile) bool {
		return f.size == 0 || !f.time.Before(hour) || !s.sends(f.time)
	})
}

// removeLines removes lines from a spool file, and the file once it's empty.
// It looks for the lines themselves, since another sender may have removed some.
func removeLines(path string, lines map[string]bool) error {
	kept := slices.DeleteFunc(readLines(path), func(l string) bool { return lines[l] })
	if len(kept) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return replaceFile(path, []byte(strings.Join(kept, "\n")+"\n"))
}

// readLines are a file's lines, but for empty ones.
func readLines(path string) []string {
	b, err := os.ReadFile(path) //nolint:gosec // G304: our own files
	if err != nil {
		return nil
	}
	var lines []string
	for l := range bytes.SplitSeq(b, []byte("\n")) {
		if len(l) > 0 {
			lines = append(lines, string(l))
		}
	}
	return lines
}

// Waiting are the events recorded and not sent, oldest first, as recorded.
func (s *Store) Waiting() []string {
	var lines []string
	for _, f := range timedFiles(s.spoolDir(), hourForm) {
		lines = append(lines, readLines(f.path)...)
	}
	return lines
}

// Sent are the batches sent and still kept here, oldest first, each the JSON
// that was sent.
func (s *Store) Sent() []string {
	var batches []string
	for _, f := range timedFiles(s.sentDir(), sentForm) {
		batches = append(batches, readLines(f.path)...)
	}
	return batches
}

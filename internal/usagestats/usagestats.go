// Package usagestats records how anfra is used on this machine, and sends it to
// Holistics once the user turns that on. What an
// event may hold is defined in shared/usagestats.
//
// Everything is best-effort: a failure to record or send loses the event, and
// is never the command's. Nothing here takes a lock, so nothing waits:
//
//	<ANFRA_HOME>/usage/
//	├── settings.json     the user's choice
//	├── install.json      the install ID, the hint last given
//	├── state.json        where sending stands
//	├── spool/<hour>.jsonl  the events not sent yet, a line each
//	└── sent/             a copy of each batch sent
package usagestats

import (
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/robustio"
	"github.com/holistics/anfra/shared/jsonkit"
)

// Store is this machine's usage stats: its folder, and the endpoint built into
// this anfra.
type Store struct {
	dir      string
	endpoint string // "" when this build has none: nothing is recorded
	now      func() time.Time
}

// Open is the machine's usage stats, sent to endpoint: the URL this anfra was
// built with, which must be https. Without one, nothing is recorded.
func Open(endpoint string) *Store {
	if u, err := url.Parse(endpoint); err != nil || u.Scheme != "https" || u.Host == "" {
		endpoint = ""
	}
	return &Store{dir: filepath.Join(home.Dir(), "usage"), endpoint: endpoint, now: time.Now}
}

// Available reports whether this anfra was built with an endpoint. Without one
// it records nothing, sends nothing and has nothing to tell the user.
func (s *Store) Available() bool { return s.endpoint != "" }

// settings are what the user chose. Only Choose writes them, so nothing that runs
// at the same time can put an older choice back.
type settings struct {
	// Choice is the mode the user saved, "" for none.
	Choice Mode `json:"choice,omitempty"`
	// ChosenAt is when they did. Events recorded before a choice of on are
	// never sent.
	ChosenAt time.Time `json:"chosen_at,omitzero"`
}

// install is what anfra keeps about this install by itself.
type install struct {
	ID string `json:"install_id,omitempty"`
	// NoticeShown is the last version of the notice the user was shown.
	NoticeShown int `json:"notice_shown,omitempty"`
}

// state is where sending stands.
type state struct {
	// BatchSeq is the last accepted batch's.
	BatchSeq int64 `json:"batch_seq"`
	// Dropped is about how many events were dropped since then: two processes
	// changing it at once can lose a count.
	Dropped int64 `json:"dropped_since_last"`
	// NextTry is when a sender may start again. Zero: now.
	NextTry   time.Time `json:"next_try,omitzero"`
	LastError *Failure  `json:"last_error,omitempty"`
	// StoppedVersion is the anfra the endpoint told to stop for good (410).
	StoppedVersion string `json:"stopped_version,omitempty"`
}

// Failure is the last thing that went wrong sending.
type Failure struct {
	Time    time.Time `json:"time" doc:"when it happened"`
	Message string    `json:"message" doc:"what went wrong"`
}

func (s *Store) settingsPath() string { return filepath.Join(s.dir, "settings.json") }
func (s *Store) installPath() string  { return filepath.Join(s.dir, "install.json") }
func (s *Store) statePath() string    { return filepath.Join(s.dir, "state.json") }
func (s *Store) spoolDir() string     { return filepath.Join(s.dir, "spool") }
func (s *Store) sentDir() string      { return filepath.Join(s.dir, "sent") }

// settings are the saved settings, zero when there are none. An error means
// there are some, and what the user chose can't be told.
func (s *Store) settings() (settings, error) {
	var st settings
	err := readJSON(s.settingsPath(), &st)
	return st, err
}

func (s *Store) install() (install, error) {
	var in install
	err := readJSON(s.installPath(), &in)
	return in, err
}

func (s *Store) state() state {
	var st state
	_ = readJSON(s.statePath(), &st)
	return st
}

// updateState changes the state as change does.
func (s *Store) updateState(change func(*state)) {
	st := s.state()
	change(&st)
	_ = writeJSON(s.statePath(), st)
}

// stopped reports whether the endpoint told this version of anfra to stop.
func (s *Store) stopped() bool { return s.state().StoppedVersion == meta.Version }

// installID is this install's ID, made now when it has none: with its first
// event.
func (s *Store) installID() (string, error) {
	in, err := s.install()
	if err != nil || in.ID != "" {
		return in.ID, err
	}
	in.ID = uuid.NewString()
	return in.ID, writeJSON(s.installPath(), in)
}

// InstallID is this install's ID, "" when it has none yet.
func (s *Store) InstallID() string {
	in, _ := s.install()
	return in.ID
}

// Reset gives this install a new ID, and clears what could link it to the old
// one: the events and the batches sent, and the counts a batch carries.
func (s *Store) Reset() (string, error) {
	in, _ := s.install()
	in.ID = uuid.NewString()
	// The ID first, so a sender running stops before it can send old events
	// under the new one.
	if err := writeJSON(s.installPath(), in); err != nil {
		return "", err
	}
	if err := s.deleteEvents(); err != nil {
		return "", err
	}
	s.updateState(func(st *state) { st.BatchSeq, st.Dropped = 0, 0 })
	return in.ID, nil
}

// deleteEvents deletes every event kept here, waiting or sent.
func (s *Store) deleteEvents() error {
	if err := os.RemoveAll(s.spoolDir()); err != nil {
		return err
	}
	return os.RemoveAll(s.sentDir())
}

// readJSON reads path into v, leaving it as it is when there's no such file.
func readJSON(path string, v any) error {
	b, err := os.ReadFile(path) //nolint:gosec // G304: our own files
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return jsonkit.Unmarshal(b, v)
}

func writeJSON(path string, v any) error {
	b, err := jsonkit.MarshalIndent(v)
	if err != nil {
		return err
	}
	return replaceFile(path, append(b, '\n'))
}

// replaceFile writes path whole, through a file beside it renamed over it, so a
// crash never leaves half of one. Only its owner can read it.
func replaceFile(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return robustio.Rename(tmp.Name(), path)
}

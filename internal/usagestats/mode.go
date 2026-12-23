package usagestats

import (
	"os"
	"strings"

	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/meta"
)

// Mode is what anfra does with usage events.
type Mode string

const (
	On    Mode = "on"    // records them, and sends them
	Local Mode = "local" // records them on this machine only
	Off   Mode = "off"   // neither
)

// defaultMode is the mode of someone who never chose one.
const defaultMode = On

// Source is what decided the mode.
type Source string

const (
	SourceMachine    Source = "machine"      // the machine's file (machineFile)
	SourceNoStats    Source = "no_stats"     // ANFRA_NO_USAGE_STATS=1
	SourceDoNotTrack Source = "do_not_track" // DO_NOT_TRACK
	SourceChoice     Source = "choice"       // anfra usage-stats on, off or local
	SourceCI         Source = "ci"
	SourceBuild      Source = "source_build" // anfra built from source
	SourceDefault    Source = "default"
)

// machineFile is where whoever manages the machine sets the mode for everyone
// on it. A variable, for tests.
var machineFile = machinePath()

// MachineFile is the path of the file that sets the mode for this machine.
func MachineFile() string { return machineFile }

// Mode is the mode now, and what decided it: the first that is set, of the
// machine's file, the environment, the user's choice, and the defaults. It's
// read each time, since it can change while a server or a sender runs.
func (s *Store) Mode() (Mode, Source) {
	if b, err := os.ReadFile(machineFile); err == nil {
		if Mode(strings.TrimSpace(string(b))) == Local {
			return Local, SourceMachine
		}
		return Off, SourceMachine // off, or what anfra doesn't understand
	} else if !os.IsNotExist(err) {
		return Off, SourceMachine
	}
	if envflag.On(envflag.NoUsageStats) {
		return Off, SourceNoStats
	}
	if doNotTrack() {
		return Off, SourceDoNotTrack
	}
	st, err := s.settings()
	switch {
	case err != nil:
		return Off, SourceChoice // they may have chosen off
	case st.Choice != "":
		return st.Choice, SourceChoice
	case inCI():
		return Off, SourceCI
	case meta.FromSource():
		return Off, SourceBuild
	}
	return defaultMode, SourceDefault
}

// doNotTrack reports whether DO_NOT_TRACK is set: to anything but 0 or false,
// since it's not anfra's own switch, and people set it to true or yes too.
func doNotTrack() bool {
	switch strings.ToLower(os.Getenv("DO_NOT_TRACK")) {
	case "", "0", "false":
		return false
	}
	return true
}

// Choose saves the user's choice of mode. On sends only what's recorded from
// now on. Off deletes the events kept here.
func (s *Store) Choose(m Mode) error {
	st, _ := s.settings()
	if st.Choice != m { // on again: what was recorded since the first on is still to send
		st.Choice, st.ChosenAt = m, s.now().UTC()
	}
	if err := writeJSON(s.settingsPath(), st); err != nil {
		return err
	}
	if m == Off {
		return s.deleteEvents()
	}
	return nil
}

// noticeVersion is the notice's version: raise it when what is sent changes in
// a way users should know.
const noticeVersion = 1

// NoticeDue reports whether the user is still to be told that anfra records
// usage stats: they never chose a mode, and weren't shown the notice.
func (s *Store) NoticeDue() bool {
	if !s.Available() || s.stopped() {
		return false
	}
	if _, by := s.Mode(); by != SourceDefault {
		return false
	}
	in, _ := s.install()
	return in.NoticeShown < noticeVersion
}

// MarkNoticeShown records that the user was told.
func (s *Store) MarkNoticeShown() {
	in, err := s.install()
	if err != nil {
		return
	}
	in.NoticeShown = noticeVersion
	_ = writeJSON(s.installPath(), in)
}

package sidecar

import "time"

// Health is whether a sidecar that anfra runs is up, as anfra status shows it.
type Health string

const (
	HealthOK         Health = "ok"         // its process runs
	HealthRestarting Health = "restarting" // down, and a restart is coming
	HealthStopped    Health = "stopped"    // down until anfra serve is restarted
)

// Status is how a sidecar that anfra runs has fared since its first start.
type Status struct {
	Health   Health
	Restarts int   // the attempts to start it again, failed ones too
	LastExit *Exit // nil if it never exited
}

// Exit is one exit of a sidecar's process that anfra didn't ask for.
type Exit struct {
	At   time.Time
	Code int // Process.ExitCode
}

// Supervised is a sidecar that anfra may run, with a ProcessSupervisor.
type Supervised interface {
	// Status is ok false for a sidecar that anfra doesn't run (one at a URL), or
	// hasn't started yet.
	Status() (s Status, ok bool)
}

// Status is the sidecar's status now, for its Sidecar's Status to return.
func (s *ProcessSupervisor) Status() (Status, bool) {
	if s == nil {
		return Status{}, false
	}
	st, _ := s.currentState()
	out := Status{Restarts: st.restartStats.restarts, LastExit: st.restartStats.lastExit}
	switch st.status() {
	case statusNotStarted:
		return Status{}, false
	case statusRunning:
		out.Health = HealthOK
	case statusRestarting:
		out.Health = HealthRestarting
	case statusStopped:
		out.Health = HealthStopped
	}
	// A process that exited, which the supervisor hasn't recorded: it doesn't know
	// yet, or restarts are off.
	if st.proc != nil && !st.ready() {
		out.LastExit = st.proc.exit()
	}
	return out, true
}

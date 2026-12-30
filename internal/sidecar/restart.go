package sidecar

import (
	"fmt"
	"strconv"
	"time"
)

// RestartPolicy is how a sidecar that exits is restarted, and how long
// requests wait for it meanwhile (docs/designs/sidecar-restarts.md). The zero
// policy restarts nothing, and no request waits.
type RestartPolicy struct {
	// MaxAttempts is how many attempts in a row may fail before the sidecar is
	// given up on. 0 turns restarts and waiting off.
	MaxAttempts int
	// MaxDelay is the longest delay between two attempts, at least
	// MinRestartDelay.
	MaxDelay time.Duration
	// MaxWait is how long after the sidecar went down requests still wait for
	// it. 0 fails them at once.
	MaxWait time.Duration
}

// DefaultRestartPolicy is a server's, for what its environment doesn't set.
var DefaultRestartPolicy = RestartPolicy{MaxAttempts: 10, MaxDelay: 30 * time.Second, MaxWait: 10 * time.Second}

// MinRestartDelay is the delay after the first failed attempt, which each
// further failure doubles.
const MinRestartDelay = 100 * time.Millisecond

// ParseRestartAttempts is raw as a RestartPolicy's MaxAttempts, as a person
// writes it.
func ParseRestartAttempts(raw string) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("must be a whole number, 0 or higher, not %q", raw)
	}
	return n, nil
}

// ParseRestartDelay is raw as a RestartPolicy's MaxDelay, as a person writes it.
func ParseRestartDelay(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil || d < MinRestartDelay {
		return 0, fmt.Errorf("must be a duration of at least %s, such as 500ms, 30s or 1m, not %q", MinRestartDelay, raw)
	}
	return d, nil
}

// ParseRestartWait is raw as a RestartPolicy's MaxWait, as a person writes it.
func ParseRestartWait(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("must be a duration such as 500ms, 10s or 1m, or 0s to not wait, not %q", raw)
	}
	return d, nil
}

package sidecar

import (
	"testing"
	"time"
)

func TestParseRestartAttempts(t *testing.T) {
	for raw, want := range map[string]int{"0": 0, "1": 1, "10": 10, "100": 100} {
		if got, err := ParseRestartAttempts(raw); err != nil || got != want {
			t.Errorf("%q: %d %v, want %d", raw, got, err, want)
		}
	}
	for _, bad := range []string{"", "-1", "1.5", "5s", "unlimited"} {
		if got, err := ParseRestartAttempts(bad); err == nil {
			t.Errorf("%q was accepted, as %d", bad, got)
		}
	}
}

func TestParseRestartDelay(t *testing.T) {
	for raw, want := range map[string]time.Duration{"100ms": 100 * time.Millisecond, "30s": 30 * time.Second, "1m30s": 90 * time.Second} {
		if got, err := ParseRestartDelay(raw); err != nil || got != want {
			t.Errorf("%q: %s %v, want %s", raw, got, err, want)
		}
	}
	for _, bad := range []string{"", "0", "0s", "99ms", "-1s", "30", "soon"} {
		if got, err := ParseRestartDelay(bad); err == nil {
			t.Errorf("%q was accepted, as %s", bad, got)
		}
	}
}

func TestParseRestartWait(t *testing.T) {
	for raw, want := range map[string]time.Duration{"0s": 0, "500ms": 500 * time.Millisecond, "1m": time.Minute} {
		if got, err := ParseRestartWait(raw); err != nil || got != want {
			t.Errorf("%q: %s %v, want %s", raw, got, err, want)
		}
	}
	for _, bad := range []string{"", "-1s", "10", "soon"} {
		if got, err := ParseRestartWait(bad); err == nil {
			t.Errorf("%q was accepted, as %s", bad, got)
		}
	}
}

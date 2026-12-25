package sidecartest

import (
	"context"
	"log/slog"
	"os"
	"sync/atomic"
	"testing"
)

// Spawned knows the last process that a sidecar's supervisor started, from the
// supervisor's log, so that a test can kill it as a crash would.
type Spawned struct{ pid atomic.Int64 }

// Logger is the logger to give the supervisor. It discards what it's given.
func (s *Spawned) Logger() *slog.Logger { return slog.New(spawnedHandler{slog.DiscardHandler, s}) }

// PID is the last process's id: 0 before the first.
func (s *Spawned) PID() int { return int(s.pid.Load()) }

// Kill kills the last process.
func (s *Spawned) Kill(t testing.TB) {
	t.Helper()
	proc, err := os.FindProcess(s.PID())
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatal(err)
	}
}

type spawnedHandler struct {
	slog.Handler
	spawned *Spawned
}

func (h spawnedHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h spawnedHandler) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "Sidecar started" {
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "child_pid" {
				h.spawned.pid.Store(a.Value.Int64())
			}
			return true
		})
	}
	return nil
}

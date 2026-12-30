// Package filelock takes an open file's lock, across processes: the exclusive
// one, which one holder has alone, or a shared one, which any number may hold
// while nobody has the exclusive one. The system releases a lock when its
// process ends, so a crash never leaves one held.
package filelock

import (
	"context"
	"errors"
	"os"
	"time"
)

// ErrHeld is a lock that can't be taken, because of one that another process, or
// another open of the file, holds.
var ErrHeld = errors.New("the lock is held")

// pollInterval is how often Lock tries again while the lock is held.
const pollInterval = 25 * time.Millisecond

// Lock takes f's exclusive lock, waiting while it's held, until ctx is done. An
// error other than the lock being held, such as a file system without locks,
// returns at once.
func Lock(ctx context.Context, f *os.File) error { return retry(ctx, f, TryLock) }

// LockShared takes a shared lock on f, waiting as Lock does while another holds
// the exclusive one.
func LockShared(ctx context.Context, f *os.File) error { return retry(ctx, f, TryLockShared) }

// retry calls try until the lock isn't held, or ctx is done.
func retry(ctx context.Context, f *os.File, try func(*os.File) error) error {
	for {
		err := try(f)
		if !errors.Is(err, ErrHeld) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

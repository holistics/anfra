//go:build !windows

package filelock

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// TryLock takes f's exclusive lock without waiting: ErrHeld when another holds
// it, or a shared one.
func TryLock(f *os.File) error { return tryLock(f, unix.LOCK_EX) }

// TryLockShared takes a shared lock on f without waiting: ErrHeld when another
// holds the exclusive one.
func TryLockShared(f *os.File) error { return tryLock(f, unix.LOCK_SH) }

func tryLock(f *os.File, kind int) error {
	err := unix.Flock(int(f.Fd()), kind|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return ErrHeld
	}
	return err
}

// Unlock releases f's lock.
func Unlock(f *os.File) { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN) }

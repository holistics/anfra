package filelock

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// TryLock takes f's exclusive lock without waiting: ErrHeld when another holds
// it, or a shared one.
func TryLock(f *os.File) error { return tryLock(f, windows.LOCKFILE_EXCLUSIVE_LOCK) }

// TryLockShared takes a shared lock on f without waiting: ErrHeld when another
// holds the exclusive one.
func TryLockShared(f *os.File) error { return tryLock(f, 0) } // a lock is shared unless a flag says otherwise

func tryLock(f *os.File, kind uint32) error {
	err := windows.LockFileEx(windows.Handle(f.Fd()), kind|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrHeld
	}
	return err
}

// Unlock releases f's lock.
func Unlock(f *os.File) {
	_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &windows.Overlapped{})
}

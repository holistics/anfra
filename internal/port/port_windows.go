//go:build windows

package port

import (
	"errors"

	"golang.org/x/sys/windows"
)

// InUse reports whether listening failed because the address is taken:
// Windows' own error, which syscall.EADDRINUSE doesn't match.
func InUse(err error) bool { return errors.Is(err, windows.WSAEADDRINUSE) }

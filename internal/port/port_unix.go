//go:build !windows

package port

import (
	"errors"
	"syscall"
)

// InUse reports whether listening failed because the address is taken.
func InUse(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }

//go:build unix

package templates

import (
	"io/fs"
	"syscall"
)

// links is how many names the file of info has, or 1 when the file system
// doesn't say.
func links(_ fs.File, info fs.FileInfo) (uint64, error) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink), nil //nolint:unconvert // uint16 on darwin
	}
	return 1, nil
}

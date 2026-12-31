//go:build !unix && !windows

package templates

import (
	"errors"
	"io/fs"
)

// links refuses every file: this system can't tell how many names one has.
func links(fs.File, fs.FileInfo) (uint64, error) {
	return 0, errors.New("this system can't tell whether a file has other names")
}

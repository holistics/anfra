//go:build !windows

package cancelreader

import (
	"io"

	"github.com/muesli/cancelreader"
)

// NewReader is cancelreader.NewReader.
func NewReader(in io.Reader) (cancelreader.CancelReader, error) {
	return cancelreader.NewReader(in)
}

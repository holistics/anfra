//go:build !embed_docs

package docs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// Dev builds embed no docs. They read the asset that scripts/docs-corpus
// wrote: the file that ANFRA_DOCS_ASSET names, or else .docs/docs.gob.gz in
// the checkout this anfra was built from, so that a dev build finds its docs
// whichever folder it runs in.
func assetBytes() ([]byte, error) {
	file := os.Getenv("ANFRA_DOCS_ASSET")
	if file == "" {
		_, source, _, ok := runtime.Caller(0)
		if !ok || !filepath.IsAbs(source) {
			return nil, fmt.Errorf("%w: set ANFRA_DOCS_ASSET to the docs.gob.gz that scripts/docs-corpus wrote", ErrUnavailable)
		}
		file = filepath.Join(filepath.Dir(source), "..", "..", ".docs", "docs.gob.gz")
	}
	data, err := os.ReadFile(file) //nolint:gosec // G703: the developer names the file, in ANFRA_DOCS_ASSET
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s doesn't exist. Build it with scripts/docs-corpus", ErrUnavailable, file)
	}
	return data, err
}

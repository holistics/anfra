//go:build !embed_docs

package docs

import (
	"compress/gzip"
	"encoding/gob"
	"fmt"
	"io"
)

// This file, chunk.go and markdown.go are for scripts/docs-corpus, which
// builds the asset. Release builds leave them out, and goldmark with them:
// they only read the asset.

// WriteAsset writes the corpus as the asset that anfra reads: its gob
// encoding, gzipped. The same corpus always gives the same bytes.
func WriteAsset(w io.Writer, c Corpus) error {
	zw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	if err := gob.NewEncoder(zw).Encode(asset{Corpus: c}); err != nil {
		return fmt.Errorf("encode the docs: %w", err)
	}
	return zw.Close()
}

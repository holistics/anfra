//go:build embed_docs

package docs

import _ "embed"

// Release builds embed the docs. The build pipeline drops the asset that
// scripts/docs.sh built at assets/docs.gob.gz before
// `go build -tags embed_docs`, and fails to build without it.
//
//go:embed assets/docs.gob.gz
var embedded []byte

func assetBytes() ([]byte, error) { return embedded, nil }

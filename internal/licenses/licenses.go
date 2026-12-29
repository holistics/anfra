// Package licenses holds the third-party notices a release embeds: the licenses
// of everything built into anfra, its sidecars' included, which `anfra
// licenses` prints.
package licenses

import (
	"embed"
	"io/fs"
)

// The release writes THIRD_PARTY_NOTICES.txt into files/ before `go build`
// (scripts/join-notices.sh writes it). A build output, not committed: the placeholder
// keeps the pattern valid without it.
//
//go:embed all:files
var files embed.FS

// Text is the notices this anfra was built with, and false when it was built
// without them, as a build from source is.
func Text() (string, bool) {
	b, err := fs.ReadFile(files, "files/THIRD_PARTY_NOTICES.txt")
	return string(b), err == nil && len(b) > 0
}

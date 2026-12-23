// Package samples is an example of every version of every usage event, as the
// CLI writes it. A server that receives them tests that it takes each one.
package samples

import (
	"embed"
	"io/fs"
)

//go:embed *.json
var files embed.FS

// Events are the samples, by file name: <event>.v<version>.json.
func Events() map[string][]byte {
	out := map[string][]byte{}
	names, _ := fs.Glob(files, "*.json")
	for _, name := range names {
		out[name], _ = files.ReadFile(name)
	}
	return out
}

package templates

import "time"

// fetchLimits are how much a template may hold, and how long fetching it may
// take. Each is counted while reading, so a file or an answer over its limit
// is never read whole.
type fetchLimits struct {
	// index is the most an index.json may hold, and tarball a template's
	// tarball, compressed.
	index, tarball int64
	// unpacked is the most a tarball may hold, unpacked, and entries how many
	// entries it may hold.
	unpacked int64
	entries  int
	// app, aml, manifest, duckdb, other and preview are the most each kind of
	// file may hold: other is a data_sources.yml.
	app, aml, manifest, duckdb, other, preview int
	// idle is the longest a request may wait for a byte, its connection and its
	// answer's headers included, and request the longest it may take.
	idle, request time.Duration
	// redirects is how many redirects a request follows.
	redirects int
}

var limits = fetchLimits{
	index: 5 << 20, tarball: 100 << 20, unpacked: 256 << 20, entries: 2000,
	app: 5 << 20, aml: 1 << 20, manifest: 256 << 10, duckdb: 200 << 20, other: 64 << 10, preview: 1 << 20,
	idle: 30 * time.Second, request: 10 * time.Minute, redirects: 5,
}

// file is the most the template's file at p may hold.
func (l fetchLimits) file(p string) int {
	switch kindOf(p) {
	case appFile:
		return l.app
	case amlFile:
		return l.aml
	case manifestKind:
		return l.manifest
	case duckdbFile:
		return l.duckdb
	case previewKind:
		return l.preview
	}
	return l.other
}

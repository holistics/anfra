package usagestats

import (
	"path/filepath"
	"time"
)

// described is when a repo was last described in an event, kept in the repo's
// own state folder.
type described struct {
	On string `json:"described_on"` // the day, UTC: 2026-12-21
}

func describedPath(repoDataDir string) string {
	return filepath.Join(repoDataDir, "usage-stats.json")
}

// DescribedToday reports whether the repo whose state is in repoDataDir was
// described today.
func DescribedToday(repoDataDir string) bool {
	var d described
	return readJSON(describedPath(repoDataDir), &d) == nil && d.On == today()
}

// MarkDescribed records that it was, today.
func MarkDescribed(repoDataDir string) {
	_ = writeJSON(describedPath(repoDataDir), described{On: today()})
}

func today() string { return time.Now().UTC().Format(time.DateOnly) }

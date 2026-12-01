package repo

import (
	"os"
	"path/filepath"
	"strings"
)

// AppFile is the file a path under the repo's apps/ names, or "" when it names none: outside
// apps/, a dot-file or under a dot-directory, or not a regular file. rel is slash-separated and
// relative to apps/.
func AppFile(repoDir, rel string) string {
	// Resolved, so a repo reached through a symlink (macOS's /var, say) still matches its files.
	apps, err := filepath.EvalSymlinks(filepath.Join(repoDir, "apps"))
	if err != nil {
		return ""
	}
	if apps, err = filepath.Abs(apps); err != nil {
		return ""
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || strings.HasPrefix(part, ".") {
			return ""
		}
	}
	file, err := filepath.EvalSymlinks(filepath.Join(apps, filepath.FromSlash(rel)))
	if err != nil || !strings.HasPrefix(file, apps+string(os.PathSeparator)) {
		return ""
	}
	// Confined above: under apps/, through symlinks too, no dot-entries.
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() { //nolint:gosec // G703: confined to apps/
		return ""
	}
	return file
}

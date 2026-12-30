package dataapp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/holistics/anfra/internal/repofiles"
	"github.com/holistics/anfra/shared/repoformat"
)

// ReadLocal reads the Data App named id from its file in the repo at repoDir, as the file is now. id
// is its path in the repo, such as apps/sales.html. ok is false when there's no such Data App. It
// fails only when the repo's ignore setting can't be read, so whether there is one isn't known.
func ReadLocal(repoDir, id string) (app App, ok bool, err error) {
	if !repoformat.DataApp(id) {
		return App{}, false, nil
	}
	ignore, err := repofiles.ReadIgnore(repoDir)
	if err != nil {
		return App{}, false, err
	}
	file := File(repoDir, strings.TrimPrefix(id, repoformat.AppsDir+"/"), ignore)
	if file == "" {
		return App{}, false, nil
	}
	definition, err := os.ReadFile(file) //nolint:gosec // G304: File confines it to apps/
	if err != nil {
		return App{}, false, nil //nolint:nilerr // a file that can't be read is no Data App
	}
	return Read(definition), true, nil
}

// File is the file a path under apps/ names, or "" when it names none: outside apps/, not a file of
// the repo, such as a dot-file or one that ignore, the repo's setting, leaves out, or not a regular file.
func File(repoDir, rel string, ignore repoformat.Ignore) string {
	// Resolved, so a repo reached through a symlink (macOS's /var, say) still matches its files.
	apps, err := filepath.EvalSymlinks(filepath.Join(repoDir, "apps"))
	if err != nil {
		return ""
	}
	if apps, err = filepath.Abs(apps); err != nil {
		return ""
	}
	// On Windows, neither belongs in a Data App file's path: it reads \ as a
	// separator, which would get past the dot-file rule below, and : as a file's
	// hidden stream.
	if runtime.GOOS == "windows" && strings.ContainsAny(rel, `\:`) {
		return ""
	}
	if !ignore.Publishable(repoformat.AppsDir + "/" + rel) {
		return ""
	}
	file, err := filepath.EvalSymlinks(filepath.Join(apps, filepath.FromSlash(rel)))
	if err != nil || !strings.HasPrefix(file, apps+string(os.PathSeparator)) {
		return ""
	}
	// On Windows, again on the file's real name: Windows opens a file by its
	// short name too, which has no dot (SECRET~1 for .secret).
	if runtime.GOOS == "windows" {
		for _, part := range strings.Split(strings.TrimPrefix(file, apps+string(os.PathSeparator)), string(os.PathSeparator)) {
			if strings.HasPrefix(part, ".") {
				return ""
			}
		}
	}
	// Confined above: under apps/, through symlinks too, no dot-entries.
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() { //nolint:gosec // G703: confined to apps/
		return ""
	}
	return file
}

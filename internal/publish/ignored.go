package publish

import (
	"fmt"
	"slices"

	"github.com/holistics/anfra/internal/publish/workdir"
	"github.com/holistics/anfra/internal/repofiles"
	"github.com/holistics/anfra/shared/repoformat"
)

// warnOfIgnored names the files that a publish of tree removed from the org
// because the repo ignores them. published is what the org had.
func warnOfIgnored(t *told, tree workdir.Tree, published map[string]string) {
	var removed []string
	for p := range published {
		if tree.Ignored(p) {
			removed = append(removed, p)
		}
	}
	if len(removed) > 0 {
		slices.Sort(removed)
		t.WarnList("ignored_files_removed", fmt.Sprintf("The publish removed %d %s from the org, because %s ignores %s:",
			len(removed), pick(len(removed), "file", "files"), repoformat.ConfigFile, itThem(len(removed))), removed)
	}
}

// nowIgnoredTexts says what a merge into dir did, or means, for files that the
// repo's settings ignore since that merge: those it deleted, and those of
// before, the folder's files until then, that stay here and are no longer
// published. Conflicts say so themselves.
func nowIgnoredTexts(dir string, m merged, before workdir.Tree) []string {
	ignore, err := repofiles.ReadIgnore(dir)
	if err != nil {
		return nil // the settings file is itself in conflict
	}
	gone := map[string]bool{} // deleted, or in conflict
	var deleted, left []string
	for _, c := range m.changes {
		if c.Change != "deleted" {
			continue
		}
		gone[c.Path] = true
		if ignore.Entry(c.Path) != "" && !slices.Contains(m.noAccess, c.Path) {
			deleted = append(deleted, c.Path)
		}
	}
	for _, c := range m.conflicts {
		for _, f := range c.Files {
			gone[f.Path] = true
		}
	}
	for _, p := range before.Paths() {
		if !before.Ignored(p) && ignore.Entry(p) != "" && !gone[p] {
			left = append(left, p)
		}
	}
	var texts []string
	if n := len(deleted); n > 0 {
		texts = append(texts, fmt.Sprintf("Deleted %s from this folder, because the repo now ignores %s (%s).", joinPaths(firstPaths(deleted)), itThem(n), repoformat.ConfigFile))
	}
	if n := len(left); n > 0 {
		texts = append(texts, fmt.Sprintf("The repo now ignores %s (%s), so anfra won't publish or load %s. %s in this folder.",
			joinPaths(firstPaths(left)), repoformat.ConfigFile, itThem(n), pick(n, "The file stays", "The files stay")))
	}
	return texts
}

// firstPaths is the first shownPaths of paths, and how many more there are.
func firstPaths(paths []string) []string {
	n := len(paths)
	if n <= shownPaths {
		return paths
	}
	return append(paths[:shownPaths:shownPaths], fmt.Sprintf("%d more", n-shownPaths))
}

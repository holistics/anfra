package repoformat

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// FilesVersion is the version of the rule that says which files make up a repo
// (Publishable, and Ignore over it). The CLI and an org's server each send
// theirs, as project_files_version, and pull and publish stop when the two
// differ: files that one side counts and the other doesn't would be refused, or
// deleted. A side that sends none has the first rule, from before versions.
// Raise it with a change to the rule for every repo, not for a new setting that
// a repo turns on: a side that doesn't know the setting refuses it
// (docs/designs/project-files.md).
const FilesVersion = 2

// Ignore is a repo's own list of files and folders that aren't part of it, its
// setting `ignore`: each a path from the repo's root that starts with "/", and
// covers what's at or under it. It only leaves files out: what isn't a resource
// file stays out, whatever it lists.
type Ignore []string

// Check refuses an entry Ignore can't take, saying how to fix it.
func (ig Ignore) Check() error {
	for _, entry := range ig {
		if err := checkIgnoreEntry(entry); err != nil {
			return err
		}
	}
	return nil
}

func checkIgnoreEntry(entry string) error {
	rel, rooted := strings.CutPrefix(entry, "/")
	rel = strings.TrimSuffix(rel, "/")
	configDir := path.Dir(ConfigFile)
	switch {
	case !rooted:
		return fmt.Errorf("ignore lists %q, which doesn't start with /. Write its path from the repo's root, such as /examples", entry)
	case rel == "":
		return errors.New(`ignore lists "/", which is the whole repo. List the files and folders to leave out, such as /examples`)
	case strings.ContainsAny(rel, "*?"):
		return fmt.Errorf("ignore lists %q, but it takes no wildcards. List each file or folder by its path, such as /examples", entry)
	case strings.Contains(rel, `\`), path.Clean(rel) != rel, strings.HasPrefix(rel, "/"), rel == "..", strings.HasPrefix(rel, "../"):
		return fmt.Errorf(`ignore lists %q, which isn't a plain path. Write it with single slashes, and without "." or ".." parts, such as /examples/old`, entry)
	case rel == configDir, strings.HasPrefix(rel, configDir+"/"):
		return fmt.Errorf("ignore lists %q, but %s/ holds this setting, so it can't be left out. Remove the entry", entry, configDir)
	}
	return nil
}

// Entry is the entry of ig that leaves out the file or folder at p, a path as
// Publishable takes it, or "" when none does.
func (ig Ignore) Entry(p string) string {
	for _, entry := range ig {
		rel := strings.Trim(entry, "/")
		if p == rel || strings.HasPrefix(p, rel+"/") {
			return entry
		}
	}
	return ""
}

// Publishable reports whether a publish of a repo that ignores ig carries the
// file at p.
func (ig Ignore) Publishable(p string) bool { return Publishable(p) && ig.Entry(p) == "" }

// Folder reports whether dir can hold the repo's resource files: a resource
// folder that ig doesn't leave out.
func (ig Ignore) Folder(dir string) bool { return IsResourceFolder(dir) && ig.Entry(dir) == "" }

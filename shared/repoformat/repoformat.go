// Package repoformat is what an anfra repo is, as anything handling one outside
// the engine needs it: which files make up a repo (Publishable), which of them
// are Data Apps, what they are called and which datasets they use (DataApp,
// AppLabel, AppDatasets), and how a file's content is named (BlobID). anfra core
// owns it, as it owns the repo format; anfra-cloud imports it, so a server, the CLI and every host agree on them.
package repoformat

import (
	"crypto/sha1" //nolint:gosec // G505: git names blobs by SHA-1; BlobID computes such names, nothing secret
	"encoding/hex"
	"html"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// AppsDir is where a repo's Data Apps are: published whole.
//
// TODO: configurable, in the repo's config, rather than fixed.
const AppsDir = "apps"

// ConfigFile is the repo's settings file, relative to its root: the one file
// a publish carries that isn't a resource file (shared/repoconfig).
const ConfigFile = ".anfra/config.yml"

// HolisticsDir is the one dot-folder that holds resources: the repo's AML
// settings, such as its tags, and AML modules. Only the one at the root, and
// only its AML.
const HolisticsDir = ".holistics"

// What of a repo a publish carries rests on four concepts, each built only on
// the ones before it:
//
//  1. A resource-ignored part, of a path: one that marks what's kept beside
//     the repo's resources rather than being one, so nothing at or under it is
//     taken for a resource (resourceIgnored). That keeps tools' state, secrets
//     and installed code from being read, listed or published by mistake, and
//     spares reading what can hold none. HolisticsDir, at the root, is the one
//     exception. It has nothing to do with .gitignore, which says what belongs
//     in version control.
//  2. A resource folder: the root, or a folder none of whose parts is
//     resource-ignored (IsResourceFolder).
//  3. A resource file: a file in a resource folder whose own name isn't
//     resource-ignored, and that's AML or under AppsDir (IsResourceFile).
//  4. Publishable: a resource file, or ConfigFile (Publishable).
//
// These are the same for every repo. A repo leaves out more with its own
// setting (Ignore). Changing any of this changes FilesVersion.
//
// Paths are slash-separated and relative to the repo's root. One that isn't
// well formed, with an empty part or from the filesystem's root, is neither a
// resource folder nor a resource file.

func resourceIgnored(part string) bool {
	return strings.HasPrefix(part, ".") || part == "node_modules"
}

// IsResourceFolder reports whether dir is a resource folder: the root, or a
// folder none of whose parts is resource-ignored, but HolisticsDir. It's where resource files can
// be, whether or not any is there now.
func IsResourceFolder(dir string) bool {
	if dir == "" {
		return true
	}
	for i, part := range strings.Split(dir, "/") {
		if i == 0 && part == HolisticsDir {
			continue
		}
		if part == "" || resourceIgnored(part) {
			return false
		}
	}
	return true
}

// IsResourceFile reports whether path is a resource file: a file in a resource
// folder whose own name isn't resource-ignored, and that's AML (*.aml) or under
// AppsDir. It defines a resource, such as a dataset, a model or a Data App, or
// is one a Data App refers to.
func IsResourceFile(path string) bool {
	dir, name := "", path
	if i := strings.LastIndex(path, "/"); i >= 0 {
		dir, name = path[:i], path[i+1:]
		if dir == "" {
			return false // a path from the filesystem's root, not the repo's
		}
	}
	if name == "" || resourceIgnored(name) || !IsResourceFolder(dir) {
		return false
	}
	return strings.HasSuffix(strings.ToLower(name), ".aml") || dir == AppsDir || strings.HasPrefix(dir, AppsDir+"/")
}

// Publishable reports whether a publish carries the file at path: a resource
// file, or ConfigFile, the repo's settings.
//
// A publish carries the repo as its format says, the same on every machine,
// with or without git, so nothing else beside it, such as a .env, build output
// or notes, is ever sent (PUBLISH.md §What gets published). The CLI selects with
// it, and a server refuses what it doesn't allow.
func Publishable(path string) bool {
	return path == ConfigFile || IsResourceFile(path)
}

// DataApp reports whether a file is a Data App definition: an .html file under
// AppsDir that a publish carries. The other files there are what definitions
// refer to (an image, a script). path is as Publishable takes it.
func DataApp(path string) bool {
	return strings.HasPrefix(path, AppsDir+"/") && strings.HasSuffix(strings.ToLower(path), ".html") && Publishable(path)
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// AppLabel is what a host calls a Data App: its definition's <title>, with
// whitespace collapsed and entities decoded, or else its file name. p is the
// definition's slash-separated path, content its HTML.
func AppLabel(p string, content []byte) string {
	if m := titleRe.FindSubmatch(content); m != nil {
		if title := strings.Join(strings.Fields(string(m[1])), " "); title != "" {
			return html.UnescapeString(title)
		}
	}
	return path.Base(p)
}

// BlobID is content's git blob id: SHA-1 over "blob <size>\0" and the content,
// as git names it with no filters applied. It is what a publish names a file's
// content by, and what a server, storing it in git, answers for it.
func BlobID(content []byte) string {
	h := sha1.New() //nolint:gosec // G401: git's object naming
	h.Write([]byte("blob " + strconv.Itoa(len(content)) + "\x00"))
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}

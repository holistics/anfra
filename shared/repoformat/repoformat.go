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
// under a dot folder that a publish carries (shared/repoconfig).
const ConfigFile = ".anfra/config.yml"

// TemplatesFile is the repo's install record of app templates, relative to its
// root (shared/templates): published like ConfigFile, but not settings, so
// anyone who may publish may change it.
const TemplatesFile = ".anfra/templates.yml"

// Publishable reports whether a file is part of an anfra repo, so a publish
// carries it: its AML (*.aml), its Data Apps (everything under AppsDir), its
// settings (ConfigFile), and its install record (TemplatesFile). path is
// slash-separated and relative to the repo root.
//
// A publish carries the repo, not the folder it is in: what the server uses,
// chosen by the repo's format, the same on every machine, with or without git.
// So a .env, build output, notes or scripts beside the repo are never sent, and
// nothing depends on .gitignore, which says what belongs in version control, a
// different question (PUBLISH.md §What gets published). Within the repo, never:
//
//   - a path with a part starting with ".", but ConfigFile and TemplatesFile:
//     git's own files, the rest of the repo's config (.anfra/, whose
//     data_sources.yml holds credentials, and config.local.yml a member's own
//     settings), editors' and tools' state;
//   - a path through node_modules: a Data App's installed dependencies.
//
// The CLI selects with it, and a server refuses what it does not allow, so
// neither a modified client nor a mistake in one can publish anything else.
func Publishable(path string) bool {
	if path == ConfigFile || path == TemplatesFile {
		return true
	}
	parts := strings.Split(path, "/")
	for _, p := range parts {
		if p == "" || strings.HasPrefix(p, ".") || p == "node_modules" {
			return false
		}
	}
	return parts[0] == AppsDir && len(parts) > 1 || strings.HasSuffix(strings.ToLower(path), ".aml")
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

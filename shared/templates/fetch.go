package templates

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/holistics/anfra/shared/jsonkit"
)

// Ref names a template at a version: its ID, and a released Version or a
// Commit, a commit or branch of its repo. Neither is the latest release.
type Ref struct {
	ID      string
	Version string
	Commit  string
}

// ParseRef reads a reference as a user writes it: <id> for the latest
// release, <id>@<version> for a released version, <id>#<ref> for a commit or
// branch. An ID is owner/repo[/path].
func ParseRef(s string) (Ref, error) {
	var r Ref
	id, commit, byCommit := strings.Cut(s, "#")
	id, version, byVersion := strings.Cut(id, "@")
	r.ID, r.Version, r.Commit = id, version, commit
	parts := strings.Split(id, "/")
	switch {
	case len(parts) < 2 || slices.Contains(parts, ""):
		return Ref{}, fmt.Errorf("%q isn't a template: write owner/repo[/path], with @<version> or #<commit> after it if you want one", s)
	case byVersion && version == "", byCommit && commit == "":
		return Ref{}, fmt.Errorf("%q names no version after its @ or # sign", s)
	case byVersion && byCommit:
		return Ref{}, fmt.Errorf("%q names both a version and a commit. Write one", s)
	}
	return r, nil
}

// Fetcher gets a template's files at a version or commit.
type Fetcher interface {
	Fetch(ctx context.Context, ref Ref) (Template, error)
}

// IndexFetcher fetches templates as their repo's index.json lists them: a
// release is a GitHub Release asset whose SHA-256 the index gives, and a
// commit is its repo's archive on GitHub. The index is read from the repo,
// public, on GitHub: at its default branch, or at the commit fetched. It
// calls no GitHub API.
type IndexFetcher struct {
	// CacheDir is where each index is kept between fetches: it is fetched at
	// most once a day, and when that fails the cached copy is used without
	// complaint. Empty: the index is fetched each time.
	CacheDir string
	// Off turns fetching indexes off: only the cached copies are read.
	Off bool
	// RawURL is where repos' files are fetched from:
	// https://raw.githubusercontent.com when empty.
	RawURL string
	// GitHubURL is where repo archives are fetched from:
	// https://codeload.github.com when empty.
	GitHubURL string
	// ReleaseURL is where the release assets the index lists under
	// https://github.com are downloaded from: GitHub's when empty.
	ReleaseURL string
	// Client is the HTTP client: http.DefaultClient when nil.
	Client *http.Client
	// Now is the time the cache's age is counted to: time.Now when nil.
	Now func() time.Time
}

// Fetch gets ref's files and the fields its repo's index describes. A
// release's tarball must match the index's checksum. A commit's files come
// from its repo's archive, with the fields of the index at that commit.
func (f *IndexFetcher) Fetch(ctx context.Context, ref Ref) (Template, error) {
	owner, rest, _ := strings.Cut(ref.ID, "/")
	repo, _, _ := strings.Cut(rest, "/")
	repoID := owner + "/" + repo
	at := repoID
	if ref.Commit != "" {
		at += "#" + ref.Commit
	}
	idx, err := f.index(ctx, repoID, cmp.Or(ref.Commit, "HEAD"), at)
	if err != nil {
		return Template{}, err
	}
	entry, listed := idx.Templates[ref.ID]
	if !listed {
		return Template{}, fmt.Errorf("the index.json of %s lists no template %s", at, ref.ID)
	}
	t := Template{ID: ref.ID, Fields: entry.Fields, Models: entry.Models}

	var url, sum string
	if ref.Commit != "" {
		url = strings.TrimSuffix(cmp.Or(f.GitHubURL, "https://codeload.github.com"), "/") + "/" + owner + "/" + repo + "/tar.gz/" + ref.Commit
	} else {
		t.Version = cmp.Or(ref.Version, entry.Latest)
		var rel *Release
		for i := range entry.Releases {
			if entry.Releases[i].Version == t.Version {
				rel = &entry.Releases[i]
			}
		}
		if rel == nil {
			return Template{}, fmt.Errorf("the index.json of %s lists no version %s of %s", at, t.Version, ref.ID)
		}
		url, sum, t.Commit = rel.Tarball, rel.SHA256, rel.Commit
		if asset, ok := strings.CutPrefix(url, "https://github.com/"); ok && f.ReleaseURL != "" {
			url = strings.TrimSuffix(f.ReleaseURL, "/") + "/" + asset
		}
	}

	body, err := f.get(ctx, url)
	if err != nil {
		return Template{}, err
	}
	if sum != "" {
		got := sha256.Sum256(body)
		if hex.EncodeToString(got[:]) != sum {
			return Template{}, fmt.Errorf("the tarball %s doesn't match the checksum the index.json of %s gives for %s@%s, so it wasn't used", url, at, ref.ID, t.Version)
		}
	}
	commit, files, err := untar(body, templatePath(ref.ID))
	if err != nil {
		return Template{}, fmt.Errorf("read %s: %w", url, err)
	}
	if ref.Commit != "" {
		t.Commit = commit
	}
	if len(files) == 0 {
		return Template{}, fmt.Errorf("%s holds no template %s", url, ref.ID)
	}
	t.Files = files
	return t, nil
}

// templatePath is the template's folder within its repo: "" at its root.
func templatePath(id string) string {
	parts := strings.SplitN(id, "/", 3)
	if len(parts) < 3 {
		return ""
	}
	return parts[2]
}

// index is the index.json of repo, owner/repo, at gitRef, which at names
// as the user wrote it: the cached copy when it's under a day old, else a
// fresh one, else, when that fails, the cached copy however old. Each repo
// and ref has its own cached copy.
func (f *IndexFetcher) index(ctx context.Context, repo, gitRef, at string) (Index, error) {
	url := strings.TrimSuffix(cmp.Or(f.RawURL, "https://raw.githubusercontent.com"), "/") + "/" + repo + "/" + gitRef + "/index.json"
	var cache string
	var cached []byte
	fresh := false
	if f.CacheDir != "" {
		key := sha256.Sum256([]byte(repo + "/" + gitRef))
		cache = filepath.Join(f.CacheDir, "templates-index", hex.EncodeToString(key[:8])+".json")
		if info, err := os.Stat(cache); err == nil {
			now := time.Now
			if f.Now != nil {
				now = f.Now
			}
			fresh = now().Sub(info.ModTime()) < 24*time.Hour
			cached, _ = os.ReadFile(cache) //nolint:gosec // G304: the cache's own file
		}
	}
	body := cached
	if !fresh && !f.Off {
		got, err := f.get(ctx, url)
		switch {
		case err == nil:
			body = got
			if cache != "" {
				_ = os.MkdirAll(filepath.Dir(cache), 0o755) //nolint:gosec // G301: a cache folder
				_ = os.WriteFile(cache, got, 0o644)         //nolint:gosec // G306: a public index
			}
		case cached == nil && errors.Is(err, errNotFound):
			return Index{}, fmt.Errorf("there is no index.json in %s: a templates repo must be public on GitHub, with the index.json `anfra template index` writes committed at its root", at)
		case cached == nil:
			return Index{}, fmt.Errorf("fetch the index.json of %s: %w", at, err)
		}
	}
	if body == nil {
		return Index{}, fmt.Errorf("fetching templates indexes is turned off, and there is no copy of the index.json of %s", at)
	}
	var idx Index
	if err := jsonkit.Unmarshal(body, &idx); err != nil {
		return Index{}, fmt.Errorf("read the index.json of %s: %w", at, err)
	}
	return idx, nil
}

// errNotFound is a GET answered 404: on GitHub, a missing file, or a repo
// that is missing or private.
var errNotFound = errors.New("not found")

func (f *IndexFetcher) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	client := f.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("GET %s: %w", url, errNotFound)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, res.Status)
	}
	return io.ReadAll(res.Body)
}

// untar reads a repo's archive, as GitHub and git archive write one: every
// file under one top folder, the commit in the global header's comment. It
// answers that commit and the files under dir, by path within it, and refuses
// any other kind of entry under dir, or any file a template can't hold.
func untar(body []byte, dir string) (string, map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return "", nil, err
	}
	tr := tar.NewReader(&atMost{r: gz, left: limits.unpacked})
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	var commit string
	files := map[string][]byte{}
	for entries := 0; ; entries++ {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return commit, files, checkFiles(files)
		}
		if err != nil {
			return "", nil, err
		}
		if entries == limits.entries {
			return "", nil, fmt.Errorf("it holds over %d entries", limits.entries)
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			commit = h.PAXRecords["comment"]
			continue
		}
		_, name, _ := strings.Cut(h.Name, "/")
		rel, ok := strings.CutPrefix(name, prefix)
		if !ok || rel == "" || h.Typeflag == tar.TypeDir {
			continue
		}
		if err := checkPath(rel); err != nil {
			return "", nil, err
		}
		if h.Typeflag != tar.TypeReg {
			return "", nil, fmt.Errorf("the template's %s isn't a regular file", rel)
		}
		if _, ok := files[rel]; ok {
			return "", nil, fmt.Errorf("it holds the template's %s twice", rel)
		}
		if files[rel], err = readAtMost(tr, limits.file(rel)); err != nil {
			return "", nil, fmt.Errorf("the template's %s: %w", rel, err)
		}
	}
}

// atMost reads r, and fails once it has read more than left bytes.
type atMost struct {
	r    io.Reader
	left int64
}

func (a *atMost) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	a.left -= int64(n)
	if a.left < 0 {
		return n, errTooBig
	}
	return n, err
}

var errTooBig = errors.New("it is over its size limit")

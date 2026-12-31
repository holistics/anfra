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
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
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

// OfficialRepo is the templates repo anfra's own templates are released from.
const OfficialRepo = "holistics/anfra-templates"

// Official reports whether r is a release of the official templates repo. A
// commit isn't, even of that repo: GitHub serves a fork's commits under its
// parent's name too.
func (r Ref) Official() bool {
	owner, repo := r.repo()
	return strings.EqualFold(owner+"/"+repo, OfficialRepo) && r.Commit == ""
}

// repo is the owner and the repo of r's ID.
func (r Ref) repo() (owner, repo string) {
	owner, rest, _ := strings.Cut(r.ID, "/")
	repo, _, _ = strings.Cut(rest, "/")
	return owner, repo
}

var (
	ownerRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	repoRe    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	segmentRe = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)
	versionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$`)
	gitRefRe  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]{0,254}$`)
	shortRe   = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	commitRe  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// filesHashRe is a Template.FilesHash: h1: and a SHA-256 in base64.
	filesHashRe = regexp.MustCompile(`^h1:[A-Za-z0-9+/]{43}=$`)
)

// check refuses r when a part of it isn't what GitHub would name, so none can
// reach another path in a URL.
func (r Ref) check() error {
	owner, repo := r.repo()
	segments := strings.Split(r.ID, "/")
	switch {
	case len(segments) < 3:
		return fmt.Errorf("%q isn't a template: write owner/repo/path, the template's folder in its templates repo", r.ID)
	case !ownerRe.MatchString(owner) || !repoRe.MatchString(repo) || repo == "." || repo == "..":
		return fmt.Errorf("%q isn't a template: write owner/repo/path, as GitHub names them", r.ID)
	case slices.ContainsFunc(segments[2:], func(s string) bool { return !segmentRe.MatchString(s) }):
		return fmt.Errorf("%q isn't a template: its path's names have letters, digits and ._- and don't start with a dot", r.ID)
	case r.Version != "" && !versionRe.MatchString(r.Version):
		return fmt.Errorf("%q isn't a version", r.Version)
	case r.Commit != "" && (!gitRefRe.MatchString(r.Commit) || strings.Contains(r.Commit, "..") || strings.Contains(r.Commit, "//") || strings.HasSuffix(r.Commit, "/")):
		return fmt.Errorf("%q isn't a commit or a branch", r.Commit)
	}
	return nil
}

// ParseRef reads a reference as a user writes it: <id> for the latest
// release, <id>@<version> for a released version, <id>#<ref> for a commit or
// branch. An ID is owner/repo/path: a template is a folder in a templates
// repo, never the repo itself.
func ParseRef(s string) (Ref, error) {
	var r Ref
	id, commit, byCommit := strings.Cut(s, "#")
	id, version, byVersion := strings.Cut(id, "@")
	r.ID, r.Version, r.Commit = id, version, commit
	parts := strings.Split(id, "/")
	switch {
	case len(parts) < 3 || slices.Contains(parts, ""):
		return Ref{}, fmt.Errorf("%q isn't a template: write owner/repo/path, with @<version> or #<commit> after it if you want one", s)
	case byVersion && version == "", byCommit && commit == "":
		return Ref{}, fmt.Errorf("%q names no version after its @ or # sign", s)
	case byVersion && byCommit:
		return Ref{}, fmt.Errorf("%q names both a version and a commit. Write one", s)
	}
	return r, r.check()
}

// Fetcher gets a template's files at a version or commit.
type Fetcher interface {
	Fetch(ctx context.Context, ref Ref) (Template, error)
}

// IndexFetcher fetches templates as their repo's index.json lists them: a
// release is a GitHub Release asset of the same repo, whose files' hash the
// index gives, and a commit is its repo's archive on GitHub. The index is
// read from the repo, public, on GitHub: at its default branch, at an older
// release's tag, or at the commit fetched. It calls no GitHub API, reads only over HTTPS from GitHub's
// hosts, and gives up on an answer over its size limit or one that stalls.
type IndexFetcher struct {
	// CacheDir is where each index is kept between fetches. A fetch of a
	// template's latest release fetches its index each time; a version's
	// reuses a copy under a day old that lists it. When a fetch fails the
	// cached copy is used without complaint. Empty: the index is fetched each
	// time.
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
	// Client is the HTTP client: http.DefaultClient when nil. Its redirects
	// are checked by the fetcher.
	Client *http.Client
	// Now is the time the cache's age is counted to: time.Now when nil.
	Now func() time.Time
}

// GitHub's hosts: for repos' files, their archives, and release assets.
const (
	rawHost     = "https://raw.githubusercontent.com"
	archiveHost = "https://codeload.github.com"
	releaseHost = "https://github.com"
)

// assetHosts are where GitHub redirects a release asset's download.
var assetHosts = []string{"objects.githubusercontent.com", "release-assets.githubusercontent.com", "github-releases.githubusercontent.com"}

// Fetch gets ref's files, and what its repo's index says of them.
//
// A release's files must hash to what the index at the repo's default branch
// gives for that version (Template.FilesHash). The entry of that index
// describes the latest release, and the index at an older release's tag
// describes that one.
//
// A commit's files come from its repo's archive. The index at the full commit
// the archive holds describes them only when they are its latest release's.
// Otherwise the template comes back with Described false.
func (f *IndexFetcher) Fetch(ctx context.Context, ref Ref) (Template, error) {
	if err := ref.check(); err != nil {
		return Template{}, err
	}
	if ref.Commit != "" {
		return f.fetchCommit(ctx, ref)
	}
	return f.fetchRelease(ctx, ref)
}

func (f *IndexFetcher) fetchRelease(ctx context.Context, ref Ref) (Template, error) {
	owner, repo := ref.repo()
	at := owner + "/" + repo
	// The latest release is read from a fresh index, and a version from the
	// cached one unless it predates that version.
	idx, reused, err := f.index(ctx, ref, "HEAD", at, ref.Version == "")
	if err != nil {
		return Template{}, err
	}
	rel, err := release(idx, ref, at)
	if err != nil && reused {
		if idx, _, err = f.index(ctx, ref, "HEAD", at, true); err != nil {
			return Template{}, err
		}
		rel, err = release(idx, ref, at)
	}
	if err != nil {
		return Template{}, err
	}
	url, err := f.releaseURL(rel.Tarball, owner, repo)
	if err != nil {
		return Template{}, fmt.Errorf("the index.json of %s gives %s@%s %w", at, ref.ID, rel.Version, err)
	}
	body, err := f.get(ctx, ref, url, limits.tarball)
	if err != nil {
		return Template{}, err
	}
	commit, files, err := untar(body, templatePath(ref.ID))
	if err != nil {
		return Template{}, fmt.Errorf("read %s: %w", url, err)
	}
	if len(files) == 0 {
		return Template{}, fmt.Errorf("%s holds no template %s", url, ref.ID)
	}
	t := Template{ID: ref.ID, Version: rel.Version, Commit: commit, Files: files}
	hash, err := t.FilesHash()
	if err != nil {
		return Template{}, fmt.Errorf("read %s: %w", url, err)
	}
	switch {
	case hash != rel.Hash:
		return Template{}, fmt.Errorf("the tarball %s doesn't hold the files the index.json of %s lists for %s@%s, so it wasn't used. Their hash is %s, and the index.json gives %s", url, at, ref.ID, rel.Version, hash, rel.Hash)
	case !commitRe.MatchString(commit):
		return Template{}, fmt.Errorf("the tarball %s names no full commit, so where %s@%s comes from can't be recorded and it wasn't used", url, ref.ID, rel.Version)
	}
	entry := idx.Templates[ref.ID]
	if !entry.describes(rel) {
		if entry, err = f.entryAtTag(ctx, ref, rel, at); err != nil {
			return Template{}, err
		}
	}
	t.Fields, t.Models, t.Described = entry.Fields, entry.Models, true
	return t, nil
}

// entryAtTag is ref's entry in the index.json at rel's tag, which describes
// rel: the release flow commits it with the release. It refuses an index
// that describes another release.
func (f *IndexFetcher) entryAtTag(ctx context.Context, ref Ref, rel Release, at string) (IndexEntry, error) {
	tag := templatePath(ref.ID) + "@" + rel.Version
	idx, _, err := f.index(ctx, ref, "refs/tags/"+tag, at+" at its tag "+tag, false)
	if errors.Is(err, errNoIndex) {
		return IndexEntry{}, fmt.Errorf("%s has no index.json at its tag %s, so nothing describes %s@%s and it wasn't used. A release that `anfra template release` makes has one", at, tag, ref.ID, rel.Version)
	}
	if err != nil {
		return IndexEntry{}, err
	}
	entry := idx.Templates[ref.ID]
	if !entry.describes(rel) {
		return IndexEntry{}, fmt.Errorf("the index.json of %s at its tag %s doesn't describe %s@%s, so it wasn't used. A release that `anfra template release` makes has one that does", at, tag, ref.ID, rel.Version)
	}
	return entry, nil
}

func (f *IndexFetcher) fetchCommit(ctx context.Context, ref Ref) (Template, error) {
	owner, repo := ref.repo()
	at := owner + "/" + repo + "#" + ref.Commit
	url := strings.TrimSuffix(cmp.Or(f.GitHubURL, archiveHost), "/") + "/" + owner + "/" + repo + "/tar.gz/" + escapeRef(ref.Commit)
	body, err := f.get(ctx, ref, url, limits.tarball)
	if err != nil {
		return Template{}, err
	}
	commit, files, err := untar(body, templatePath(ref.ID))
	if err != nil {
		return Template{}, fmt.Errorf("read %s: %w", url, err)
	}
	switch {
	case !commitRe.MatchString(commit):
		return Template{}, fmt.Errorf("the archive of %s names no full commit, so what it holds can't be told", at)
	case shortRe.MatchString(ref.Commit) && !strings.HasPrefix(commit, ref.Commit):
		return Template{}, fmt.Errorf("the archive of %s holds commit %s, not %s, so it wasn't used", at, commit, ref.Commit)
	}
	idx, _, err := f.index(ctx, ref, commit, at, false)
	if err != nil {
		return Template{}, err
	}
	if len(files) == 0 {
		return Template{}, fmt.Errorf("%s holds no template %s", url, ref.ID)
	}
	t := Template{ID: ref.ID, Commit: commit, Files: files}
	hash, err := t.FilesHash()
	if err != nil {
		return Template{}, fmt.Errorf("read %s: %w", url, err)
	}
	entry := idx.Templates[ref.ID]
	if entry.describes(Release{Version: entry.Latest, Hash: hash}) {
		t.Fields, t.Models, t.Described = entry.Fields, entry.Models, true
	}
	return t, nil
}

// release is the release of ref idx lists: the version ref names, or the
// latest. Its hash must be whole.
func release(idx Index, ref Ref, at string) (Release, error) {
	entry, listed := idx.Templates[ref.ID]
	if !listed {
		return Release{}, fmt.Errorf("the index.json of %s lists no template %s", at, ref.ID)
	}
	version := cmp.Or(ref.Version, entry.Latest)
	i := slices.IndexFunc(entry.Releases, func(r Release) bool { return r.Version == version })
	if i < 0 {
		return Release{}, fmt.Errorf("the index.json of %s lists no version %s of %s", at, version, ref.ID)
	}
	rel := entry.Releases[i]
	if !filesHashRe.MatchString(rel.Hash) {
		return Release{}, fmt.Errorf("the index.json of %s gives %s@%s no hash of its files, so its tarball can't be checked", at, ref.ID, version)
	}
	return rel, nil
}

// releaseURL is where tarball, a release asset the index lists, is downloaded
// from. It must be one of owner/repo's, on GitHub.
func (f *IndexFetcher) releaseURL(tarball, owner, repo string) (string, error) {
	u, err := url.Parse(tarball)
	prefix := "/" + owner + "/" + repo + "/releases/download/"
	if err != nil || u.Scheme+"://"+u.Host != releaseHost || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		path.Clean(u.Path) != u.Path || !hasPrefixFold(u.Path, prefix) {
		return "", fmt.Errorf("the tarball %q, which isn't an asset of a release of %s/%s on GitHub", tarball, owner, repo)
	}
	return strings.TrimSuffix(cmp.Or(f.ReleaseURL, releaseHost), "/") + u.Path, nil
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// escapeRef is a commit or branch as a URL's path writes it.
func escapeRef(ref string) string {
	segments := strings.Split(ref, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return strings.Join(segments, "/")
}

// templatePath is the template's folder within its repo.
func templatePath(id string) string {
	return strings.SplitN(id, "/", 3)[2]
}

// index is the index.json of ref's repo at gitRef, which at names as the user
// wrote it: the cached copy when it's under a day old and refresh is false,
// else a fresh one, else, when that fails, the cached copy however old. Each
// repo and ref has its own cached copy. reused is whether the cached copy was
// read without trying to fetch a fresh one.
func (f *IndexFetcher) index(ctx context.Context, ref Ref, gitRef, at string, refresh bool) (idx Index, reused bool, err error) {
	owner, repo := ref.repo()
	url := strings.TrimSuffix(cmp.Or(f.RawURL, rawHost), "/") + "/" + owner + "/" + repo + "/" + escapeRef(gitRef) + "/index.json"
	var cache string
	var cached []byte
	fresh := false
	if f.CacheDir != "" {
		key := sha256.Sum256([]byte(owner + "/" + repo + "/" + gitRef))
		cache = filepath.Join(f.CacheDir, "templates-index", hex.EncodeToString(key[:8])+".json")
		if info, err := os.Stat(cache); err == nil {
			now := time.Now
			if f.Now != nil {
				now = f.Now
			}
			fresh = !refresh && now().Sub(info.ModTime()) < 24*time.Hour
			cached, _ = os.ReadFile(cache) //nolint:gosec // G304: the cache's own file
		}
	}
	body := cached
	if !fresh && !f.Off {
		got, err := f.get(ctx, ref, url, limits.index)
		switch {
		case err == nil:
			body = got
			if cache != "" {
				_ = os.MkdirAll(filepath.Dir(cache), 0o755) //nolint:gosec // G301: a cache folder
				_ = os.WriteFile(cache, got, 0o644)         //nolint:gosec // G306: a public index
			}
		case cached == nil && errors.Is(err, errNotFound):
			return Index{}, false, fmt.Errorf("there is no index.json in %s: %w", at, errNoIndex)
		case cached == nil:
			return Index{}, false, fmt.Errorf("fetch the index.json of %s: %w", at, err)
		}
	}
	if body == nil {
		return Index{}, false, fmt.Errorf("fetching templates indexes is turned off, and there is no copy of the index.json of %s", at)
	}
	if err := jsonkit.Unmarshal(body, &idx); err != nil {
		return Index{}, false, fmt.Errorf("read the index.json of %s: %w", at, err)
	}
	return idx, fresh && !f.Off, nil
}

// errNoIndex is a repo with no index.json at the ref asked for.
var errNoIndex = errors.New("a templates repo must be public on GitHub, with the index.json `anfra template index` writes committed at its root")

// errNotFound is a GET answered 404: on GitHub, a missing file, or a repo
// that is missing or private.
var errNotFound = errors.New("not found")

// errStalled is a request that waited longer than limits.idle for a byte.
var errStalled = errors.New("the server stopped answering")

// get is what a GET of u answers, at most max bytes. u and each redirect must
// be one get may fetch for ref (allowed).
func (f *IndexFetcher) get(ctx context.Context, ref Ref, u string, max int64) ([]byte, error) {
	target, err := url.Parse(u)
	if err != nil {
		return nil, err
	}
	if err := f.allowed(target, ref); err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	ctx, cancel := context.WithTimeout(ctx, limits.request)
	defer cancel()
	ctx, stall := context.WithCancelCause(ctx)
	defer stall(nil)
	idle := time.AfterFunc(limits.idle, func() { stall(errStalled) })
	defer idle.Stop()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	client := http.Client{}
	if f.Client != nil {
		client = *f.Client
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > limits.redirects {
			return fmt.Errorf("over %d redirects", limits.redirects)
		}
		if err := f.allowed(req.URL, ref); err != nil {
			return fmt.Errorf("a redirect to %s: %w", req.URL.Redacted(), err)
		}
		return nil
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, cmp.Or(context.Cause(ctx), err))
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("GET %s: %w", u, errNotFound)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", u, res.Status)
	}
	body, err := io.ReadAll(&atMost{r: &resetting{r: res.Body, timer: idle}, left: max})
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, cmp.Or(context.Cause(ctx), err))
	}
	return body, nil
}

// allowed refuses u as a URL to fetch for ref, or a redirect to follow: it
// must be HTTPS, on GitHub's release asset hosts, or within ref's repo on the
// host of one of the fetcher's URLs.
func (f *IndexFetcher) allowed(u *url.URL, ref Ref) error {
	if u.Scheme != "https" || u.User != nil {
		return errors.New("only HTTPS is fetched")
	}
	if slices.Contains(assetHosts, u.Host) {
		return nil
	}
	owner, repo := ref.repo()
	for _, base := range []string{cmp.Or(f.RawURL, rawHost), cmp.Or(f.GitHubURL, archiveHost), cmp.Or(f.ReleaseURL, releaseHost)} {
		b, err := url.Parse(base)
		if err == nil && b.Host == u.Host && path.Clean(u.Path) == u.Path && hasPrefixFold(u.Path, strings.TrimSuffix(b.Path, "/")+"/"+owner+"/"+repo+"/") {
			return nil
		}
	}
	return fmt.Errorf("%s is outside %s/%s on GitHub", u.Host+u.Path, owner, repo)
}

// resetting reads r, and resets timer each time a byte comes.
type resetting struct {
	r     io.Reader
	timer *time.Timer
}

func (r *resetting) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.timer.Reset(limits.idle)
	}
	return n, err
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

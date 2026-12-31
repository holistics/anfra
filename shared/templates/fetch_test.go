package templates_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/holistics/anfra/shared/templates"
)

func TestParseRef(t *testing.T) {
	for in, want := range map[string]templates.Ref{
		"acme/anfra-templates/ecommerce":       {ID: "acme/anfra-templates/ecommerce"},
		"acme/anfra-templates/ecommerce@1.2.0": {ID: "acme/anfra-templates/ecommerce", Version: "1.2.0"},
		"acme/anfra-templates/cohorts#main":    {ID: "acme/anfra-templates/cohorts", Commit: "main"},
		"acme/anfra-templates/a/b#9f1c2e0":     {ID: "acme/anfra-templates/a/b", Commit: "9f1c2e0"},
	} {
		if got, err := templates.ParseRef(in); err != nil || got != want {
			t.Errorf("ParseRef(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "ecommerce", "acme/", "acme/x", "acme/x#main", "acme/x/", "acme/x/t@", "acme/x/t#", "acme/x/t@1.0#main"} {
		if _, err := templates.ParseRef(in); err == nil {
			t.Errorf("ParseRef(%q) is no error", in)
		}
	}
}

// tarball is a repo's archive as GitHub serves one: every file under one
// top folder, and the commit in a global header.
func tarball(t *testing.T, commit string, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	write := func(h *tar.Header, body string) {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	write(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": commit}, Format: tar.FormatPAX}, "")
	write(&tar.Header{Typeflag: tar.TypeDir, Name: "anfra-templates-1.2.0/", Mode: 0o755}, "")
	for _, p := range slices.Sorted(maps.Keys(files)) {
		write(&tar.Header{Typeflag: tar.TypeReg, Name: "anfra-templates-1.2.0/" + p, Mode: 0o644, Size: int64(len(files[p]))}, files[p])
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const (
	commit     = "3f2a9c1e5b7d4a6c8e0f1a2b3c4d5e6f7a8b9c0d"
	oldCommit  = "0ddc0ffee0ddc0ffee0ddc0ffee0ddc0ffee0dd0"
	wipCommit  = "1111111111111111111111111111111111111111"
	nextCommit = "2222222222222222222222222222222222222222"
)

// server stands in for GitHub, over TLS: each repo's index.json at HEAD, at
// the tag of ecommerce's older release and at the commits that have one, the
// release tarballs the indexes list, and the repos' archives. It counts the
// requests for each index.
type server struct {
	*httptest.Server
	indexHits map[string]int
	// tarball is the latest release's, and hash what the indexes give for it.
	tarball []byte
	hash    string
	old     []byte
	// index, when set, answers in place of the indexes.
	index func(w http.ResponseWriter, r *http.Request)
}

var templateFiles = map[string]string{
	"featured.json":                 "[]",
	"ecommerce/anfra-template.json": "{}",
	"ecommerce/apps/overview.html":  "<!doctype html>",
	"ecommerce/models/a.model.aml":  "Model a {}",
	"cohorts/apps/cohorts.html":     "<!doctype html>",
}

// oldFiles are the repo at ecommerce's release 1.1.0, and nextFiles at a
// commit after its latest release.
var (
	oldFiles = map[string]string{
		"ecommerce/anfra-template.json": "{}",
		"ecommerce/apps/overview.html":  "<!doctype html><!-- 1.1.0 -->",
	}
	nextFiles = map[string]string{
		"ecommerce/anfra-template.json": "{}",
		"ecommerce/apps/overview.html":  "<!doctype html><!-- next -->",
	}
)

// filesHash is the hash of the files of the template in dir of a repo.
func filesHash(t *testing.T, repo map[string]string, dir string) string {
	t.Helper()
	tpl := templates.Template{Files: map[string][]byte{}}
	for p, content := range repo {
		if rel, ok := strings.CutPrefix(p, dir+"/"); ok {
			tpl.Files[rel] = []byte(content)
		}
	}
	hash, err := tpl.FilesHash()
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

// releaseLine is a release as an index lists it, its tarball an asset of
// repo's release of that version.
func releaseLine(repo, version, hash string) string {
	return fmt.Sprintf(`{"version": %q, "hash": %q, "tarball": "https://github.com/%s/releases/download/%s/t.tar.gz"}`, version, hash, repo, version)
}

const (
	oldTag      = "ecommerce@1.1.0"
	oldTagIndex = "/acme/anfra-templates/refs/tags/" + oldTag + "/index.json"
)

// oldIndex is the index.json at the tag of ecommerce's release 1.1.0, which
// describes that release.
func oldIndex(t *testing.T) string {
	return fmt.Sprintf(`{"templates": {"acme/anfra-templates/ecommerce": {
		"latest": "1.1.0",
		"releases": [%s],
		"fields": {"orders": {"kind": "metric", "type": "number", "datasets": ["ecommerce"]}}
	}}}`, releaseLine("acme/anfra-templates", "1.1.0", filesHash(t, oldFiles, "ecommerce")))
}

func newServer(t *testing.T) *server {
	s := &server{indexHits: map[string]int{}, old: tarball(t, oldCommit, oldFiles)}
	s.setTarball(t, templateFiles)
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.index != nil && strings.HasSuffix(r.URL.Path, "/index.json") {
			s.index(w, r)
			return
		}
		switch r.URL.Path {
		case "/acme/anfra-templates/HEAD/index.json", "/acme/anfra-templates/" + commit + "/index.json", "/acme/anfra-templates/" + nextCommit + "/index.json":
			s.indexHits[r.URL.Path]++
			fmt.Fprintf(w, `{"templates": {"acme/anfra-templates/ecommerce": {
				"latest": "1.2.0",
				"releases": [%s, %s],
				"fields": {"revenue": {"kind": "metric", "type": "number", "datasets": ["ecommerce"]}}
			}}}`, releaseLine("acme/anfra-templates", "1.1.0", filesHash(t, oldFiles, "ecommerce")), releaseLine("acme/anfra-templates", "1.2.0", s.hash))
		case oldTagIndex:
			s.indexHits[r.URL.Path]++
			fmt.Fprint(w, oldIndex(t))
		case "/globex/cohorts/HEAD/index.json":
			s.indexHits[r.URL.Path]++
			fmt.Fprintf(w, `{"templates": {"globex/cohorts/cohorts": {
				"latest": "0.3.0",
				"releases": [%s],
				"fields": {"retention": {"kind": "metric", "type": "number", "datasets": ["cohorts"]}}
			}}}`, releaseLine("globex/cohorts", "0.3.0", filesHash(t, templateFiles, "cohorts")))
		case "/acme/anfra-templates/releases/download/1.1.0/t.tar.gz":
			_, _ = w.Write(s.old)
		case "/acme/anfra-templates/releases/download/1.2.0/t.tar.gz", "/globex/cohorts/releases/download/0.3.0/t.tar.gz", "/acme/anfra-templates/tar.gz/main":
			_, _ = w.Write(s.tarball)
		case "/acme/anfra-templates/tar.gz/wip":
			_, _ = w.Write(tarball(t, wipCommit, templateFiles))
		case "/acme/anfra-templates/tar.gz/next":
			_, _ = w.Write(tarball(t, nextCommit, nextFiles))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// setTarball makes repo the latest release of ecommerce: what its tarball
// holds, and what the indexes list.
func (s *server) setTarball(t *testing.T, repo map[string]string) {
	s.tarball = tarball(t, commit, repo)
	s.hash = filesHash(t, repo, "ecommerce")
}

func (s *server) fetcher(t *testing.T, cache string) *templates.IndexFetcher {
	return &templates.IndexFetcher{RawURL: s.URL, CacheDir: cache, GitHubURL: s.URL, ReleaseURL: s.URL, Client: s.Client()}
}

func TestFetchReadsTheTemplateReposOwnIndex(t *testing.T) {
	s := newServer(t)
	f := s.fetcher(t, t.TempDir())
	ecommerce, err := f.Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/ecommerce"})
	if err != nil {
		t.Fatal(err)
	}
	cohorts, err := f.Fetch(context.Background(), templates.Ref{ID: "globex/cohorts/cohorts"})
	if err != nil {
		t.Fatal(err)
	}
	if ecommerce.Version != "1.2.0" || cohorts.Version != "0.3.0" || cohorts.Commit != commit || cohorts.Fields["retention"].Kind != templates.Metric {
		t.Errorf("fetched ecommerce@%s and cohorts@%s (%s) %+v", ecommerce.Version, cohorts.Version, cohorts.Commit, cohorts.Fields)
	}
	if _, err := f.Fetch(context.Background(), templates.Ref{ID: "globex/cohorts/ecommerce"}); err == nil {
		t.Error("fetched from globex/cohorts a template only acme/anfra-templates' index lists")
	}
}

func TestFetchNamesTheRepoWithNoIndex(t *testing.T) {
	s := newServer(t)
	_, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/private/ecommerce"})
	if err == nil || !strings.Contains(err.Error(), "acme/private") || !strings.Contains(err.Error(), "public") || !strings.Contains(err.Error(), "anfra template index") {
		t.Errorf("Fetch() = %v, want an error naming acme/private, that it must be public and hold an index", err)
	}
}

func TestFetchGetsTheLatestReleaseFromTheIndex(t *testing.T) {
	s := newServer(t)
	tpl, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/ecommerce"})
	if err != nil {
		t.Fatal(err)
	}
	if tpl.ID != "acme/anfra-templates/ecommerce" || tpl.Version != "1.2.0" || tpl.Commit != commit {
		t.Errorf("fetched %s@%s (%s)", tpl.ID, tpl.Version, tpl.Commit)
	}
	if got := slices.Sorted(maps.Keys(tpl.Files)); !slices.Equal(got, []string{"anfra-template.json", "apps/overview.html", "models/a.model.aml"}) {
		t.Errorf("files = %v", got)
	}
	if f := tpl.Fields["revenue"]; f.Kind != templates.Metric || f.Type != "number" || !slices.Equal(f.Datasets, []string{"ecommerce"}) {
		t.Errorf("fields = %+v", tpl.Fields)
	}

	old, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/ecommerce", Version: "1.1.0"})
	if err != nil || old.Version != "1.1.0" || old.Commit != oldCommit {
		t.Errorf("fetched @1.1.0 as %s (%s): %v", old.Version, old.Commit, err)
	}
	if !tpl.Described || !old.Described {
		t.Errorf("a release came undescribed: 1.2.0 %v, 1.1.0 %v", tpl.Described, old.Described)
	}
	if _, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/ecommerce", Version: "9.0.0"}); err == nil {
		t.Error("fetched a version the index doesn't list")
	}
	if _, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/nope"}); err == nil {
		t.Error("fetched a template the index doesn't list")
	}
}

func TestFetchDescribesAnOlderReleaseByTheIndexAtItsTag(t *testing.T) {
	s := newServer(t)
	old, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/ecommerce", Version: "1.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(old.Fields)); !slices.Equal(got, []string{"orders"}) {
		t.Errorf("1.1.0's fields = %v, want its own, orders, and not revenue, the latest release's", got)
	}
	if string(old.Files["apps/overview.html"]) != oldFiles["ecommerce/apps/overview.html"] {
		t.Errorf("1.1.0's app = %q", old.Files["apps/overview.html"])
	}
	if s.indexHits[oldTagIndex] != 1 {
		t.Errorf("the index at the tag %s was read %d times, want once", oldTag, s.indexHits[oldTagIndex])
	}

	latest, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/ecommerce", Version: "1.2.0"})
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(latest.Fields)); !slices.Equal(got, []string{"revenue"}) || s.indexHits[oldTagIndex] != 1 {
		t.Errorf("the latest release's fields = %v, with %d more reads of an index at a tag", got, s.indexHits[oldTagIndex]-1)
	}
}

func TestFetchReusesTheIndexWithinADay(t *testing.T) {
	const head = "/acme/anfra-templates/HEAD/index.json"
	s := newServer(t)
	cache := t.TempDir()
	ref := templates.Ref{ID: "acme/anfra-templates/ecommerce", Version: "1.2.0"}
	for range 2 {
		if _, err := s.fetcher(t, cache).Fetch(context.Background(), ref); err != nil {
			t.Fatal(err)
		}
	}
	if s.indexHits[head] != 1 {
		t.Errorf("the index was fetched %d times in a day", s.indexHits[head])
	}

	tomorrow := s.fetcher(t, cache)
	tomorrow.Now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if _, err := tomorrow.Fetch(context.Background(), ref); err != nil {
		t.Fatal(err)
	}
	if s.indexHits[head] != 2 {
		t.Errorf("a day-old index was reused: fetched %d times", s.indexHits[head])
	}

	down := httptest.NewTLSServer(http.NotFoundHandler())
	down.Close()
	for _, ref := range []templates.Ref{ref, {ID: ref.ID}} {
		offline := &templates.IndexFetcher{RawURL: down.URL, CacheDir: cache, GitHubURL: s.URL, ReleaseURL: s.URL, Client: s.Client(),
			Now: func() time.Time { return time.Now().Add(72 * time.Hour) }}
		if _, err := offline.Fetch(context.Background(), ref); err != nil {
			t.Errorf("offline with a stale index, %+v: %v", ref, err)
		}
	}
	off := s.fetcher(t, cache)
	off.Off = true
	off.Now = func() time.Time { return time.Now().Add(72 * time.Hour) }
	if _, err := off.Fetch(context.Background(), ref); err != nil || s.indexHits[head] != 2 {
		t.Errorf("turned off, the index was fetched (%d) or the cache unused: %v", s.indexHits[head], err)
	}
	cold := s.fetcher(t, t.TempDir())
	cold.Off = true
	if _, err := cold.Fetch(context.Background(), ref); err == nil {
		t.Error("turned off with no cached index, Fetch found the template")
	}
}

func TestFetchFindsAReleaseMadeSinceTheIndexWasCached(t *testing.T) {
	s := newServer(t)
	releases := []string{releaseLine("acme/anfra-templates", "1.1.0", filesHash(t, oldFiles, "ecommerce"))}
	hits := 0
	s.index = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == oldTagIndex {
			fmt.Fprint(w, oldIndex(t))
			return
		}
		hits++
		fmt.Fprintf(w, `{"templates": {"acme/anfra-templates/ecommerce": {"latest": %q, "releases": [%s], "fields": {}}}}`,
			[]string{"1.1.0", "1.2.0"}[len(releases)-1], strings.Join(releases, ","))
	}
	cache := t.TempDir()
	ref := templates.Ref{ID: "acme/anfra-templates/ecommerce"}
	if tpl, err := s.fetcher(t, cache).Fetch(context.Background(), ref); err != nil || tpl.Version != "1.1.0" {
		t.Fatalf("fetched %q: %v", tpl.Version, err)
	}

	releases = append(releases, releaseLine("acme/anfra-templates", "1.2.0", s.hash))
	for _, ref := range []templates.Ref{{ID: ref.ID, Version: "1.2.0"}, ref} {
		before := hits
		tpl, err := s.fetcher(t, cache).Fetch(context.Background(), ref)
		if err != nil || tpl.Version != "1.2.0" {
			t.Errorf("Fetch(%+v) = %q, %v; want 1.2.0, released since the index was cached", ref, tpl.Version, err)
		}
		if hits != before+1 {
			t.Errorf("Fetch(%+v) fetched the index %d times, want once", ref, hits-before)
		}
	}
	before := hits
	if _, err := s.fetcher(t, cache).Fetch(context.Background(), templates.Ref{ID: ref.ID, Version: "1.1.0"}); err != nil || hits != before {
		t.Errorf("a version the cached index lists fetched it %d times: %v", hits-before, err)
	}
}

func TestFetchCachesEachReposIndexApart(t *testing.T) {
	s := newServer(t)
	cache := t.TempDir()
	refs := []templates.Ref{{ID: "acme/anfra-templates/ecommerce"}, {ID: "globex/cohorts/cohorts"}, {ID: "acme/anfra-templates/ecommerce", Commit: "main"}}
	for _, ref := range refs {
		if _, err := s.fetcher(t, cache).Fetch(context.Background(), ref); err != nil {
			t.Fatal(err)
		}
	}
	off := s.fetcher(t, cache)
	off.Off = true
	for _, ref := range refs {
		if _, err := off.Fetch(context.Background(), ref); err != nil {
			t.Errorf("turned off, %+v isn't read from its own cached index: %v", ref, err)
		}
	}
	for p, hits := range s.indexHits {
		if hits != 1 {
			t.Errorf("%s was fetched %d times", p, hits)
		}
	}
}

func TestFetchByRefReadsTheIndexAtThatRef(t *testing.T) {
	s := newServer(t)
	tpl, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/ecommerce", Commit: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Version != "" || tpl.Commit != commit || len(tpl.Files) != 3 || !tpl.Described || tpl.Fields["revenue"].Kind != templates.Metric {
		t.Errorf("fetched %+v", tpl)
	}
	if s.indexHits["/acme/anfra-templates/"+commit+"/index.json"] != 1 || s.indexHits["/acme/anfra-templates/HEAD/index.json"] != 0 {
		t.Errorf("read the indexes %v, want the one at main's commit alone", s.indexHits)
	}

	_, err = s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/ecommerce", Commit: "wip"})
	if err == nil || !strings.Contains(err.Error(), "acme/anfra-templates#wip") || !strings.Contains(err.Error(), "anfra template index") {
		t.Errorf("Fetch(#wip) = %v, want an error naming acme/anfra-templates#wip and anfra template index", err)
	}
}

func TestFetchRefusesATemplateAtItsReposRoot(t *testing.T) {
	s := newServer(t)
	s.setTarball(t, map[string]string{"anfra-template.json": "{}", "apps/overview.html": "<!doctype html>"})
	for _, ref := range []templates.Ref{{ID: "acme/anfra-templates"}, {ID: "acme/anfra-templates", Commit: "main"}} {
		if tpl, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), ref); err == nil || !strings.Contains(err.Error(), "owner/repo/path") {
			t.Errorf("Fetch(%+v) = %v, %v; want an error asking for owner/repo/path", ref, slices.Sorted(maps.Keys(tpl.Files)), err)
		}
	}
}

func TestFetchReadsATemplateAndItsPreviewFromItsFolderAlone(t *testing.T) {
	s := newServer(t)
	s.setTarball(t, map[string]string{
		"index.json":                    "{}",
		"README.md":                     "# templates",
		".github/workflows/x.yml":       "on: push",
		"cohorts/anfra-template.json":   "{}",
		"ecommerce/anfra-template.json": "{}",
		"ecommerce/preview.png":         "png",
		"ecommerce/apps/overview.html":  "<!doctype html>",
	})
	tpl, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/ecommerce"})
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(tpl.Files)); !slices.Equal(got, []string{"anfra-template.json", "apps/overview.html", "preview.png"}) {
		t.Errorf("files = %v", got)
	}
}

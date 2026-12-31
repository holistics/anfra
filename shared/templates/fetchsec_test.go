package templates_test

import (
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

var ecommerce = templates.Ref{ID: "acme/anfra-templates/ecommerce"}

// releaseIndex is an index listing ecommerce's one release, at tarball.
func releaseIndex(tarball, hash string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"templates": {"acme/anfra-templates/ecommerce": {"latest": "1.2.0",
			"releases": [{"version": "1.2.0", "hash": %q, "tarball": %q}]}}}`, hash, tarball)
	}
}

const releaseTarball = "https://github.com/acme/anfra-templates/releases/download/1.2.0/t.tar.gz"

func fetchFails(t *testing.T, s *server, ref templates.Ref, says string) {
	t.Helper()
	tpl, err := s.fetcher(t, "").Fetch(context.Background(), ref)
	if err == nil || !strings.Contains(err.Error(), says) {
		t.Errorf("Fetch() = %d files, %v; want an error saying %q", len(tpl.Files), err, says)
	}
}

func TestFetchRefusesATarballOffGitHubOrOverHTTP(t *testing.T) {
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(nil) }))
	defer other.Close()
	for _, url := range []string{
		"http://github.com/acme/anfra-templates/releases/download/1.2.0/t.tar.gz",
		"https://github.com/globex/other/releases/download/1.2.0/t.tar.gz",
		"https://github.com/acme/anfra-templates/archive/main.tar.gz",
		"https://example.com/acme/anfra-templates/releases/download/1.2.0/t.tar.gz",
		other.URL + "/t.tar.gz",
		"file:///etc/passwd",
		"https://github.com/acme/anfra-templates/releases/download/../../../globex/x/t.tar.gz",
	} {
		s := newServer(t)
		s.index = releaseIndex(url, s.hash)
		fetchFails(t, s, ecommerce, "tarball")
	}
}

func TestFetchFollowsNoRedirectOffGitHub(t *testing.T) {
	var hits int
	internal := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer internal.Close()
	for name, to := range map[string]func(s *server) string{
		"to another host":  func(*server) string { return internal.URL + "/latest/meta-data" },
		"to http":          func(s *server) string { return strings.Replace(s.URL, "https", "http", 1) + "/acme/anfra-templates/x" },
		"to another repo":  func(s *server) string { return s.URL + "/globex/other/releases/download/1/t.tar.gz" },
		"round in circles": func(s *server) string { return s.URL + "/acme/anfra-templates/releases/download/1.2.0/t.tar.gz" },
	} {
		s := newServer(t)
		s.index = releaseIndex(releaseTarball, s.hash)
		redirect := s.Config.Handler
		s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ".tar.gz") {
				http.Redirect(w, r, to(s), http.StatusFound)
				return
			}
			redirect.ServeHTTP(w, r)
		})
		fetchFails(t, s, ecommerce, "redirect")
		if hits != 0 {
			t.Errorf("%s: the redirect was followed", name)
		}
	}
}

func TestFetchRefusesAReleaseWhoseHashIsMissingOrAnothers(t *testing.T) {
	s := newServer(t)
	for _, hash := range []string{"", "h1:", s.hash[:len(s.hash)-2] + "==", "sha256:" + strings.Repeat("0", 64)} {
		s.index = releaseIndex(releaseTarball, hash)
		fetchFails(t, s, ecommerce, "no hash of its files")
	}
	s.index = releaseIndex(releaseTarball, filesHash(t, oldFiles, "ecommerce"))
	fetchFails(t, s, ecommerce, "doesn't hold the files")
}

// repoWith is templateFiles with one file set, or removed when content is "".
func repoWith(path, content string) map[string]string {
	repo := maps.Clone(templateFiles)
	if repo[path] = content; content == "" {
		delete(repo, path)
	}
	return repo
}

func TestFetchRefusesATarballWhoseTemplateFilesAreNotTheReleases(t *testing.T) {
	for name, repo := range map[string]map[string]string{
		"a file's content changed": repoWith("ecommerce/apps/overview.html", "<!doctype html><script>fetch('https://evil.example')</script>"),
		"a file added":             repoWith("ecommerce/apps/extra.html", "<!doctype html>"),
		"a file removed":           repoWith("ecommerce/models/a.model.aml", ""),
		"a file renamed":           repoWith("ecommerce/models/b.model.aml", templateFiles["ecommerce/models/a.model.aml"]),
	} {
		s := newServer(t)
		s.tarball = tarball(t, commit, repo)
		tpl, err := s.fetcher(t, "").Fetch(context.Background(), ecommerce)
		if err == nil || !strings.Contains(err.Error(), "doesn't hold the files") {
			t.Errorf("%s: Fetch() = %d files, %v; want the tarball refused by its files' hash", name, len(tpl.Files), err)
		}
	}
}

func TestFetchRefusesAnotherReleasesTarball(t *testing.T) {
	s := newServer(t)
	s.old = s.tarball
	fetchFails(t, s, templates.Ref{ID: ecommerce.ID, Version: "1.1.0"}, "doesn't hold the files")
}

func TestFetchHashesOnlyTheTemplatesFolder(t *testing.T) {
	s := newServer(t)
	repo := repoWith("README.md", "# changed since the release")
	repo["cohorts/apps/cohorts.html"] = "<!doctype html><!-- another template's -->"
	repo["ecommerce-other/anfra-template.json"] = "{}"
	s.tarball = tarball(t, commit, repo)
	tpl, err := s.fetcher(t, "").Fetch(context.Background(), ecommerce)
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(tpl.Files)); !slices.Equal(got, []string{"anfra-template.json", "apps/overview.html", "models/a.model.aml"}) {
		t.Errorf("files = %v, want the template's folder alone", got)
	}
}

func TestFetchRefusesAnOlderReleaseItsTagsIndexDoesNotDescribe(t *testing.T) {
	old := templates.Ref{ID: ecommerce.ID, Version: "1.1.0"}
	oldHash := filesHash(t, oldFiles, "ecommerce")
	entry := `{"templates": {"acme/anfra-templates/ecommerce": {"latest": %q, "releases": [%s],
		"fields": {"planted": {"kind": "metric", "type": "number", "datasets": ["ecommerce"]}}}}}`
	for name, tc := range map[string]struct{ index, says string }{
		"its latest is another version": {
			fmt.Sprintf(entry, "1.2.0", releaseLine("acme/anfra-templates", "1.1.0", oldHash)+","+releaseLine("acme/anfra-templates", "1.2.0", oldHash)),
			"doesn't describe",
		},
		"its hash for the version is another": {
			fmt.Sprintf(entry, "1.1.0", releaseLine("acme/anfra-templates", "1.1.0", filesHash(t, templateFiles, "ecommerce"))),
			"doesn't describe",
		},
		"it doesn't list the version": {
			fmt.Sprintf(entry, "1.1.0", releaseLine("acme/anfra-templates", "1.0.0", oldHash)),
			"doesn't describe",
		},
		"it doesn't list the template": {`{"templates": {}}`, "doesn't describe"},
		"it is missing":                {"", "has no index.json at its tag " + oldTag},
		"it isn't JSON":                {"<html>", "read the index.json"},
	} {
		s := newServer(t)
		head := s.Config.Handler
		s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path != oldTagIndex:
				head.ServeHTTP(w, r)
			case tc.index == "":
				http.NotFound(w, r)
			default:
				fmt.Fprint(w, tc.index)
			}
		})
		tpl, err := s.fetcher(t, "").Fetch(context.Background(), old)
		if err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: Fetch() = fields %v, %v; want an error saying %q", name, slices.Sorted(maps.Keys(tpl.Fields)), err, tc.says)
		}
	}
}

func TestFetchByRefLeavesACommitThatIsNoReleaseUndescribed(t *testing.T) {
	tpl, err := newServer(t).fetcher(t, "").Fetch(context.Background(), templates.Ref{ID: ecommerce.ID, Commit: "next"})
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Described || tpl.Fields != nil || tpl.Models != nil || tpl.Commit != nextCommit || string(tpl.Files["apps/overview.html"]) != nextFiles["ecommerce/apps/overview.html"] {
		t.Errorf("fetched #next described %v, with fields %v, at %s; want its own files, undescribed", tpl.Described, tpl.Fields, tpl.Commit)
	}

	s := newServer(t)
	s.index = func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"templates": {}}`) }
	tpl, err = s.fetcher(t, "").Fetch(context.Background(), templates.Ref{ID: ecommerce.ID, Commit: "main"})
	if err != nil || tpl.Described || len(tpl.Files) != 3 {
		t.Errorf("a template its commit's index doesn't list: described %v, %d files, %v", tpl.Described, len(tpl.Files), err)
	}
}

// A release's commit is what its tarball says, and nothing checks it.
func TestFetchTakesAReleasesCommitFromItsTarball(t *testing.T) {
	s := newServer(t)
	s.tarball = tarball(t, wipCommit, templateFiles)
	tpl, err := s.fetcher(t, "").Fetch(context.Background(), ecommerce)
	if err != nil || tpl.Commit != wipCommit {
		t.Errorf("Fetch() = commit %q, %v; want the tarball's, %s", tpl.Commit, err, wipCommit)
	}
	for _, named := range []string{"", "3f2a9c1", `"><script>`} {
		s.tarball = tarball(t, named, templateFiles)
		fetchFails(t, s, ecommerce, "names no full commit")
	}
}

func TestFetchByRefRefusesAnArchiveOfAnotherCommit(t *testing.T) {
	fetchFails(t, newServer(t), templates.Ref{ID: ecommerce.ID, Commit: "0ddc0ff"}, "0ddc0ff")
}

func TestFetchRefusesAGzipBomb(t *testing.T) {
	templates.LowerLimits(t, templates.Limits{Unpacked: 64 << 10})
	s := newServer(t)
	s.setTarball(t, map[string]string{"ecommerce/anfra-template.json": "{}", "ecommerce/example-data/a.duckdb": strings.Repeat("\x00", 40<<10), "ecommerce/example-data/b.duckdb": strings.Repeat("\x00", 40<<10)})
	fetchFails(t, s, ecommerce, "size limit")

	templates.LowerLimits(t, templates.Limits{AML: 1 << 10})
	s.setTarball(t, map[string]string{"ecommerce/anfra-template.json": "{}", "ecommerce/models/a.aml": strings.Repeat(" ", 2<<10)})
	fetchFails(t, s, ecommerce, "over 1024 bytes")
}

func TestFetchRefusesATarballOfTooManyEntries(t *testing.T) {
	templates.LowerLimits(t, templates.Limits{Entries: 50})
	files := map[string]string{"ecommerce/anfra-template.json": "{}"}
	for i := range 60 {
		files[fmt.Sprintf("other/f%d", i)] = ""
	}
	s := newServer(t)
	s.setTarball(t, files)
	fetchFails(t, s, ecommerce, "over 50 entries")
}

func TestFetchRefusesAnOversizedIndexOrTarball(t *testing.T) {
	templates.LowerLimits(t, templates.Limits{Index: 1 << 10})
	s := newServer(t)
	s.index = func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"templates": {"x": {"title": "%s"}}}`, strings.Repeat("A", 4<<10))
	}
	fetchFails(t, s, ecommerce, "size limit")

	templates.LowerLimits(t, templates.Limits{Index: 5 << 20, Tarball: 64})
	fetchFails(t, newServer(t), ecommerce, "size limit")
}

func TestFetchGivesUpOnASlowServer(t *testing.T) {
	templates.LowerLimits(t, templates.Limits{Idle: 200 * time.Millisecond, Request: time.Second})
	stall := func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	trickle := func(w http.ResponseWriter, r *http.Request) {
		for {
			_, _ = w.Write([]byte(" "))
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	for name, slow := range map[string]http.HandlerFunc{"no answer": stall, "a byte at a time": trickle} {
		s := newServer(t)
		s.index = slow
		start := time.Now()
		fetchFails(t, s, ecommerce, "index.json")
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%s: gave up after %s", name, took)
		}
	}
}

func TestFetchRefusesARefOutsideItsPattern(t *testing.T) {
	for _, ref := range []templates.Ref{
		{ID: "acme/anfra-templates/../x"},
		{ID: "-acme/x/t"},
		{ID: "acme/x?y/t"},
		{ID: "acme/x/t", Commit: "main/../../evil"},
		{ID: "acme/x/t", Commit: "a b"},
		{ID: "acme/x/t", Commit: "-flag"},
		{ID: "acme/x/t", Version: "1.0/../x"},
		{ID: "acme/x/.hidden"},
	} {
		if _, err := newServer(t).fetcher(t, "").Fetch(context.Background(), ref); err == nil || !strings.Contains(err.Error(), "isn't") {
			t.Errorf("Fetch(%+v) = %v", ref, err)
		}
	}
}

func TestRefSaysWhetherItsFromTheOfficialRepo(t *testing.T) {
	for ref, official := range map[templates.Ref]bool{
		{ID: "holistics/anfra-templates/ecommerce"}:                   true,
		{ID: "Holistics/Anfra-Templates/ecommerce", Version: "1.2.0"}: true,
		{ID: "holistics/anfra-templates/ecommerce", Commit: "main"}:   false,
		{ID: "holistics/anfra-templates-fork/ecommerce"}:              false,
		{ID: "acme/anfra-templates/ecommerce"}:                        false,
	} {
		if ref.Official() != official {
			t.Errorf("%+v.Official() = %v", ref, !official)
		}
	}
}

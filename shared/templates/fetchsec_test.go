package templates_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/holistics/anfra/shared/templates"
)

var ecommerce = templates.Ref{ID: "acme/anfra-templates/ecommerce"}

// releaseIndex is an index listing ecommerce's one release, at tarball.
func releaseIndex(tarball, sha256, commit string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"templates": {"acme/anfra-templates/ecommerce": {"latest": "1.2.0",
			"releases": [{"version": "1.2.0", "commit": %q, "tarball": %q, "sha256": %q}]}}}`, commit, tarball, sha256)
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
		s.index = releaseIndex(url, s.sha256, commit)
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
		s.index = releaseIndex(releaseTarball, s.sha256, commit)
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

func TestFetchRefusesAReleaseWithoutItsChecksumOrCommit(t *testing.T) {
	s := newServer(t)
	s.index = releaseIndex(releaseTarball, "", commit)
	fetchFails(t, s, ecommerce, "SHA-256")

	s.index = releaseIndex(releaseTarball, s.sha256, oldCommit)
	fetchFails(t, s, ecommerce, oldCommit)

	s.index = releaseIndex(releaseTarball, s.sha256, "3f2a9c1")
	fetchFails(t, s, ecommerce, "full commit")
}

func TestFetchByRefRefusesAnArchiveOfAnotherCommit(t *testing.T) {
	fetchFails(t, newServer(t), templates.Ref{ID: ecommerce.ID, Commit: "0ddc0ff"}, "0ddc0ff")
}

func TestFetchRefusesAGzipBomb(t *testing.T) {
	templates.LowerLimits(t, templates.Limits{Unpacked: 64 << 10})
	s := newServer(t)
	s.setTarball(t, map[string]string{"ecommerce/manifest.json": "{}", "ecommerce/example-data/a.duckdb": strings.Repeat("\x00", 40<<10), "ecommerce/example-data/b.duckdb": strings.Repeat("\x00", 40<<10)})
	fetchFails(t, s, ecommerce, "size limit")

	templates.LowerLimits(t, templates.Limits{AML: 1 << 10})
	s.setTarball(t, map[string]string{"ecommerce/manifest.json": "{}", "ecommerce/models/a.aml": strings.Repeat(" ", 2<<10)})
	fetchFails(t, s, ecommerce, "over 1024 bytes")
}

func TestFetchRefusesATarballOfTooManyEntries(t *testing.T) {
	templates.LowerLimits(t, templates.Limits{Entries: 50})
	files := map[string]string{"ecommerce/manifest.json": "{}"}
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

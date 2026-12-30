package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/cliui"
)

// changes is CHANGELOG.md as `pnpm bump` writes it.
const changes = `## [0.12.0](https://github.com/holistics/anfra/compare/v0.11.1...v0.12.0) (2026-10-21)

### ⚠ BREAKING CHANGES

* **sdk.host:** MountOptions.baseHref is removed and no <base> is
injected: a Data App is one self-contained file.

### Features

* **cli:** warn about Data App references a host cannot serve ([04e7f2b](https://github.com/holistics/anfra/commit/04e7f2baedeaa4ccfdee2bbd9eb15ff912122335))
* formalize background routines ([bcfecd4](https://github.com/holistics/anfra/commit/bcfecd4e1c3e6ba90bf12e6fd27c1cd317fbbca0))

## [0.11.1](https://github.com/holistics/anfra/compare/v0.11.0...v0.11.1) (2026-10-19)

### Bug Fixes

* a fix

## [0.11.0](https://github.com/holistics/anfra/compare/v0.10.2...v0.11.0) (2026-10-19)

## [0.10.2](https://github.com/holistics/anfra/compare/v0.10.1...v0.10.2) (2026-10-16)

## [0.10.0](https://github.com/holistics/anfra/compare/v0.9.1...v0.10.0) (2026-10-16)

## [0.8.0](https://github.com/holistics/anfra/compare/anfra-v0.7.1...anfra-v0.8.0) (2026-10-13)
`

// section0120 is the 0.12.0 section of changes, without its heading.
var section0120 = changes[strings.Index(changes, "\n")+1 : strings.Index(changes, "## [0.11.1]")]

func TestChangelog(t *testing.T) {
	want := []Line{
		{Heading: true, Text: "⚠ BREAKING CHANGES"},
		// A change that wraps onto a second line is one change.
		{Scope: "sdk.host", Text: "MountOptions.baseHref is removed and no <base> is injected: a Data App is one self-contained file."},
		{Heading: true, Text: "Features"},
		{Scope: "cli", Text: "warn about Data App references a host cannot serve"},
		{Text: "formalize background routines"},
	}
	if got := changelog(section0120); !slices.Equal(got, want) {
		t.Errorf("changelog:\n got  %+v\n want %+v", got, want)
	}

	// The issues a change closes are references, as its commit is: neither is shown.
	closes := "* **deps:** bump js-yaml ([e1e6687](https://github.com/holistics/anfra/commit/e1e6687)), closes [#23](https://github.com/holistics/anfra/issues/23) [#24](https://github.com/holistics/anfra/issues/24)\n" +
		"* design by default ([c5c7e6b](https://github.com/holistics/anfra/commit/c5c7e6b)), closes [holistics/anfra-skills#12](https://github.com/holistics/anfra-skills/issues/12)\n"
	wantClosed := []Line{{Scope: "deps", Text: "bump js-yaml"}, {Text: "design by default"}}
	if got := changelog(closes); !slices.Equal(got, wantClosed) {
		t.Errorf("changelog with closed issues:\n got  %+v\n want %+v", got, wantClosed)
	}
}

func TestRenderNotes(t *testing.T) {
	notes := []Notes{
		{Version: "0.12.0", URL: "https://example.com/v0.12.0", Changelog: changelog(section0120)},
		{Version: "0.11.1", URL: "https://example.com/v0.11.1"},
		{Version: "0.11.0", URL: "https://example.com/v0.11.0"},
	}
	var b strings.Builder
	RenderNotes(&b, notes, 2, cliui.TerminalStyles{}, 60)
	// Plain, for output a program reads; a long change wraps under its text.
	want := `
What's new in anfra 0.12.0
https://example.com/v0.12.0

  ⚠ BREAKING CHANGES
    • sdk.host: MountOptions.baseHref is removed and no
      <base> is injected: a Data App is one self-contained
      file.

  Features
    • cli: warn about Data App references a host cannot
      serve
    • formalize background routines

What's new in anfra 0.11.1
https://example.com/v0.11.1

And 1 earlier release: ` + ReleasesURL + "\n"
	if got := b.String(); got != want {
		t.Errorf("RenderNotes:\n%s\nwant:\n%s", got, want)
	}

	// The notes come from GitHub: escapes in them must not reach the terminal.
	b.Reset()
	hostile := []Notes{{Version: "0.12.0\033[2J", Changelog: []Line{{Scope: "cli\033]8;;x\a", Text: "a\033[31mchange"}}}}
	RenderNotes(&b, hostile, 3, cliui.TerminalStyles{}, 0)
	if strings.Contains(b.String(), "\033") {
		t.Errorf("RenderNotes(hostile) = %q, want escapes removed", b.String())
	}
}

func TestNotesBetween(t *testing.T) {
	versions := func(from, to string) []string {
		var out []string
		for _, n := range notesBetween(changes, from, to) {
			out = append(out, n.Version)
		}
		return out
	}

	// After from, up to and including to, newest first.
	if got, want := versions("0.10.0", "0.11.1"), []string{"0.11.1", "0.11.0", "0.10.2"}; !slices.Equal(got, want) {
		t.Errorf("0.10.0 -> 0.11.1: %q, want %q", got, want)
	}
	if got, want := versions("0.7.0", "0.10.0"), []string{"0.10.0", "0.8.0"}; !slices.Equal(got, want) {
		t.Errorf("0.7.0 -> 0.10.0: %q, want %q", got, want)
	}
	if got := versions("0.12.0", "0.12.0"); len(got) != 0 {
		t.Errorf("0.12.0 -> 0.12.0: %q, want none", got)
	}
	// From nothing: every release up to to, the history.
	if got, want := versions("", "0.11.0"), []string{"0.11.0", "0.10.2", "0.10.0", "0.8.0"}; !slices.Equal(got, want) {
		t.Errorf("history to 0.11.0: %q, want %q", got, want)
	}
	if n := notesBetween(changes, "", "0.12.0"); n[0].Date != "2026-10-21" || n[len(n)-1].Date != "2026-10-13" {
		t.Errorf("dates: %q and %q, want each heading's", n[0].Date, n[len(n)-1].Date)
	}

	// Releases before 0.8.0 were tagged anfra-v: their pages are under those tags.
	old := notesBetween(changes, "", "0.10.0")
	if got := old[len(old)-1]; got.Version != "0.8.0" || !strings.HasSuffix(got.URL, "/releases/tag/v0.8.0") {
		t.Errorf("0.8.0's page: %s", got.URL)
	}
	if got := tagOf("0.7.1"); got != "anfra-v0.7.1" {
		t.Errorf("0.7.1's tag: %s, want anfra-v0.7.1", got)
	}

	// Each release's section is its changelog, and its page is its tag's.
	n := notesBetween(changes, "0.11.1", "0.12.0")
	if len(n) != 1 || !slices.Equal(n[0].Changelog, changelog(section0120)) || n[0].URL != webBase+"/"+repoSlug+"/releases/tag/v0.12.0" {
		t.Errorf("0.11.1 -> 0.12.0: %+v", n)
	}
}

// ReleaseNotes reads the CHANGELOG.md that to's release uploaded, following
// GitHub's redirect to where the file is stored, not CHANGELOG.md at to's tag.
func TestReleaseNotesFromTheRelease(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/holistics/anfra/releases/download/v0.12.0/CHANGELOG.md":
			http.Redirect(w, r, srv.URL+"/stored/CHANGELOG.md", http.StatusFound)
		case "/stored/CHANGELOG.md":
			_, _ = w.Write([]byte(changes))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	setBases(t, srv.URL)

	n, err := ReleaseNotes(context.Background(), "0.11.0", "0.12.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(n) != 2 || n[0].Version != "0.12.0" || n[1].Version != "0.11.1" {
		t.Errorf("got %+v, want 0.12.0 and 0.11.1", n)
	}
}

// A release without an uploaded CHANGELOG.md, such as one made before
// releases uploaded it, fails, so the caller falls back to the releases' page.
func TestReleaseNotesWithoutTheFile(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	setBases(t, srv.URL)
	if _, err := ReleaseNotes(context.Background(), "0.11.0", "0.12.0"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("got %v, want GitHub's 404", err)
	}
}

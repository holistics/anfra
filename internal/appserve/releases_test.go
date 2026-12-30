package appserve

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/update"
	"github.com/holistics/anfra/shared/jsonkit"
)

func releasesOf(running string, n ...update.Notes) *Releases {
	return &Releases{
		Running: running,
		Latest:  func() string { return "" },
		Notes:   func(context.Context) ([]update.Notes, error) { return n, nil },
	}
}

func notesOf(versions ...string) []update.Notes {
	out := make([]update.Notes, 0, len(versions))
	for _, v := range versions {
		out = append(out, update.Notes{Version: v, URL: update.ReleaseURL(v)})
	}
	return out
}

func markRead(h http.Handler, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/appserve/releases/mark-read", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	return w
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var v T
	if err := jsonkit.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func recordRuns(t *testing.T, versions ...string) {
	t.Helper()
	for _, v := range versions {
		if err := update.RecordRun(context.Background(), v); err != nil {
			t.Fatal(err)
		}
	}
}

// Each change is sorted under its kind, by the changelog's heading above it; a scope stays apart.
func TestReleases(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	s := New(Options{RepoDir: t.TempDir(), Releases: releasesOf("0.24.0", update.Notes{
		Version: "0.24.0", Date: "2026-12-02", URL: "https://github.com/holistics/anfra/releases/tag/v0.24.0",
		Changelog: []update.Line{
			{Heading: true, Text: "⚠ BREAKING CHANGES"},
			{Text: "core.lineage's target.child is optional"},
			{Heading: true, Text: "Features"},
			{Scope: "engine", Text: "support `index` detail for `anfra show`"},
			{Heading: true, Text: "Performance Improvements"},
			{Text: "load the declaration as bytecode"},
			{Heading: true, Text: "Bug Fixes"},
			{Scope: "sdk", Text: "save a rendering from another realm"},
			{Heading: true, Text: "Security"},
			{Text: "bump a dependency"},
			{Heading: true, Text: "Build"},
			{Text: "pin node"},
		},
	}, update.Notes{Version: "0.23.1", URL: "https://example.com/v0.23.1"})})

	w := get(s, "/appserve/releases")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	want := `[{"version":"0.24.0","date":"2026-12-02","url":"https://github.com/holistics/anfra/releases/tag/v0.24.0","changes":[` +
		`{"kind":"breaking","text":"core.lineage's target.child is optional"},` +
		"{\"kind\":\"new\",\"scope\":\"engine\",\"text\":\"support `index` detail for `anfra show`\"}," +
		`{"kind":"improved","text":"load the declaration as bytecode"},` +
		`{"kind":"fixed","scope":"sdk","text":"save a rendering from another realm"},` +
		`{"kind":"security","text":"bump a dependency"},` +
		`{"kind":"other","text":"pin node"}],"new":false,"running":true},` +
		`{"version":"0.23.1","url":"https://example.com/v0.23.1","changes":[],"new":false,"running":false}]`
	if got := strings.TrimSpace(w.Body.String()); got != want {
		t.Errorf("releases =\n  %s\nwant\n  %s", got, want)
	}
}

// What the last update brought is new, read or not; the release running is the one a reader with
// nothing new is shown.
func TestReleasesFlags(t *testing.T) {
	cases := []struct {
		name               string
		runs               []string
		running            string
		notes              []string
		wantListed         []string
		wantNew            []string
		wantRunningRelease string
	}{
		{
			name: "updated", runs: []string{"0.21.0", "0.24.0"}, running: "0.24.0",
			notes:      []string{"0.24.0", "0.23.1", "0.22.0", "0.21.0", "0.20.0"},
			wantListed: []string{"0.24.0", "0.23.1", "0.22.0", "0.21.0", "0.20.0"}, wantNew: []string{"0.24.0", "0.23.1", "0.22.0"},
			wantRunningRelease: "0.24.0",
		},
		{
			name: "never updated", runs: []string{"0.24.0"}, running: "0.24.0",
			notes: []string{"0.24.0", "0.23.1"}, wantListed: []string{"0.24.0", "0.23.1"}, wantRunningRelease: "0.24.0",
		},
		{
			name: "a build from source, after the newest release it lists", runs: []string{"0.21.0", "0.23.1"}, running: "0.23.1+f4fb358",
			notes: []string{"0.24.0", "0.23.1", "0.22.0"}, wantListed: []string{"0.23.1", "0.22.0"}, wantRunningRelease: "0.23.1",
		},
		{
			name: "a release candidate", running: "0.24.0-rc.2",
			notes: []string{"0.24.0", "0.23.1"}, wantListed: []string{"0.23.1"}, wantRunningRelease: "0.23.1",
		},
		{
			name: "a build from source without its base", running: "0.0.0+source",
			notes: []string{"0.24.0", "0.23.1"}, wantListed: []string{"0.24.0", "0.23.1"}, wantRunningRelease: "0.24.0",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ANFRA_HOME", t.TempDir())
			recordRuns(t, c.runs...)
			s := New(Options{RepoDir: t.TempDir(), Releases: releasesOf(c.running, notesOf(c.notes...)...)})
			var listed, isNew, running []string
			for _, r := range decode[[]Release](t, get(s, "/appserve/releases")) {
				listed = append(listed, r.Version)
				if r.New {
					isNew = append(isNew, r.Version)
				}
				if r.Running {
					running = append(running, r.Version)
				}
			}
			if !slices.Equal(listed, c.wantListed) {
				t.Errorf("listed %q, want %q", listed, c.wantListed)
			}
			if !slices.Equal(isNew, c.wantNew) {
				t.Errorf("new %q, want %q", isNew, c.wantNew)
			}
			if !slices.Equal(running, []string{c.wantRunningRelease}) {
				t.Errorf("running %q, want only %s", running, c.wantRunningRelease)
			}
		})
	}
}

// GitHub out of reach is the server's failure to say, not an empty history.
func TestReleasesUnreachable(t *testing.T) {
	rs := releasesOf("0.24.0")
	rs.Notes = func(context.Context) ([]update.Notes, error) { return nil, errors.New("offline") }
	s := New(Options{RepoDir: t.TempDir(), Releases: rs})
	if w := get(s, "/appserve/releases"); w.Code < 500 {
		t.Errorf("status %d, want a server error", w.Code)
	}
}

// The status says what's new after an update until its notes are read through the running version,
// and names a newer release with its page and the changelog, without the notes.
func TestReleaseStatus(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	rs := releasesOf("0.24.0")
	rs.Notes = func(context.Context) ([]update.Notes, error) {
		return nil, errors.New("the status mustn't read the notes")
	}
	s := New(Options{RepoDir: t.TempDir(), Releases: rs})

	recordRuns(t, "0.24.0")
	if got, want := decode[ReleaseStatus](t, get(s, "/appserve/releases/status")), (ReleaseStatus{Running: "0.24.0", ChangelogURL: update.ReleasesURL}); got != want {
		t.Errorf("never updated: %+v, want %+v", got, want)
	}

	rs.Latest = func() string { return "0.26.0" }
	got := decode[ReleaseStatus](t, get(s, "/appserve/releases/status"))
	if got.Latest == nil || *got.Latest != (ReleaseLink{Version: "0.26.0", URL: update.ReleaseURL("0.26.0")}) {
		t.Errorf("behind: latest = %+v, want 0.26.0 and its page", got.Latest)
	}
	rs.Latest = func() string { return "" }

	t.Setenv("ANFRA_HOME", t.TempDir())
	recordRuns(t, "0.21.0", "0.24.0")
	got = decode[ReleaseStatus](t, get(s, "/appserve/releases/status"))
	if got.Updated == nil || *got.Updated != (VersionChange{From: "0.21.0", To: "0.24.0"}) {
		t.Fatalf("updated = %+v, want from 0.21.0 to 0.24.0", got.Updated)
	}

	if got := decode[ReleaseStatus](t, markRead(s, `{"version":"0.23.1"}`)); got.Updated == nil {
		t.Errorf("read through an older release: the update's notes are still unread")
	}
	if got := decode[ReleaseStatus](t, markRead(s, `{"version":"0.24.0"}`)); got.Updated != nil {
		t.Errorf("mark-read answered %+v, want the update read", got.Updated)
	}
	if got := decode[ReleaseStatus](t, get(s, "/appserve/releases/status")); got.Updated != nil {
		t.Errorf("read back %+v, want the update read", got.Updated)
	}

	for body, why := range map[string]string{`{"version":"0.25.0-rc.1"}`: "a prerelease", `{}`: "no version", `not json`: "not JSON"} {
		if w := markRead(s, body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", why, w.Code)
		}
	}
}

// A build from source was never updated to, whatever another anfra on this install ran before.
func TestReleaseStatusOfABuildFromSource(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	recordRuns(t, "0.21.0", "0.24.0")
	s := New(Options{RepoDir: t.TempDir(), Releases: releasesOf("0.24.0+f4fb358")})
	if got := decode[ReleaseStatus](t, get(s, "/appserve/releases/status")); got.Updated != nil {
		t.Errorf("updated = %+v, want none", got.Updated)
	}
}

// Without Releases, as for an embedder, there are no notes to answer.
func TestReleasesOff(t *testing.T) {
	s := New(Options{RepoDir: t.TempDir()})
	for _, path := range []string{"/appserve/releases", "/appserve/releases/status"} {
		if w := get(s, path); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, w.Code)
		}
	}
	if w := markRead(s, `{"version":"0.24.0"}`); w.Code != http.StatusNotFound {
		t.Errorf("mark-read: %d, want 404", w.Code)
	}
}

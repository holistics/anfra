package appserve

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/update"
	"github.com/holistics/anfra/shared/jsonkit"
)

func notesOf(n ...update.Notes) ReleaseNotes {
	return func(context.Context) ([]update.Notes, error) { return n, nil }
}

func markRead(h http.Handler, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/appserve/releases/reading", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	return w
}

// Each change is sorted under its kind, by the changelog's heading above it; a scope stays apart.
func TestReleases(t *testing.T) {
	s := New(Options{RepoDir: t.TempDir(), ReleaseNotes: notesOf(update.Notes{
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
		`{"kind":"other","text":"pin node"}]},` +
		`{"version":"0.23.1","url":"https://example.com/v0.23.1","changes":[]}]`
	if got := strings.TrimSpace(w.Body.String()); got != want {
		t.Errorf("releases =\n  %s\nwant\n  %s", got, want)
	}
}

// GitHub out of reach is the server's failure to say, not an empty history.
func TestReleasesUnreachable(t *testing.T) {
	s := New(Options{RepoDir: t.TempDir(), ReleaseNotes: func(context.Context) ([]update.Notes, error) {
		return nil, errors.New("offline")
	}})
	if w := get(s, "/appserve/releases"); w.Code < 500 {
		t.Errorf("status %d, want a server error", w.Code)
	}
}

// The reader's marks are kept for the install, and come back on the next read.
func TestReading(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	if err := update.RecordRun("0.21.0"); err != nil {
		t.Fatal(err)
	}
	if err := update.RecordRun("0.24.0"); err != nil {
		t.Fatal(err)
	}
	s := New(Options{RepoDir: t.TempDir(), ReleaseNotes: notesOf()})

	w := markRead(s, `{"read":["0.24.0"]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("mark: %d %s", w.Code, w.Body)
	}
	var got update.Reading
	if err := jsonkit.Unmarshal(get(s, "/appserve/releases/reading").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Previous != "0.21.0" || len(got.Read) != 1 || got.Read[0] != "0.24.0" {
		t.Errorf("reading = %+v, want previous 0.21.0 and 0.24.0 read", got)
	}

	if w := markRead(s, `{"read":["0.25.0-rc.1"]}`); w.Code != http.StatusBadRequest {
		t.Errorf("a prerelease: %d, want 400", w.Code)
	}
	if w := markRead(s, `not json`); w.Code != http.StatusBadRequest {
		t.Errorf("not JSON: %d, want 400", w.Code)
	}
}

// Without a source of notes, as for an embedder, there are no notes to answer.
func TestReleasesOff(t *testing.T) {
	s := New(Options{RepoDir: t.TempDir()})
	for _, path := range []string{"/appserve/releases", "/appserve/releases/reading"} {
		if w := get(s, path); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, w.Code)
		}
	}
	if w := markRead(s, `{"read":["0.24.0"]}`); w.Code != http.StatusNotFound {
		t.Errorf("mark: %d, want 404", w.Code)
	}
}

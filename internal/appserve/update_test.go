package appserve

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/httpkit"
	"github.com/holistics/anfra/shared/jsonkit"
)

type fakeUpdater struct {
	blocked   string
	fail      error
	started   chan struct{} // when set, closed as Update starts
	gate      chan struct{} // when set, Update waits on it
	installed string
	restarted bool
}

func (f *fakeUpdater) Blocked() string { return f.blocked }

func (f *fakeUpdater) Update(_ context.Context, version string, progress UpdateProgress) error {
	if f.started != nil {
		close(f.started)
	}
	if f.gate != nil {
		<-f.gate
	}
	if f.fail != nil {
		return f.fail
	}
	progress.Downloading(46, 100)
	progress.Downloading(100, 100)
	progress.Checking()
	f.installed = version
	return nil
}

func (f *fakeUpdater) Restart() { f.restarted = true }

// served are the codes anfra serve answers an update's failures with.
var served = httpkit.Codes{
	Imported: []apperr.Code{clierr.PreconditionFailed, clierr.Unavailable.Code()},
	Status:   map[apperr.Code]int{clierr.PreconditionFailed: http.StatusConflict, clierr.Unavailable.Code(): http.StatusBadGateway},
}

// askUpdate asks through the middleware serve wraps its pages in, which renders their errors.
func askUpdate(h http.Handler, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/appserve/update", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	httpkit.Wrap(h, httpkit.Config{Logger: slog.New(slog.DiscardHandler), Codes: served}).ServeHTTP(w, r)
	return w
}

// events reads a stream's events, each a data line.
func events(t *testing.T, stream string) []UpdateEvent {
	t.Helper()
	var out []UpdateEvent
	for _, line := range strings.Split(stream, "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var e UpdateEvent
		if err := jsonkit.Unmarshal([]byte(data), &e); err != nil {
			t.Fatalf("event %q: %v", data, err)
		}
		out = append(out, e)
	}
	return out
}

func phases(es []UpdateEvent) []UpdatePhase {
	var out []UpdatePhase
	for _, e := range es {
		out = append(out, e.Phase)
	}
	return out
}

// The page is told each step, the download's share as it arrives; the server restarts last.
func TestUpdateStreamsItsSteps(t *testing.T) {
	u := &fakeUpdater{}
	w := askUpdate(New(Options{RepoDir: t.TempDir(), Updater: u}), `{"version":"0.24.0"}`)
	if got := w.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("content type %q: %s", got, w.Body)
	}
	es := events(t, w.Body.String())
	want := []UpdatePhase{UpdateStarting, UpdateDownloading, UpdateDownloading, UpdateChecking, UpdateRestarting}
	if got := phases(es); !slices.Equal(got, want) {
		t.Errorf("phases %q, want %q", got, want)
	}
	if p := es[1].Progress; p == nil || *p != 0.46 {
		t.Errorf("progress %v, want 0.46", p)
	}
	if u.installed != "0.24.0" || !u.restarted {
		t.Errorf("installed %q, restarted %v", u.installed, u.restarted)
	}
}

// A failure ends the stream with why, as the server's errors say it, and no restart.
func TestUpdateFails(t *testing.T) {
	u := &fakeUpdater{fail: clierr.Unreachablef(clierr.GitHub, nil, "GitHub returned 503")}
	es := events(t, askUpdate(New(Options{RepoDir: t.TempDir(), Updater: u}), `{"version":"0.24.0"}`).Body.String())
	last := es[len(es)-1]
	if last.Phase != UpdateFailed || last.Error == nil || last.Error.Code != "unavailable" || !strings.Contains(last.Error.Message, "GitHub returned 503") {
		t.Errorf("last event %+v, want the failure", last)
	}
	if u.restarted {
		t.Error("restarted after a failure")
	}
}

func TestUpdateRefused(t *testing.T) {
	blocked := New(Options{RepoDir: t.TempDir(), Updater: &fakeUpdater{blocked: "anfra serve listens beyond this machine."}})
	if w := askUpdate(blocked, `{"version":"0.24.0"}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "beyond this machine") {
		t.Errorf("blocked: %d %s", w.Code, w.Body)
	}
	s := New(Options{RepoDir: t.TempDir(), Updater: &fakeUpdater{}})
	for _, body := range []string{`{"version":"0.25.0-rc.1"}`, `{}`, `not json`} {
		if w := askUpdate(s, body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, w.Code)
		}
	}
	if w := askUpdate(New(Options{RepoDir: t.TempDir()}), `{"version":"0.24.0"}`); w.Code != http.StatusNotFound {
		t.Errorf("without an updater: %d, want 404", w.Code)
	}
}

// One update at a time: another page asking meanwhile is told so.
func TestUpdateOneAtATime(t *testing.T) {
	u := &fakeUpdater{started: make(chan struct{}), gate: make(chan struct{})}
	s := New(Options{RepoDir: t.TempDir(), Updater: u})
	done := make(chan struct{})
	go func() {
		askUpdate(s, `{"version":"0.24.0"}`)
		close(done)
	}()
	<-u.started
	if w := askUpdate(s, `{"version":"0.24.0"}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "already updating") {
		t.Errorf("a second update: %d %s", w.Code, w.Body)
	}
	close(u.gate)
	<-done
}

// The page learns whether it can offer the update, and why not.
func TestContextSaysWhetherTheUpdateRunsHere(t *testing.T) {
	read := func(s *Server) Context {
		var c Context
		if err := jsonkit.Unmarshal(get(s, "/appserve/context").Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := read(New(Options{RepoDir: t.TempDir(), Updater: &fakeUpdater{}})); !c.CanUpdate || c.UpdateBlocked != "" {
		t.Errorf("can: %+v", c)
	}
	if c := read(New(Options{RepoDir: t.TempDir(), Updater: &fakeUpdater{blocked: "not here"}})); c.CanUpdate || c.UpdateBlocked != "not here" {
		t.Errorf("blocked: %+v", c)
	}
	if c := read(New(Options{RepoDir: t.TempDir()})); c.CanUpdate {
		t.Errorf("no updater: %+v", c)
	}
}

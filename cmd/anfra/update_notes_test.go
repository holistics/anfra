package main

import (
	"context"
	"log/slog"
	"testing"

	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/update"
)

// serve's start records a release, so the next start on another one knows what it replaced, and
// passes over a build from source.
func TestRecordRun(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	before := meta.Version
	t.Cleanup(func() { meta.Version = before })
	logger := slog.New(slog.DiscardHandler)
	for _, v := range []string{"0.21.0", "0.25.0-rc.2+f4fb358", "0.24.0"} {
		meta.Version = v
		recordRun(context.Background(), logger)
	}
	if got := update.CurrentReading(); got.Previous != "0.21.0" {
		t.Errorf("previous = %q, want 0.21.0", got.Previous)
	}
}

// The notes read up to the running release, never a newer one the check found; a build from source
// reads the newest release's, from the background check's cache, without asking GitHub on a page's
// request when it has one.
func TestNotesRelease(t *testing.T) {
	cases := []struct {
		name     string
		running  string
		cached   string
		notifier bool
		want     string
		wantErr  bool
	}{
		{name: "behind", running: "0.21.0", cached: "0.24.0", notifier: true, want: "0.21.0"},
		{name: "nothing cached yet", running: "0.24.0", notifier: true, want: "0.24.0"},
		{name: "a build from source", running: "0.25.0-rc.2+f4fb358", cached: "0.24.0", notifier: true, want: "0.24.0"},
		{name: "checks off, a release", running: "0.24.0", want: "0.24.0"},
		{name: "checks off, nothing to go on", running: "0.25.0-rc.2+f4fb358", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ANFRA_HOME", t.TempDir())
			if c.notifier {
				t.Setenv("ANFRA_NO_UPDATE_NOTIFIER", "")
			} else {
				t.Setenv("ANFRA_NO_UPDATE_NOTIFIER", "1")
			}
			setVersion(t, c.running)
			if c.cached != "" {
				update.RecordCheck(&update.Release{Version: c.cached, Tag: "v" + c.cached})
			}
			got, err := notesRelease(context.Background())
			if c.wantErr {
				if err == nil {
					t.Fatalf("got %q, want an error", got)
				}
				return
			}
			if err != nil || got != c.want {
				t.Errorf("got %q (%v), want %q", got, err, c.want)
			}
		})
	}
}

// The pages hear of a release the check found only when it's newer than the one running, and
// only with update notices on.
func TestReleasesLatest(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	t.Setenv("ANFRA_NO_UPDATE_NOTIFIER", "")
	setVersion(t, "0.24.0")
	latest := newReleases().Latest
	if got := latest(); got != "" {
		t.Errorf("nothing checked: %q, want none", got)
	}
	update.RecordCheck(&update.Release{Version: "0.23.0", Tag: "v0.23.0"})
	if got := latest(); got != "" {
		t.Errorf("an older release: %q, want none", got)
	}
	update.RecordCheck(&update.Release{Version: "0.26.0", Tag: "v0.26.0"})
	if got := latest(); got != "0.26.0" {
		t.Errorf("a newer release: %q, want 0.26.0", got)
	}
	t.Setenv("ANFRA_NO_UPDATE_NOTIFIER", "1")
	if got := latest(); got != "" {
		t.Errorf("update notices off: %q, want none", got)
	}
}

func setVersion(t *testing.T, v string) {
	t.Helper()
	before := meta.Version
	meta.Version = v
	t.Cleanup(func() { meta.Version = before })
}

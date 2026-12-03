package main

import (
	"context"
	"testing"

	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/update"
)

// The notes read up to the newest release known, from the running version and the background
// check's cache, without asking GitHub on a page's request.
func TestNewestRelease(t *testing.T) {
	cases := []struct {
		name     string
		running  string
		cached   string
		notifier bool
		want     string
		wantErr  bool
	}{
		{name: "behind", running: "0.21.0", cached: "0.24.0", notifier: true, want: "0.24.0"},
		{name: "the check hasn't caught up", running: "0.24.0", cached: "0.23.0", notifier: true, want: "0.24.0"},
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
			before := meta.Version
			meta.Version = c.running
			t.Cleanup(func() { meta.Version = before })
			if c.cached != "" {
				update.RecordCheck(&update.Release{Version: c.cached, Tag: "v" + c.cached})
			}
			got, err := newestRelease(context.Background())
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

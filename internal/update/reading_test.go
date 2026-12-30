package update

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestRecordRunKeepsWhatAnUpdateReplaced(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())

	mustRecordRun(t, "0.21.0")
	if got := CurrentReading(); got != (Reading{}) {
		t.Fatalf("after the first run: %+v, want nothing", got)
	}
	mustMarkReadThrough(t, "0.21.0")

	mustRecordRun(t, "0.24.0")
	if got, want := CurrentReading(), (Reading{Previous: "0.21.0", ReadThrough: "0.21.0"}); got != want {
		t.Errorf("after the update: %+v, want %+v", got, want)
	}

	// Another repo's server starting on the same version agrees.
	mustRecordRun(t, "0.24.0")
	if got := CurrentReading(); got.Previous != "0.21.0" {
		t.Errorf("after a second server: previous = %q, want 0.21.0", got.Previous)
	}
}

func TestRecordRunSkipsPrereleasesAndBuilds(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	mustRecordRun(t, "0.21.0")
	for _, v := range []string{"0.25.0-rc.1", "0.24.0+f4fb358", "dev"} {
		mustRecordRun(t, v)
	}
	// Still on 0.21.0 as far as the record knows, so the next release replaced it.
	mustRecordRun(t, "0.24.0")
	if got := CurrentReading(); got.Previous != "0.21.0" {
		t.Errorf("previous = %q, want 0.21.0", got.Previous)
	}
}

// A downgrade replaced nothing newer, and what was read stays read for the update after it.
func TestRecordRunAfterADowngrade(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	mustRecordRun(t, "0.21.0")
	mustRecordRun(t, "0.24.0")
	mustMarkReadThrough(t, "0.24.0")
	mustRecordRun(t, "0.23.0")
	if got, want := CurrentReading(), (Reading{Previous: "0.21.0", ReadThrough: "0.24.0"}); got != want {
		t.Errorf("after a downgrade: %+v, want %+v", got, want)
	}
	mustRecordRun(t, "0.24.0")
	if got, want := CurrentReading(), (Reading{Previous: "0.23.0", ReadThrough: "0.24.0"}); got != want {
		t.Errorf("updated again: %+v, want %+v", got, want)
	}
}

// Pages post as their notes close, in any order: the newest read stands.
func TestMarkReadThroughKeepsTheNewest(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	mustMarkReadThrough(t, "0.24.0")
	if got := mustMarkReadThrough(t, "0.23.1"); got.ReadThrough != "0.24.0" {
		t.Errorf("after an older one: %q, want 0.24.0", got.ReadThrough)
	}
	if got := mustMarkReadThrough(t, "0.24.1"); got.ReadThrough != "0.24.1" {
		t.Errorf("after a newer one: %q, want 0.24.1", got.ReadThrough)
	}
	if got := CurrentReading(); got.ReadThrough != "0.24.1" {
		t.Errorf("read back %q, want 0.24.1", got.ReadThrough)
	}
}

// Another anfra holding the lock, as a second serve does while it writes, holds a change until it's done.
func TestNotesRecordTakesTurns(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	unlock, err := lockNotesRecord(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := MarkReadThrough(context.Background(), "0.24.0")
		done <- err
	}()
	select {
	case <-done:
		t.Fatal("marked while another held the lock")
	case <-time.After(150 * time.Millisecond):
	}
	if _, err := os.Stat(notesRecordPath()); !os.IsNotExist(err) {
		t.Fatalf("the record was written while another held the lock: %v", err)
	}
	unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(notesLockWait):
		t.Fatal("still waiting after the lock was released")
	}
	if got := CurrentReading(); got.ReadThrough != "0.24.0" {
		t.Errorf("read through %q, want 0.24.0", got.ReadThrough)
	}
}

func TestIsReleaseVersion(t *testing.T) {
	for v, want := range map[string]bool{
		"0.24.0": true, "0.24.0-rc.1": false, "0.24.0+f4fb358": false, "0.24": false, "": false, "v0.24.0": false,
	} {
		if got := IsReleaseVersion(v); got != want {
			t.Errorf("IsReleaseVersion(%q) = %v, want %v", v, got, want)
		}
	}
}

func mustRecordRun(t *testing.T, version string) {
	t.Helper()
	if err := RecordRun(context.Background(), version); err != nil {
		t.Fatal(err)
	}
}

func mustMarkReadThrough(t *testing.T, version string) Reading {
	t.Helper()
	r, err := MarkReadThrough(context.Background(), version)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

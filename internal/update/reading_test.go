package update

import (
	"slices"
	"testing"
)

func TestRecordRunKeepsWhatAnUpdateReplaced(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())

	// A first run replaced nothing.
	mustRecordRun(t, "0.21.0")
	if got := CurrentReading(); got.Previous != "" || len(got.Read) != 0 {
		t.Fatalf("after the first run: %+v, want nothing", got)
	}
	if _, err := MarkRead([]string{"0.21.0", "0.23.0"}); err != nil {
		t.Fatal(err)
	}

	// Updated, however: the next run on another version knows the one before.
	mustRecordRun(t, "0.24.0")
	got := CurrentReading()
	if got.Previous != "0.21.0" {
		t.Errorf("previous = %q, want 0.21.0", got.Previous)
	}
	// What was read up to the previous version is no news to anyone any more.
	if !slices.Equal(got.Read, []string{"0.23.0"}) {
		t.Errorf("read = %q, want only 0.23.0", got.Read)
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

// A downgrade replaced nothing newer: the marks stay, for the update that comes after it.
func TestRecordRunAfterADowngrade(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	mustRecordRun(t, "0.21.0")
	mustRecordRun(t, "0.24.0")
	if _, err := MarkRead([]string{"0.24.0"}); err != nil {
		t.Fatal(err)
	}
	mustRecordRun(t, "0.23.0")
	got := CurrentReading()
	if got.Previous != "0.21.0" || !slices.Equal(got.Read, []string{"0.24.0"}) {
		t.Errorf("after a downgrade: %+v, want previous 0.21.0 and 0.24.0 still read", got)
	}
	mustRecordRun(t, "0.24.0")
	if got := CurrentReading(); got.Previous != "0.23.0" || !slices.Equal(got.Read, []string{"0.24.0"}) {
		t.Errorf("updated again: %+v, want previous 0.23.0 and 0.24.0 still read", got)
	}
}

func TestMarkReadAddsEachVersionOnce(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	if _, err := MarkRead([]string{"0.24.0"}); err != nil {
		t.Fatal(err)
	}
	got, err := MarkRead([]string{"0.24.0", "0.23.1"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Read, []string{"0.24.0", "0.23.1"}) {
		t.Errorf("read = %q", got.Read)
	}
	if again := CurrentReading(); !slices.Equal(again.Read, got.Read) {
		t.Errorf("read back %q, want %q", again.Read, got.Read)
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
	if err := RecordRun(version); err != nil {
		t.Fatal(err)
	}
}

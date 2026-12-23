//go:build windows

package usagestats

import (
	"path/filepath"
	"strings"
	"testing"
)

// The machine's file is at a full path, whatever the drive anfra runs from, and
// a user's variable doesn't move it.
func TestMachinePath(t *testing.T) {
	want := machinePath()
	if !filepath.IsAbs(want) || !strings.HasSuffix(want, `\anfra\usage-stats`) {
		t.Fatalf("machine's file = %q", want)
	}
	t.Setenv("ProgramData", t.TempDir())
	if got := machinePath(); got != want {
		t.Errorf("with ProgramData changed, the machine's file = %q, want %q", got, want)
	}
}

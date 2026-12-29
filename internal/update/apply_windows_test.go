//go:build windows

package update

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// packAsset is content as a release publishes it for Windows: anfra.exe, zipped.
func packAsset(t *testing.T, content []byte) []byte {
	t.Helper()
	return zipOf(t, "anfra.exe", content)
}

// Leftovers of earlier updates (.anfra.exe.old*) go before an update; one still
// in use (an older anfra serve) stays, and the update goes ahead anyway. The
// folder's [ ] would be a pattern to Glob.
func TestApplyAroundLeftoverOldBinaries(t *testing.T) {
	asset := packAsset(t, []byte("new"))
	r := fakeRelease(t, asset)
	dir := filepath.Join(t.TempDir(), "bin[1]")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "anfra.exe")
	for name, content := range map[string]string{"anfra.exe": "old", ".anfra.exe.old": "in use", ".anfra.exe.old-1": "stale"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil { //nolint:gosec // G306: stand-ins for executables
			t.Fatal(err)
		}
	}
	held, err := os.Open(filepath.Join(dir, ".anfra.exe.old")) // as a running anfra holds its binary
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := applyTo(context.Background(), r, nil, path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" { //nolint:gosec // G304: the test's own file
		t.Errorf("anfra.exe holds %q, want the new anfra", b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".anfra.exe.old-1")); !os.IsNotExist(err) {
		t.Error("a stale leftover is still there")
	}
}

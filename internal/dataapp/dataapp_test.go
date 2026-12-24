package dataapp_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/holistics/anfra/internal/dataapp"
)

// A Data App is what its file says as it is now, and only a Data App in the repo is one.
func TestReadLocal(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "apps", "team"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		"apps/team/sales.html": `<meta name="anfra-datasets" content="sales hr">`,
		"apps/empty.html":      `<title>Empty</title>`,
		"apps/notes.txt":       `<meta name="anfra-datasets" content="sales">`,
	} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string][]string{"apps/team/sales.html": {"hr", "sales"}, "apps/empty.html": nil} {
		if got, ok := dataapp.ReadLocal(dir, id); !ok || !slices.Equal(got.Datasets(), want) {
			t.Errorf("%s: %v, %v, want %v", id, got.Datasets(), ok, want)
		}
	}
	for _, id := range []string{"apps/gone.html", "apps/notes.txt", "apps/../apps/empty.html", "team/sales.html", ""} {
		if got, ok := dataapp.ReadLocal(dir, id); ok {
			t.Errorf("%q: %v, want no Data App", id, got)
		}
	}
}

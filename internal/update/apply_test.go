package update

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRelease serves asset under its name, and answers the Release that points at it.
func fakeRelease(t *testing.T, asset []byte) *Release {
	t.Helper()
	name := assetFile(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dl/v9.0.0/"+name {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(asset)
	}))
	t.Cleanup(srv.Close)
	return &Release{Version: "9.0.0", Tag: "v9.0.0", AssetURL: srv.URL + "/dl/v9.0.0/" + name}
}

// assetFile is this platform's asset file name in a release.
func assetFile(t *testing.T) string {
	t.Helper()
	name, err := assetName()
	if err != nil {
		t.Skip(err)
	}
	return name
}

// target is a stand-in for the running anfra, holding "old", with the temp
// folder of its own so a leftover download shows.
func target(t *testing.T) (path, tmp string) {
	t.Helper()
	tmp = t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	path = filepath.Join(t.TempDir(), "anfra")
	if err := os.WriteFile(path, []byte("old"), 0o755); err != nil { //nolint:gosec // G306: a stand-in for an executable
		t.Fatal(err)
	}
	return path, tmp
}

func checkNoDownloadLeft(t *testing.T, tmp string) {
	t.Helper()
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("left in the temp folder: %v", entries)
	}
}

// An update replaces the binary with the release's, and leaves no download behind.
func TestApplyReplacesTheBinary(t *testing.T) {
	r := fakeRelease(t, packAsset(t, []byte("new")))
	path, tmp := target(t)
	if err := applyTo(context.Background(), r, nil, path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" { //nolint:gosec // G304: the test's own file
		t.Errorf("target holds %q, want the new anfra", b)
	}
	checkNoDownloadLeft(t, tmp)
}

// A download cut short fails to unpack, so nothing is replaced: with no
// checksum, the archive's own format is what catches it.
func TestApplyRefusesACutShortDownload(t *testing.T) {
	asset := packAsset(t, []byte("new"))
	r := fakeRelease(t, asset[:len(asset)/2])
	path, tmp := target(t)
	if err := applyTo(context.Background(), r, nil, path); err == nil {
		t.Fatal("a cut-short download was applied")
	}
	if b, _ := os.ReadFile(path); string(b) != "old" { //nolint:gosec // G304: the test's own file
		t.Errorf("target holds %q, want the old anfra untouched", b)
	}
	checkNoDownloadLeft(t, tmp)
}

// Windows' .zip gives anfra.exe from its top; one without it refuses, saying
// so. Tested on every OS: unpack picks the format by the asset's name.
func TestUnpackZip(t *testing.T) {
	for _, c := range []struct {
		name, file, want string
	}{
		{"at its top", "anfra.exe", "new"},
		{"in a folder", "bin/anfra.exe", ""},
	} {
		path := filepath.Join(t.TempDir(), "asset")
		if err := os.WriteFile(path, zipOf(t, c.file, []byte("new")), 0o600); err != nil {
			t.Fatal(err)
		}
		bin, err := unpack(path, "https://example.com/anfra-windows-x64.zip")
		if c.want == "" {
			if err == nil || !strings.Contains(err.Error(), "anfra.exe") {
				t.Errorf("%s: %v, want a refusal naming anfra.exe", c.name, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		b, _ := io.ReadAll(bin)
		_ = bin.Close()
		if string(b) != c.want {
			t.Errorf("%s: %q, want %q", c.name, b, c.want)
		}
	}
}

func zipOf(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

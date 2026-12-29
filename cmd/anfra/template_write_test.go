package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

const writtenSources = "data_sources:\n  warehouse:\n    type: postgresql\n"

// writeRepo is a repo folder holding files.
func writeRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, content := range files {
		f := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func duckdbSource(t *testing.T) []templates.DataSource {
	t.Helper()
	sources, err := templates.ParseDataSources([]byte("data_sources:\n  shop:\n    type: duckdb\n    connection:\n      path: example-data/shop.duckdb\n"))
	if err != nil {
		t.Fatal(err)
	}
	return sources
}

// repoHas reports what the repo at dir holds at each of paths, "" for nothing.
func repoHas(t *testing.T, dir string, paths ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, p := range paths {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err == nil {
			out[p] = string(b)
		} else {
			out[p] = ""
		}
	}
	return out
}

func TestInstallWriteWritesTheFilesAndDataSources(t *testing.T) {
	dir := writeRepo(t, map[string]string{".anfra/data_sources.yml": writtenSources, "models/shared.model.aml": "same"})
	w := installWrite{
		created:     map[string][]byte{"apps/shop/a.html": []byte("a"), "models/shop/orders.model.aml": []byte("o")},
		reused:      map[string][]byte{"models/shared.model.aml": []byte("same")},
		dataSources: duckdbSource(t),
	}
	if err := w.write(dir); err != nil {
		t.Fatal(err)
	}
	got := repoHas(t, dir, "apps/shop/a.html", "models/shop/orders.model.aml", ".anfra/data_sources.yml", ".anfra/data_sources.yml.example")
	if got["apps/shop/a.html"] != "a" || got["models/shop/orders.model.aml"] != "o" ||
		!strings.Contains(got[".anfra/data_sources.yml"], "warehouse") || !strings.Contains(got[".anfra/data_sources.yml"], "shop:") ||
		!strings.Contains(got[".anfra/data_sources.yml.example"], "shop:") {
		t.Errorf("written: %v", got)
	}
}

func TestInstallWriteWritesNothingWhenTheRepoChangedOrAPathEscapes(t *testing.T) {
	outside := t.TempDir()
	for name, c := range map[string]struct {
		repo    map[string]string
		created map[string][]byte
		link    string
	}{
		"a file that appeared": {repo: map[string]string{"apps/shop/b.html": "mine"}, created: map[string][]byte{"apps/shop/a.html": []byte("a"), "apps/shop/b.html": []byte("b")}},
		"a reused file edited": {repo: map[string]string{"models/shared.model.aml": "edited"}, created: map[string][]byte{"apps/shop/a.html": []byte("a")}},
		"a folder linked out":  {created: map[string][]byte{"apps/shop/a.html": []byte("a"), "models/out/x.model.aml": []byte("x")}, link: "models/out"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeRepo(t, map[string]string{".anfra/data_sources.yml": writtenSources})
			for p, content := range c.repo {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, p), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if c.link != "" {
				if err := os.MkdirAll(filepath.Join(dir, "models"), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(dir, c.link)); err != nil {
					t.Fatal(err)
				}
			}
			w := installWrite{created: c.created, reused: map[string][]byte{}, dataSources: duckdbSource(t)}
			if name == "a reused file edited" {
				w.reused["models/shared.model.aml"] = []byte("same")
			}
			if err := w.write(dir); err == nil {
				t.Fatal("written")
			}
			if _, err := os.Stat(filepath.Join(dir, "apps/shop/a.html")); err == nil {
				t.Error("apps/shop/a.html was written")
			}
			if c.repo == nil {
				if _, err := os.Stat(filepath.Join(dir, "apps/shop")); err == nil {
					t.Error("apps/shop was left")
				}
			}
			if got := repoHas(t, dir, ".anfra/data_sources.yml")[".anfra/data_sources.yml"]; got != writtenSources {
				t.Errorf("data_sources.yml: %s", got)
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Errorf("written outside the repo: %v", entries)
			}
		})
	}
}

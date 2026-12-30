package docs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
)

func extractLibrary(t *testing.T, pages ...Page) *Library {
	t.Helper()
	for i := range pages {
		pages[i].Chunks = Chunks(pages[i].Text)
	}
	return newTestLibrary(t, Corpus{Pages: pages})
}

// filesIn are the files under dir, by their slash-separated paths.
func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestExtract(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".anfra", "docs")
	old := extractLibrary(t,
		Page{ID: "amql:/", Title: "What is AMQL?", Description: "AMQL: a language.", URL: "https://amql.org/docs", Text: "AMQL is a language.\n"},
		Page{ID: "amql:/aql", Title: "AQL", Text: "Query with AQL.\n"},
	)
	got, err := old.Extract(t.Context(), dir, "0.30.0")
	if want := (Extracted{Folder: filepath.Join(dir, "0.30.0"), Pages: 2}); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("the first extract: %+v, %v\nwant %+v", got, err, want)
	}
	page, err := os.ReadFile(filepath.Join(dir, "0.30.0", "amql", "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nid: amql:/\ntitle: What is AMQL?\ndescription: 'AMQL: a language.'\nurl: https://amql.org/docs\n---\n\nAMQL is a language.\n"
	if string(page) != want {
		t.Errorf("a page:\n%s\nwant:\n%s", page, want)
	}

	// The next version's docs take the place of the old ones, and of nothing
	// else: not of a copy that someone renamed to keep, nor of their own files.
	mine := []string{"kept/AGENTS.md", "notes/0.29.0.md"}
	for _, name := range mine {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("---\nanfra_version: 0.29.0\n---\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	next := extractLibrary(t, Page{ID: "amql:/aql", Title: "AQL", Text: "Query with AQL.\n"})
	got, err = next.Extract(t.Context(), dir, "0.31.0")
	if want := (Extracted{Folder: filepath.Join(dir, "0.31.0"), Pages: 1, Removed: []string{"0.30.0"}}); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("the next version's extract: %+v, %v\nwant %+v", got, err, want)
	}
	files := append([]string{extractLock, "0.31.0/AGENTS.md", "0.31.0/amql/aql.md"}, mine...)
	if got := filesIn(t, dir); !slices.Equal(got, files) {
		t.Errorf("files %v, want %v", got, files)
	}

	// The same version again replaces its folder, with whatever was added to it.
	if err := os.WriteFile(filepath.Join(dir, "0.31.0", "added.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := next.Extract(t.Context(), dir, "0.31.0"); err != nil || got.Removed != nil {
		t.Errorf("the same version again: %+v, %v", got, err)
	}
	if got := filesIn(t, dir); !slices.Equal(got, files) {
		t.Errorf("files after the same version again %v, want %v", got, files)
	}

	// Given a version's own folder, it would nest the docs in it.
	if _, err := next.Extract(t.Context(), filepath.Join(dir, "0.31.0"), "0.31.0"); !errors.Is(err, ErrVersionFolder) {
		t.Errorf("a version's own folder: %v, want ErrVersionFolder", err)
	}
}

// Agents that share a repo may extract at the same time.
func TestExtractInParallel(t *testing.T) {
	dir := t.TempDir()
	l := extractLibrary(t, Page{ID: "amql:/aql", Title: "AQL", Text: "Query with AQL.\n"})
	if _, err := l.Extract(t.Context(), dir, "0.30.0"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, err := l.Extract(t.Context(), dir, "0.31.0"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if files, want := filesIn(t, dir), []string{extractLock, "0.31.0/AGENTS.md", "0.31.0/amql/aql.md"}; !slices.Equal(files, want) {
		t.Errorf("files %v, want %v", files, want)
	}
}

// A version's folder that anfra didn't write is never replaced.
func TestExtractKeepsOtherFolders(t *testing.T) {
	l := extractLibrary(t, Page{ID: "amql:/aql", Title: "AQL", Text: "Query with AQL.\n"})
	for _, file := range []string{"notes.md", ExtractedFile} {
		dir := t.TempDir()
		target := filepath.Join(dir, "0.31.0")
		if err := os.Mkdir(target, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, file), []byte("mine\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := l.Extract(t.Context(), dir, "0.31.0"); !errors.Is(err, ErrNotExtracted) {
			t.Errorf("with %s: %v, want ErrNotExtracted", file, err)
		}
		if files := filesIn(t, dir); !slices.Equal(files, []string{extractLock, "0.31.0/" + file}) {
			t.Errorf("with %s: the folder now holds %v", file, files)
		}
	}
}

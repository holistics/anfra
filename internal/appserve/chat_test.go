package appserve

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/shared/apperr"
)

// A chat app opens the Data Apps the browser does, and no other file of the repo.
func TestChatSource(t *testing.T) {
	dir := repo(t)
	if err := os.WriteFile(filepath.Join(dir, "apps", "team", "q 3.html"), []byte("<title>Q3</title>"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := New(Options{RepoDir: dir}).ChatSource("https://anfra.example.com")
	ctx := context.Background()

	app, err := src.Read(ctx, "apps/team/q 3.html")
	if err != nil || string(app.Definition) != "<title>Q3</title>" || app.Reader != LocalReader() {
		t.Errorf("a Data App: %+v, %v", app, err)
	}
	if want := "https://anfra.example.com/apps/team/q%203"; app.Link != want {
		t.Errorf("its link: %s, want its page's, %s", app.Link, want)
	}
	for _, path := range []string{
		"", "apps/gone.html", "sales.html", "apps/team/logo.png", "apps/.env", "apps/.hidden/private.html",
		"apps/../.anfra/data_sources.yml", "models/orders.model.aml",
	} {
		if _, err := src.Read(ctx, path); !errors.Is(err, apperr.NotFound) {
			t.Errorf("%q: %v, want not found", path, err)
		}
	}
	apps, err := DataApps{RepoDir: dir}.List(ctx)
	if want := (command.DataAppEntry{Path: "apps/team/q 3.html", Title: "Q3"}); err != nil || !slices.Contains(apps, want) {
		t.Errorf("the list: %v, %v, want %v in it", apps, err, want)
	}
	paths, err := src.Paths(ctx)
	want := []string{"apps/team/overview.html", "apps/team/q 3.html", "apps/sales.html", "apps/static.html", "apps/untitled.html"}
	if err != nil || !slices.Equal(paths, want) {
		t.Errorf("the paths: %q, %v, want %q", paths, err, want)
	}
}

// The page is the built one, and none without it.
func TestChatPage(t *testing.T) {
	built := newServer(Options{}, fstest.MapFS{"index.html": {}, "mcp-app.html": {Data: []byte("the page")}})
	if got := string(built.ChatPage()); got != "the page" {
		t.Errorf("the page: %q", got)
	}
	for name, s := range map[string]*Server{
		"no frontend":   newServer(Options{}, nil),
		"an older dist": newServer(Options{}, fstest.MapFS{"index.html": {}}),
	} {
		if s.ChatPage() != nil {
			t.Errorf("%s: a page", name)
		}
	}
}

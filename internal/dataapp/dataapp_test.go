package dataapp_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/dataapp"
	"github.com/holistics/anfra/shared/jsonkit"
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
		if got, ok, err := dataapp.ReadLocal(dir, id); err != nil || !ok || !slices.Equal(got.Datasets(), want) {
			t.Errorf("%s: %v, %v, want %v", id, got.Datasets(), ok, want)
		}
	}
	for _, id := range []string{"apps/gone.html", "apps/notes.txt", "apps/../apps/empty.html", "team/sales.html", ""} {
		if got, ok, err := dataapp.ReadLocal(dir, id); ok || err != nil {
			t.Errorf("%q: %v, %v, want no Data App", id, got, err)
		}
	}
	// A mistake in the ignore setting is said, not taken for a missing Data App.
	if err := os.MkdirAll(filepath.Join(dir, ".anfra"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".anfra", "config.yml"), []byte("ignore: [examples]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := dataapp.ReadLocal(dir, "apps/empty.html"); err == nil || !strings.Contains(err.Error(), "doesn't start with /") {
		t.Errorf("with a bad ignore entry: %v, want what's wrong with it", err)
	}
}

// Which declaration a query is held to is the file's to say. The name of the app it's from, which is
// the page's word, only matters in a mixed page.
func TestDeclarationFor(t *testing.T) {
	const declared = `<script type="application/anfra-app">{ "name": "board", "queries": { "q": { "dataset": "sales", "aql": "x" } } }</script>`
	const mixed = `<meta name="anfra-app-mode" content="mixed">`
	for name, c := range map[string]struct {
		html           string
		board, builder bool // whether an app of that name is held to the declaration
		mistakes       int
	}{
		"imperative":            {`<script>Anfra.createApp()</script>`, false, false, 0},
		"imperative, mixed":     {mixed, false, false, 0},
		"declarative":           {declared, true, true, 0},
		"another mode":          {`<meta name="anfra-app-mode" content="imperative">` + declared, true, true, 0},
		"mixed":                 {mixed + declared, true, false, 0},
		"mixed, said below":     {declared + mixed, true, false, 0},
		"mixed, with a mistake": {mixed + `<script type="application/anfra-app">{ "queries": </script>`, false, false, 1},
	} {
		app := dataapp.Read([]byte(c.html))
		if got := app.DeclarationFor("board") != nil; got != c.board {
			t.Errorf("%s: board held %v, want %v", name, got, c.board)
		}
		for _, other := range []string{"builder", ""} {
			if got := app.DeclarationFor(other) != nil; got != c.builder {
				t.Errorf("%s: %q held %v, want %v", name, other, got, c.builder)
			}
		}
		if got := len(app.DeclarationMistakes()); got != c.mistakes {
			t.Errorf("%s: %d mistakes, want %d", name, got, c.mistakes)
		}
	}
}

// A saved Data App allows what the one read from the definition does.
func TestAnAppSavedAndLoaded(t *testing.T) {
	const declared = `<meta name="anfra-datasets" content="sales hr"><script type="application/anfra-app">{
		"name": "board", "title": "A <b>", "timezone": "Asia/Tokyo", "query": { "default": { "input": { "weekStartDay": "sunday" } } },
		"queries": { "q": { "dataset": "sales", "aql": ` + "`a < b & \"c\"\n  é`" + `, "pageSize": 5 }, "r": { "dataset": "sales", "aql": "x" } },
		"filters": { "f": { "dataset": "sales", "field": "orders.total", "appliesTo": { "q": { "field": "orders.total", "aggregation": "sum" } } } },
		"dateDrills": { "g": { "default": "month", "appliesTo": { "q": "orders.at" } } },
		"crossFilters": { "r": { "q": true } } }</script>`
	for name, html := range map[string]string{
		"declarative": declared,
		"mixed":       `<meta name="anfra-app-mode" content="mixed">` + declared,
		"a mistake":   `<meta name="anfra-datasets" content="sales"><script type="application/anfra-app">{ "queries": </script>`,
		"imperative":  `<meta name="anfra-datasets" content="sales">`,
		"nothing":     ``,
	} {
		read := dataapp.Read([]byte(html))
		saved, err := jsonkit.Marshal(read)
		if err != nil {
			t.Fatal(err)
		}
		var loaded dataapp.App
		if err := jsonkit.Unmarshal(saved, &loaded); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if again, err := jsonkit.Marshal(loaded); err != nil || string(again) != string(saved) {
			t.Errorf("%s: loaded %s (%v), want %s", name, again, err, saved)
		}
		if !slices.Equal(loaded.Datasets(), read.Datasets()) || !slices.Equal(loaded.DeclarationMistakes(), read.DeclarationMistakes()) {
			t.Errorf("%s: loaded other datasets or mistakes: %s", name, saved)
		}
		for _, app := range []string{"board", "builder"} {
			got, want := loaded.DeclarationFor(app), read.DeclarationFor(app)
			if (got == nil) != (want == nil) || got != nil && !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s is held to %+v, want %+v", name, app, got, want)
			}
		}
	}
	var app dataapp.App
	if err := jsonkit.Unmarshal([]byte(`{"datasets": ["sales"], "mistakes": [], "mixed": false, "limit": 1}`), &app); err == nil {
		t.Error("loaded an app with a member this version doesn't know")
	}
}

package templates_test

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

const shopSource = "data_sources:\n  shop:\n    type: duckdb\n    connection:\n      path: example-data/shop.duckdb?access_mode=read_only\n"

// shopRecord is an install of two apps and a stack, as add records it.
func shopRecord() templates.Record {
	return templates.Record{Installs: map[string]templates.Install{
		"shop": {Template: "acme/t/shop", Parts: templates.Parts{Apps: []string{"a.html", "b.html"}, Modeling: true, Data: true},
			Files: map[string]templates.InstalledFile{
				"apps/shop/a.html":          {Hash: templates.Hash([]byte("a")), App: "apps/a.html"},
				"apps/shop/b.html":          {Hash: templates.Hash([]byte("b")), App: "apps/b.html"},
				"models/orders.model.aml":   {Hash: templates.Hash([]byte("m")), Objects: []string{"model orders"}},
				"example-data/shop.duckdb":  {Hash: templates.Hash([]byte("d")), DataSource: "shop"},
				"datasets/shop.dataset.aml": {Hash: templates.Hash([]byte("s")), Objects: []string{"dataset shop"}},
				"apps/shop/no-identity.txt": {Hash: templates.Hash([]byte("x"))},
			}},
	}}
}

func app(mark string) []byte {
	return []byte(`<html><head><meta name="anfra-template" content="` + mark + `"></head></html>`)
}

func shopRepo() templates.Repo {
	return templates.Repo{Files: map[string][]byte{
		"apps/shop/a.html":          app("shop/apps/a.html"),
		"apps/shop/b.html":          app("shop/apps/b.html"),
		"models/orders.model.aml":   []byte("Model orders {\n}\n"),
		"datasets/shop.dataset.aml": []byte("Dataset shop {\n}\n"),
	}, DataSources: []byte(shopSource)}
}

func TestLocateLeavesARecordInPlace(t *testing.T) {
	loc := templates.Locate(shopRecord(), shopRepo())
	if string(loc.Record.Format()) != string(shopRecord().Format()) || len(loc.Moved)+len(loc.Deleted)+len(loc.Gone)+len(loc.Copies) != 0 {
		t.Errorf("located %+v", loc)
	}
}

func TestLocateFollowsMovedFiles(t *testing.T) {
	repo := shopRepo()
	repo.Files["apps/sales/my-a.html"] = slices.Concat(repo.Files["apps/shop/a.html"], []byte(" edited"))
	delete(repo.Files, "apps/shop/a.html")
	repo.Files["models/sales/orders.model.aml"] = []byte("// ours\nModel orders {\n}\n")
	delete(repo.Files, "models/orders.model.aml")
	repo.DataSources = []byte("data_sources:\n  shop:\n    type: duckdb\n    connection:\n      path: data/shop.duckdb\n")

	loc := templates.Locate(shopRecord(), repo)
	in := loc.Record.Installs["shop"]
	want := map[string]string{
		"apps/sales/my-a.html":          "apps/shop/a.html",
		"models/sales/orders.model.aml": "models/orders.model.aml",
		"data/shop.duckdb":              "example-data/shop.duckdb",
	}
	for to, from := range want {
		if !reflect.DeepEqual(in.Files[to], shopRecord().Installs["shop"].Files[from]) {
			t.Errorf("%s isn't recorded at %s: %+v", from, to, in.Files)
		}
		if _, ok := in.Files[from]; ok {
			t.Errorf("%s is still recorded", from)
		}
		if !slices.Contains(loc.Moved, templates.Moved{Install: "shop", From: from, To: to}) {
			t.Errorf("%s -> %s not reported: %+v", from, to, loc.Moved)
		}
	}
	if len(loc.Moved) != 3 {
		t.Errorf("moved %+v", loc.Moved)
	}
}

func TestLocateDropsADeletedApp(t *testing.T) {
	repo := shopRepo()
	delete(repo.Files, "apps/shop/b.html")
	loc := templates.Locate(shopRecord(), repo)
	in := loc.Record.Installs["shop"]
	if _, ok := in.Files["apps/shop/b.html"]; ok || !slices.Equal(in.Parts.Apps, []string{"a.html"}) {
		t.Errorf("the deleted b.html is still the install's: %+v", in)
	}
	if !slices.Equal(loc.Deleted, []templates.Missing{{Install: "shop", Path: "apps/shop/b.html"}}) {
		t.Errorf("deleted %+v", loc.Deleted)
	}
}

// An app whose marker was removed is still found at its path.
func TestLocateFindsAnUnmarkedAppAtItsPath(t *testing.T) {
	repo := shopRepo()
	repo.Files["apps/shop/b.html"] = []byte("<html><head></head></html>")
	if loc := templates.Locate(shopRecord(), repo); len(loc.Deleted) != 0 || len(loc.Record.Installs["shop"].Files) != 6 {
		t.Errorf("located %+v", loc)
	}
	repo.Files["apps/shop/b.html"] = app("other/apps/b.html")
	if loc := templates.Locate(shopRecord(), repo); len(loc.Deleted) != 1 {
		t.Errorf("an app marked as another install's is still b.html: %+v", loc)
	}
}

func TestLocateRefusesToGuessBetweenCopies(t *testing.T) {
	repo := shopRepo()
	repo.Files["apps/copy.html"] = repo.Files["apps/shop/a.html"]
	loc := templates.Locate(shopRecord(), repo)
	if !slices.EqualFunc(loc.Copies, []templates.Copies{{Install: "shop", Path: "apps/shop/a.html", Paths: []string{"apps/copy.html", "apps/shop/a.html"}}},
		func(a, b templates.Copies) bool {
			return a.Install == b.Install && a.Path == b.Path && slices.Equal(a.Paths, b.Paths)
		}) {
		t.Errorf("copies %+v", loc.Copies)
	}
	if string(loc.Record.Format()) != string(shopRecord().Format()) {
		t.Errorf("the record changed:\n%s", loc.Record.Format())
	}
}

func TestLocateKeepsModelingItCantFind(t *testing.T) {
	repo := shopRepo()
	repo.Files["models/orders.model.aml"] = []byte("Model sales_orders {\n}\n")
	loc := templates.Locate(shopRecord(), repo)
	if want := []templates.Missing{{Install: "shop", Path: "models/orders.model.aml"}}; !slices.Equal(loc.Gone, want) {
		t.Errorf("gone %+v, want %+v", loc.Gone, want)
	}
	if string(loc.Record.Format()) != string(shopRecord().Format()) {
		t.Errorf("the record changed:\n%s", loc.Record.Format())
	}
}

// A teammate's clone lists neither the template's data nor its data source,
// as a pull brings neither: its data is absent there, not gone, and stays
// recorded at its path.
func TestLocateKeepsDataAbsentInAClone(t *testing.T) {
	for _, sources := range []string{"", "data_sources:\n  ours:\n    type: duckdb\n    connection:\n      path: ours.duckdb\n"} {
		repo := shopRepo()
		repo.DataSources = []byte(sources)
		loc := templates.Locate(shopRecord(), repo)
		if want := []templates.Missing{{Install: "shop", Path: "example-data/shop.duckdb"}}; !slices.Equal(loc.Absent, want) || len(loc.Gone)+len(loc.Moved) != 0 {
			t.Errorf("%q: absent %+v, gone %+v, moved %+v", sources, loc.Absent, loc.Gone, loc.Moved)
		}
		if string(loc.Record.Format()) != string(shopRecord().Format()) {
			t.Errorf("the record changed:\n%s", loc.Record.Format())
		}
	}
}

// A re-map keeps the absent data in its record without writing it, and
// drops the files gone.
func TestLocatedPlacedKeepsAbsentDataAndDropsGoneFiles(t *testing.T) {
	repo := shopRepo()
	repo.DataSources = nil
	repo.Files["models/orders.model.aml"] = []byte("Model sales_orders {\n}\n")
	loc := templates.Locate(shopRecord(), repo)
	recorded := shopRecord().Installs["shop"].Files
	cs := templates.Changeset{Files: map[string][]byte{}, Install: templates.Install{Files: map[string]templates.InstalledFile{}}}
	for _, p := range []string{"example-data/shop.duckdb", "models/orders.model.aml", "datasets/shop.dataset.aml"} {
		cs.Files[p] = []byte("new " + p)
		cs.Install.Files[p] = templates.InstalledFile{Hash: templates.Hash(cs.Files[p]), Objects: recorded[p].Objects, DataSource: recorded[p].DataSource}
	}
	placed := loc.Placed(cs, "shop")
	if want := []string{"datasets/shop.dataset.aml"}; !slices.Equal(slices.Sorted(maps.Keys(placed.Files)), want) {
		t.Errorf("writes %v, want %v", slices.Sorted(maps.Keys(placed.Files)), want)
	}
	if got := placed.Install.Files["example-data/shop.duckdb"]; !reflect.DeepEqual(got, recorded["example-data/shop.duckdb"]) {
		t.Errorf("the absent data is recorded as %+v", got)
	}
	if _, ok := placed.Install.Files["models/orders.model.aml"]; ok {
		t.Errorf("the gone model is still recorded")
	}
}

// A data source pointing out of the repo leaves its data file gone, never
// moved there.
func TestLocateKeepsDataOutOfTheRepoGone(t *testing.T) {
	for _, p := range []string{"../../elsewhere/shop.duckdb", "/data/shop.duckdb"} {
		repo := shopRepo()
		repo.DataSources = []byte("data_sources:\n  shop:\n    type: duckdb\n    connection:\n      path: " + p + "\n")
		loc := templates.Locate(shopRecord(), repo)
		if want := []templates.Missing{{Install: "shop", Path: "example-data/shop.duckdb"}}; !slices.Equal(loc.Gone, want) || len(loc.Moved) != 0 {
			t.Errorf("%s: gone %+v, moved %+v", p, loc.Gone, loc.Moved)
		}
	}
}

// A file two installs reuse moves for both.
func TestLocateMovesASharedFileForEachInstall(t *testing.T) {
	r := shopRecord()
	r.Installs["stack"] = templates.Install{Template: "acme/t/stack", Parts: templates.Parts{Modeling: true, Data: true},
		Files: map[string]templates.InstalledFile{"models/orders.model.aml": r.Installs["shop"].Files["models/orders.model.aml"]}}
	repo := shopRepo()
	repo.Files["models/x/orders.model.aml"] = repo.Files["models/orders.model.aml"]
	delete(repo.Files, "models/orders.model.aml")
	loc := templates.Locate(r, repo)
	if got := loc.Record.InstallsListing("models/x/orders.model.aml"); !slices.Equal(got, []string{"shop", "stack"}) {
		t.Errorf("listed by %v", got)
	}
}

func TestPlacedPutsAChangesetsFilesWhereTheInstallsAreNow(t *testing.T) {
	cs := templates.Changeset{Files: map[string][]byte{"apps/shop/a.html": []byte("a2"), "apps/shop/c.html": []byte("c"), "models/orders.model.aml": []byte("m2")},
		Install: templates.Install{Files: map[string]templates.InstalledFile{
			"apps/shop/a.html":        {Hash: templates.Hash([]byte("a2")), App: "apps/a.html"},
			"apps/shop/c.html":        {Hash: templates.Hash([]byte("c")), App: "apps/c.html"},
			"models/orders.model.aml": {Hash: templates.Hash([]byte("m2")), Objects: []string{"model orders"}},
		}}}
	in := templates.Install{Files: map[string]templates.InstalledFile{
		"apps/sales/my-a.html":      {App: "apps/a.html"},
		"models/x/orders.model.aml": {Objects: []string{"model orders"}},
	}}
	placed := cs.Placed(in, nil)
	for p, want := range map[string]string{"apps/sales/my-a.html": "a2", "apps/shop/c.html": "c", "models/x/orders.model.aml": "m2"} {
		if string(placed.Files[p]) != want || placed.Install.Files[p].Hash != templates.Hash([]byte(want)) {
			t.Errorf("%s: %q, %+v", p, placed.Files[p], placed.Install.Files[p])
		}
	}
	if len(placed.Files) != 3 || len(placed.Install.Files) != 3 {
		t.Errorf("placed %v", placed.Files)
	}
}

// Unmarked takes out the meta as add writes it, and leaves the rest as it was.
func TestUnmarkedUndoesTheMark(t *testing.T) {
	const meta = `<meta name="anfra-template" content="shop/apps/a.html">`
	const head = "<!doctype html>\n<html>\n  <head>\n    <title>Shop</title>\n  </head>\n  <body><script>const m = '<meta name=\"anfra-template\">';</script></body>\n</html>\n"
	for marked, want := range map[string]string{
		strings.Replace(head, "<head>", "<head>\n    "+meta, 1): head,
		meta + "\n<div>no head</div>\n":                         "<div>no head</div>\n",
		head:                                                    head,
	} {
		if got := string(templates.Unmarked([]byte(marked))); got != want {
			t.Errorf("Unmarked(%q) = %q, want %q", marked, got, want)
		}
	}
}

// The mark goes in the real <head>, never one in a comment, and after the
// doctype in an app with no <head>, so the app keeps its standards mode.
// Unmarked takes it out again.
func TestMarkAppPutsTheMetaInTheHead(t *testing.T) {
	const meta = `<meta name="anfra-template" content="shop/apps/a.html">`
	for app, want := range map[string]string{
		"<!doctype html>\n<!-- <head> -->\n<html>\n  <head>\n    <title>Shop</title>\n  </head>\n</html>\n": "<!doctype html>\n<!-- <head> -->\n<html>\n  <head>\n    " + meta + "\n    <title>Shop</title>\n  </head>\n</html>\n",
		"<!DOCTYPE html>\n<div>no head</div>\n":                       "<!DOCTYPE html>\n" + meta + "\n<div>no head</div>\n",
		"<div>no head</div>\n":                                        meta + "\n<div>no head</div>\n",
		"<script>const h = '<head>';</script>\n<HEAD lang=en></HEAD>": "<script>const h = '<head>';</script>\n<HEAD lang=en>" + meta + "</HEAD>",
	} {
		got := string(templates.MarkApp([]byte(app), "shop/apps/a.html"))
		if got != want {
			t.Errorf("markApp(%q) = %q, want %q", app, got, want)
		}
		if back := string(templates.Unmarked([]byte(got))); back != app {
			t.Errorf("Unmarked(%q) = %q, want %q", got, back, app)
		}
	}
}

// An app is any .html file under apps/, whatever the extension's case, as
// repoformat.DataApp has it, and a data source's path is cleaned.
func TestLocateFollowsAnUppercaseAppAndADotSlashDataPath(t *testing.T) {
	repo := shopRepo()
	repo.Files["apps/sales/Mine.HTML"] = repo.Files["apps/shop/a.html"]
	delete(repo.Files, "apps/shop/a.html")
	repo.DataSources = []byte("data_sources:\n  shop:\n    type: duckdb\n    connection:\n      path: ./data/shop.duckdb\n")
	loc := templates.Locate(shopRecord(), repo)
	want := []templates.Moved{
		{Install: "shop", From: "apps/shop/a.html", To: "apps/sales/Mine.HTML"},
		{Install: "shop", From: "example-data/shop.duckdb", To: "data/shop.duckdb"},
	}
	if !slices.Equal(loc.Moved, want) || len(loc.Deleted) != 0 {
		t.Errorf("moved %+v, deleted %+v, want moved %+v", loc.Moved, loc.Deleted, want)
	}
}

func TestReadRepoReadsAppsWhateverTheExtensionsCase(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"apps/a.html", "apps/B.HTML", "apps/notes.txt", "c.html"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := templates.ReadRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := slices.Sorted(maps.Keys(repo.Files)), []string{"apps/B.HTML", "apps/a.html"}; !slices.Equal(got, want) {
		t.Errorf("read %v, want %v", got, want)
	}
}

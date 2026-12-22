package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

// move moves the file from to to, each relative to dir unless absolute.
func move(t *testing.T, dir, from, to string) {
	t.Helper()
	at := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(dir, p)
	}
	if err := os.MkdirAll(filepath.Dir(at(to)), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(at(from), at(to)); err != nil {
		t.Fatal(err)
	}
}

func recorded(t *testing.T, dir, p string) bool {
	t.Helper()
	_, ok := readRecord(t, dir).Installs[templateInstall].Files[p]
	return ok
}

func TestTemplateAddMarksEachApp(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	for _, app := range []string{"overview.html", "refunds.html"} {
		want := []string{templateInstall + "/apps/" + app}
		if got := repoformat.AppTemplate([]byte(readFile(t, dir, templateFolder+"/"+app))); !slices.Equal(got, want) {
			t.Errorf("%s is marked %v, want %v", app, got, want)
		}
	}
}

// map finds an app renamed, moved and edited, merges the re-map into it
// where it is, and records its path.
func TestTemplateMapFollowsAMovedApp(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	const mine = "apps/reports/my-sales.html"
	move(t, dir, templateFolder+"/overview.html", mine)
	edit(t, mine, "<h1>Overview</h1>", "<h1>Our shop</h1>")

	if _, stderr, code := anfra(t, "template", "map", templateInstall, "--field", "revenue=sum(orders.amount)"); code != 0 {
		t.Fatalf("map failed: %s", stderr)
	}
	got := readFile(t, dir, mine)
	if !strings.Contains(got, "<h1>Our shop</h1>") || !strings.Contains(got, "(sum(orders.amount))") || strings.Contains(got, "<<<<<<<") {
		t.Errorf("%s after map:\n%s", mine, got)
	}
	if _, err := os.Stat(filepath.Join(dir, templateFolder, "overview.html")); err == nil {
		t.Errorf("map wrote overview.html at its old path too")
	}
	if !recorded(t, dir, mine) || recorded(t, dir, templateFolder+"/overview.html") {
		t.Errorf("the record lists %v", readRecord(t, dir).Installs[templateInstall].Files)
	}
}

// A deleted app stays deleted: map doesn't write it again, and the record
// drops it.
func TestTemplateMapLeavesADeletedAppDeleted(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	if err := os.Remove(filepath.Join(dir, templateFolder, "refunds.html")); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := anfra(t, "template", "map", templateInstall, "--field", "revenue=sum(orders.amount)"); code != 0 {
		t.Fatalf("map failed: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, templateFolder, "refunds.html")); err == nil {
		t.Errorf("map wrote the deleted refunds.html again")
	}
	if in := readRecord(t, dir).Installs[templateInstall]; recorded(t, dir, templateFolder+"/refunds.html") || !slices.Equal(in.Parts.Apps, []string{"overview.html"}) {
		t.Errorf("the record still has refunds.html: %+v", in)
	}
	if _, stderr, code := anfra(t, "template", "remove", templateInstall); code != 0 {
		t.Fatalf("remove failed: %s", stderr)
	}
}

// Two apps with the same marker are used by no command, which names both.
func TestTemplateCommandsWarnOfACopiedApp(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	const copied = "apps/copy.html"
	original := readFile(t, dir, templateFolder+"/overview.html")
	write(t, filepath.Join(dir, copied), original)
	names := func(out string) bool {
		return strings.Contains(out, copied) && strings.Contains(out, templateFolder+"/overview.html")
	}

	if stdout, _, _ := anfra(t, "validate", "--json"); !names(stdout) {
		t.Errorf("validate doesn't name both copies: %s", stdout)
	}
	if _, stderr, code := anfra(t, "template", "map", templateInstall, "--field", "revenue=sum(orders.amount)"); code != 0 || !names(stderr) {
		t.Errorf("map: exit %d, %s", code, stderr)
	}
	if readFile(t, dir, templateFolder+"/overview.html") != original || readFile(t, dir, copied) != original {
		t.Errorf("map changed a copy")
	}
	if _, stderr, code := anfra(t, "template", "remove", templateInstall); code != 0 || !names(stderr) {
		t.Errorf("remove: exit %d, %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, templateFolder, "overview.html")); err != nil {
		t.Errorf("remove deleted a copy: %v", err)
	}
}

const ordersModel = "models/ecommerce/orders.model.aml"

// validate reports a model moved without writing the record; remove then
// finds it, and deletes it unedited, or keeps it edited.
func TestTemplateValidateAndRemoveFollowAMovedModel(t *testing.T) {
	for _, edited := range []bool{false, true} {
		t.Run(map[bool]string{false: "unedited", true: "edited"}[edited], func(t *testing.T) { removeMovedModel(t, edited) })
	}
}

func removeMovedModel(t *testing.T, edited bool) {
	t.Helper()
	dir := newRepo(t, map[string]map[string][]byte{templateID: fixtureFiles(t)})
	if _, stderr, code := anfra(t, "template", "add", templateID, "--modeling", "--data"); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	const moved = "models/shop/orders.model.aml"
	move(t, dir, ordersModel, moved)
	if edited {
		edit(t, moved, "label: 'Orders'", "label: 'Our orders'")
	}
	if stdout, stderr, _ := anfra(t, "validate", "--json"); !strings.Contains(stdout, moved) {
		t.Errorf("validate doesn't report the move: %s %s", stdout, stderr)
	}
	if recorded(t, dir, moved) || !recorded(t, dir, ordersModel) {
		t.Errorf("validate wrote the record: %v", readRecord(t, dir).Installs[templateInstall].Files)
	}
	_, stderr, code := anfra(t, "template", "remove", templateInstall)
	if code != 0 {
		t.Fatalf("remove failed: %s", stderr)
	}
	_, err := os.Stat(filepath.Join(dir, moved))
	if kept := err == nil; kept != edited || edited && !strings.Contains(stderr, moved) {
		t.Errorf("edited %v: %s kept %v, %s", edited, moved, kept, stderr)
	}
}

// A model renamed is no longer the install's: validate warns, and map drops
// it from the record.
func TestTemplateMapDropsARenamedModel(t *testing.T) {
	dir := newRepo(t, map[string]map[string][]byte{templateID: fixtureFiles(t)})
	if _, stderr, code := anfra(t, "template", "add", templateID, "--modeling", "--data"); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	for _, p := range []string{ordersModel, "datasets/ecommerce/ecommerce.dataset.aml"} {
		edit(t, p, "ecommerce_orders", "shop_orders")
	}
	if stdout, _, _ := anfra(t, "validate", "--json"); !strings.Contains(stdout, ordersModel) || !strings.Contains(stdout, "renamed or deleted") {
		t.Errorf("validate doesn't warn of the renamed model: %s", stdout)
	}
	if !recorded(t, dir, ordersModel) {
		t.Errorf("validate dropped the model")
	}
	if _, stderr, code := anfra(t, "template", "map", templateInstall); code != 0 {
		t.Fatalf("map failed: %s", stderr)
	}
	if recorded(t, dir, ordersModel) {
		t.Errorf("map kept the renamed model in %s", templates.RecordFile)
	}
}

// remove takes the meta out of an app it keeps, so adding the template again
// doesn't take the kept app for a copy of the new one.
func TestTemplateRemoveUnmarksAKeptApp(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	const kept = templateFolder + "/overview.html"
	edit(t, kept, "<h1>Overview</h1>", "<h1>Our shop</h1>")
	edited := readFile(t, dir, kept)
	if _, stderr, code := anfra(t, "template", "remove", templateInstall); code != 0 || !strings.Contains(stderr, kept) {
		t.Fatalf("remove: exit %d, %s", code, stderr)
	}
	if got := readFile(t, dir, kept); got != unmarked(edited, "apps/overview.html") {
		t.Errorf("remove kept %s as:\n%s", kept, got)
	}
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID, "--into", "apps/shop2"}, mappingFlags...)...); code != 0 {
		t.Fatalf("add again failed: %s", stderr)
	}
	if _, stderr, code := anfra(t, "template", "remove", templateInstall); code != 0 {
		t.Fatalf("remove again failed: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "apps/shop2/overview.html")); err == nil {
		t.Errorf("remove left the new install's overview.html")
	}
	if !strings.Contains(readFile(t, dir, kept), "<h1>Our shop</h1>") {
		t.Errorf("remove deleted the kept %s", kept)
	}
}

// map takes the meta out of an edited app it keeps when its part is dropped.
func TestTemplateMapUnmarksAKeptApp(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	const kept = templateFolder + "/overview.html"
	edit(t, kept, "<h1>Overview</h1>", "<h1>Our shop</h1>")
	edited := readFile(t, dir, kept)
	if _, stderr, code := anfra(t, "template", "map", templateInstall, "--apps", "refunds.html"); code != 0 || !strings.Contains(stderr, kept) {
		t.Fatalf("map: exit %d, %s", code, stderr)
	}
	if got := readFile(t, dir, kept); got != unmarked(edited, "apps/overview.html") {
		t.Errorf("map kept %s as:\n%s", kept, got)
	}
}

// A teammate's clone has neither the template's data nor its data source,
// as a pull brings neither. map there keeps the data in the record, so the
// author's remove, after a publish and a pull, still deletes both.
func TestTemplateMapInACloneWithoutTheDataKeepsItRecorded(t *testing.T) {
	dir := newRepo(t, map[string]map[string][]byte{templateID: fixtureFiles(t)})
	if _, stderr, code := anfra(t, "template", "add", templateID, "--modeling", "--data"); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	var data string
	for p, f := range readRecord(t, dir).Installs[templateInstall].Files {
		if f.DataSource != "" {
			data = p
		}
	}
	aside := t.TempDir()
	unpulled := append(dataSourceFiles(), data)
	for _, p := range unpulled {
		move(t, dir, p, filepath.Join(aside, p))
	}

	if _, stderr, code := anfra(t, "template", "map", templateInstall); code != 0 {
		t.Fatalf("map failed: %s", stderr)
	}
	if !recorded(t, dir, data) {
		t.Fatalf("map dropped %s from the record: %v", data, readRecord(t, dir).Installs[templateInstall].Files)
	}
	if _, err := os.Stat(filepath.Join(dir, data)); err == nil {
		t.Errorf("map wrote %s without its data source", data)
	}

	for _, p := range unpulled {
		move(t, dir, filepath.Join(aside, p), filepath.Join(dir, p))
	}
	if _, stderr, code := anfra(t, "template", "remove", templateInstall); code != 0 {
		t.Fatalf("remove failed: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, data)); err == nil {
		t.Errorf("remove left %s", data)
	}
	for _, p := range dataSourceFiles() {
		if content := readFile(t, dir, p); strings.Contains(content, data) {
			t.Errorf("remove left %s's data source in %s:\n%s", data, p, content)
		}
	}
}

// map and remove take the folder an install's apps are in for the install.
func TestTemplateMapAndRemoveTakeTheAppsFolder(t *testing.T) {
	dir := templateRepo(t)
	if _, stderr, code := anfra(t, append([]string{"template", "add", templateID}, mappingFlags...)...); code != 0 {
		t.Fatalf("add failed: %s", stderr)
	}
	if _, stderr, code := anfra(t, "template", "map", templateFolder+"/", "--field", "revenue=sum(orders.amount)"); code != 0 {
		t.Fatalf("map %s/ failed: %s", templateFolder, stderr)
	}
	if _, stderr, code := anfra(t, "template", "remove", "./"+templateFolder); code != 0 {
		t.Fatalf("remove ./%s failed: %s", templateFolder, stderr)
	}
	if installs := readRecord(t, dir).Installs; len(installs) != 0 {
		t.Errorf("remove left %v", installs)
	}
}

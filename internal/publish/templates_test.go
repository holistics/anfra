package publish

import (
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

func installRecord(folders ...string) string {
	r := templates.Record{Installs: map[string]templates.Install{}}
	for _, folder := range folders {
		r.Installs[folder] = templates.Install{Template: "acme/" + folder, Version: "1.0.0", Commit: "abc1234",
			Parts: templates.Parts{Apps: []string{"x.html"}}, Files: map[string]templates.InstalledFile{folder + "/x.html": {Hash: templates.Hash([]byte(folder)), App: "apps/x.html"}}}
	}
	return string(r.Format())
}

// The install record is published with the repo, and pulled into another
// folder.
func TestPublishCarriesTheInstallRecordAndPullBringsItBack(t *testing.T) {
	srv, url := newServer(t)
	record := installRecord("apps/a")
	dir := newRepo(t, map[string]string{"apps/a/x.html": "<html>\n", repoformat.TemplatesFile: record})
	if _, said, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if got := srv.deployedPaths(); !slices.Contains(got, repoformat.TemplatesFile) {
		t.Errorf("deployed %v, want the install record among them", got)
	}
	other := newRepo(t, nil)
	mustPull(t, other, PullOptions{SetOrg: url})
	if got := read(t, other, repoformat.TemplatesFile); got != record {
		t.Errorf("pulled record:\n%s\nwant:\n%s", got, record)
	}
}

// Two members' installs, each written by the record's writer, merge without a
// conflict.
func TestPullMergesTwoMembersInstalls(t *testing.T) {
	srv, url := newServer(t)
	dir := newRepo(t, map[string]string{"models/a.aml": "a\n", repoformat.TemplatesFile: installRecord("apps/m")})
	if _, _, err := run(t, dir, Options{SetOrg: url}, nil); err != nil {
		t.Fatal(err)
	}
	srv.publishAs("bob@acme.com", map[string]string{"models/a.aml": "a\n", repoformat.TemplatesFile: installRecord("apps/b", "apps/m")})
	write(t, dir, map[string]string{repoformat.TemplatesFile: installRecord("apps/m", "apps/z")})
	res := mustPull(t, dir, PullOptions{})
	if len(res.Conflicts) != 0 {
		t.Fatalf("conflicts %+v", res.Conflicts)
	}
	if got, want := read(t, dir, repoformat.TemplatesFile), installRecord("apps/b", "apps/m", "apps/z"); got != want {
		t.Errorf("merged record:\n%s\nwant:\n%s", got, want)
	}
}

// To a server from before with_templates, the install record stays here, with
// a warning, and the rest is published; a pull from it leaves the record be.
func TestTheInstallRecordWithAnOlderServer(t *testing.T) {
	srv, url := newServer(t)
	srv.beforeTemplates = true
	record := installRecord("apps/a")
	dir := newRepo(t, map[string]string{"apps/a/x.html": "<html>\n", repoformat.TemplatesFile: record})
	_, said, err := run(t, dir, Options{SetOrg: url}, never(t))
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if got := srv.deployedPaths(); !slices.Equal(got, []string{"apps/a/x.html"}) {
		t.Errorf("deployed %v, want the app alone", got)
	}
	if !strings.Contains(said, "templates_not_published: ") || !strings.Contains(said, "doesn't take the templates install record yet") {
		t.Errorf("said:\n%s", said)
	}

	srv.publishAs("bob@acme.com", map[string]string{"apps/a/x.html": "<html>bob\n"})
	mustPull(t, dir, PullOptions{})
	if got := read(t, dir, repoformat.TemplatesFile); got != record {
		t.Errorf("record after a pull:\n%s\nwant it kept:\n%s", got, record)
	}
}

// An install from a folder on disk is published with the repo, warning that
// it names a path only this machine has.
func TestPublishWarnsOfAnInstallFromAFolderOnDisk(t *testing.T) {
	_, url := newServer(t)
	r := templates.Record{Installs: map[string]templates.Install{
		"apps/mine": {Template: "/home/ann/templates/mine", Parts: templates.Parts{Apps: []string{"x.html"}}, Files: map[string]templates.InstalledFile{"apps/mine/x.html": {Hash: templates.Hash([]byte("mine")), App: "apps/x.html"}}},
	}}
	dir := newRepo(t, map[string]string{"apps/mine/x.html": "<html>\n", repoformat.TemplatesFile: string(r.Format())})
	_, said, err := run(t, dir, Options{SetOrg: url}, never(t))
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if !strings.Contains(said, "template_local_install: ") || !strings.Contains(said, "apps/mine") || !strings.Contains(said, "/home/ann/templates/mine") {
		t.Errorf("said:\n%s", said)
	}
}

package publish

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/cloudapi"
	"github.com/holistics/anfra/shared/repoformat"
)

const ignoreExamples = "ignore:\n  - /examples\n"

// ignoringRepo is a folder that published a.aml and examples/keep.aml to a
// server that takes views, with its settings file as published.
func ignoringRepo(t *testing.T) (srv *server, url, dir, config string) {
	t.Helper()
	srv, url = newServer(t)
	srv.repoConfig, srv.views = &cloudapi.RepoConfigOut{}, true
	dir = newRepo(t, map[string]string{"a.aml": "a\n", "examples/keep.aml": "keep\n"})
	mustPublish(t, dir, Options{SetOrg: url})
	return srv, url, dir, read(t, dir, repoformat.ConfigFile)
}

// Ignoring a published folder removes it from the org with the next publish,
// which names it, and keeps it here. Pulling that deletes a teammate's copy,
// saying why, unless they ignored it already.
func TestIgnoringPublishedFiles(t *testing.T) {
	srv, url, anna, config := ignoringRepo(t)
	ben, carol := newRepo(t, nil), newRepo(t, nil)
	mustPull(t, ben, PullOptions{SetOrg: url})
	mustPull(t, carol, PullOptions{SetOrg: url})

	write(t, anna, map[string]string{repoformat.ConfigFile: config + ignoreExamples})
	if got := status(t, anna).Unpublished; !slices.Contains(got, FileChange{Path: "examples/keep.aml", Change: "deleted"}) {
		t.Errorf("status before publishing: %+v, want the ignored file to be deleted", got)
	}
	_, said, err := run(t, anna, Options{}, never(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"The publish removed 1 file from the org, because .anfra/config.yml ignores it:", "examples/keep.aml"} {
		if !strings.Contains(said, want) {
			t.Errorf("said:\n%s\nwant %q", said, want)
		}
	}
	if got := srv.deployedPaths(); !slices.Equal(got, []string{".anfra/config.yml", "a.aml"}) {
		t.Errorf("deployed %v", got)
	}
	mustPull(t, anna, PullOptions{})
	if got := read(t, anna, "examples/keep.aml"); got != "keep\n" {
		t.Errorf("anna's copy: %q", got)
	}
	if got := status(t, anna); len(got.Unpublished)+len(got.Incoming) != 0 {
		t.Errorf("status after publishing: %+v", got)
	}
	write(t, anna, map[string]string{"a.aml": "a2\n"})
	if _, said, err := run(t, anna, Options{}, never(t)); err != nil || strings.Contains(said, "ignores") {
		t.Errorf("the next publish: %v, said:\n%s", err, said)
	}

	res := mustPull(t, ben, PullOptions{})
	if got := read(t, ben, "examples/keep.aml"); got != "<absent>" {
		t.Errorf("ben's copy: %q", got)
	}
	if want := "Deleted examples/keep.aml from this folder, because the repo now ignores it (.anfra/config.yml)."; !slices.Contains(res.Hints, want) {
		t.Errorf("hints %q, want %q", res.Hints, want)
	}

	write(t, carol, map[string]string{repoformat.ConfigFile: read(t, anna, repoformat.ConfigFile)})
	if res = mustPull(t, carol, PullOptions{}); len(res.Conflicts) != 0 {
		t.Errorf("carol's conflicts: %v", res.Conflicts)
	}
	if got := read(t, carol, "examples/keep.aml") + read(t, carol, "a.aml"); got != "keep\na2\n" {
		t.Errorf("carol's copies: %q", got)
	}
}

// An edited copy of a file that a teammate ignored is a conflict, not deleted.
func TestPullKeepsAnEditedCopyOfAnIgnoredFile(t *testing.T) {
	srv, _, dir, config := ignoringRepo(t)
	srv.publishAs("bob@acme.com", map[string]string{"a.aml": "a\n", repoformat.ConfigFile: config + ignoreExamples})
	write(t, dir, map[string]string{"examples/keep.aml": "edited\n"})
	if res := mustPull(t, dir, PullOptions{}); len(res.Conflicts) == 0 {
		t.Errorf("no conflict: %+v", res)
	}
	if got := read(t, dir, "examples/keep.aml"); !strings.Contains(got, "edited\n") {
		t.Errorf("the edited copy: %q", got)
	}
}

// Until the org drops them, files this folder ignores are pulled as any other:
// a new one comes in, and a different one here is a conflict, never replaced.
func TestPullBringsIgnoredFilesTheOrgHas(t *testing.T) {
	srv, _, dir, config := ignoringRepo(t)
	srv.publishAs("bob@acme.com", map[string]string{"a.aml": "a\n", "examples/keep.aml": "bob's\n", "examples/new.aml": "new\n", "examples/both.aml": "bob's\n", repoformat.ConfigFile: config})
	write(t, dir, map[string]string{repoformat.ConfigFile: config + ignoreExamples, "examples/both.aml": "mine\n"})
	// Ignored, and never on the org: a pull has nothing to say of a symlink there.
	if err := os.Symlink("keep.aml", filepath.Join(dir, "examples", "link.aml")); err != nil {
		t.Log("no symlinks here:", err)
	}
	res := mustPull(t, dir, PullOptions{})
	if got := read(t, dir, "examples/keep.aml") + read(t, dir, "examples/new.aml"); got != "bob's\nnew\n" {
		t.Errorf("pulled %q", got)
	}
	if got := read(t, dir, "examples/both.aml"); len(res.Conflicts) == 0 || !strings.Contains(got, "mine\n") || !strings.Contains(got, "bob's\n") {
		t.Errorf("both.aml %q, conflicts %v: want both versions kept", got, res.Conflicts)
	}
	mustPull(t, dir, PullOptions{Take: "local", Paths: []string{"examples/both.aml"}})
	mustPublish(t, dir, Options{})
	if got := srv.deployedPaths(); !slices.Equal(got, []string{".anfra/config.yml", "a.aml"}) {
		t.Errorf("deployed %v", got)
	}
}

// publish --pull brings in a teammate's new file, then says that it removed it.
func TestPublishPullNamesIgnoredFilesItRemoves(t *testing.T) {
	srv, _, dir, config := ignoringRepo(t)
	srv.publishAs("bob@acme.com", map[string]string{"a.aml": "a\n", "examples/keep.aml": "keep\n", "examples/new.aml": "new\n", repoformat.ConfigFile: config})
	write(t, dir, map[string]string{repoformat.ConfigFile: config + ignoreExamples})
	if _, _, err := run(t, dir, Options{}, never(t)); err == nil || !strings.Contains(err.Error(), "anfra pull") {
		t.Errorf("publish without --pull: %v, want it to ask for a pull", err)
	}
	_, said, err := run(t, dir, Options{Pull: true}, never(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"removed 2 files from the org", "examples/keep.aml", "examples/new.aml"} {
		if !strings.Contains(said, want) {
			t.Errorf("said:\n%s\nwant %q", said, want)
		}
	}
	if got := read(t, dir, "examples/new.aml"); got != "new\n" {
		t.Errorf("new.aml here: %q", got)
	}
}

// A member given only one folder keeps the copies they ignored when it's gone
// from what the server gives them, whether it was removed or taken away: the two
// can look the same. A copy they didn't ignore goes, as access says.
func TestPullKeepsIgnoredFilesOfAFolderNoLongerGiven(t *testing.T) {
	for name, removed := range map[string]bool{"removed": true, "taken away": false} {
		for _, ignored := range []bool{true, false} {
			srv, url := newServer(t)
			srv.repoConfig, srv.views = &cloudapi.RepoConfigOut{}, true
			files := map[string]string{"a.aml": "a\n", "examples/keep.aml": "keep\n", repoformat.ConfigFile: "query: {}\n"}
			srv.publishAs("bob@acme.com", files)
			srv.give("examples", repoformat.ConfigFile)
			carol := newRepo(t, nil)
			mustPull(t, carol, PullOptions{SetOrg: url})
			if ignored {
				write(t, carol, map[string]string{repoformat.ConfigFile: read(t, carol, repoformat.ConfigFile) + ignoreExamples})
			}
			if removed {
				delete(files, "examples/keep.aml")
				srv.publishAs("bob@acme.com", files)
			}
			srv.give(repoformat.ConfigFile)
			want := "<absent>"
			if ignored {
				want = "keep\n"
			}
			mustPull(t, carol, PullOptions{})
			if got := read(t, carol, "examples/keep.aml"); got != want {
				t.Errorf("%s, ignored %v: %q, want %q", name, ignored, got, want)
			}
		}
	}
}

// A file that's only here, and ignored, stops nothing when it can't be read.
func TestAnUnreadableIgnoredFileStopsNothing(t *testing.T) {
	srv, _, dir, config := ignoringRepo(t)
	srv.publishAs("bob@acme.com", map[string]string{"a.aml": "a2\n", "examples/keep.aml": "keep\n", repoformat.ConfigFile: config})
	write(t, dir, map[string]string{repoformat.ConfigFile: config + "ignore:\n  - /scratch\n", "scratch/x.aml": "x"})
	if err := os.Chmod(filepath.Join(dir, "scratch", "x.aml"), 0); err != nil {
		t.Fatal(err)
	}
	status(t, dir)
	mustPull(t, dir, PullOptions{})
	mustPublish(t, dir, Options{})
}

// status lists a file that a publish would remove, also when a teammate added
// the very file that this folder ignores.
func TestStatusListsIgnoredFilesAPublishRemoves(t *testing.T) {
	srv, _, dir, config := ignoringRepo(t)
	srv.publishAs("bob@acme.com", map[string]string{"a.aml": "a\n", "examples/keep.aml": "keep\n", "examples/same.aml": "same\n", repoformat.ConfigFile: config})
	write(t, dir, map[string]string{repoformat.ConfigFile: config + ignoreExamples, "examples/same.aml": "same\n"})
	got := status(t, dir).Unpublished
	for _, p := range []string{"examples/keep.aml", "examples/same.aml"} {
		if !slices.Contains(got, FileChange{Path: p, Change: "deleted"}) {
			t.Errorf("unpublished %+v, want %s deleted", got, p)
		}
	}
}

// Files that a teammate's change to ignore leaves out here are named: they were
// about to be published, and now aren't.
func TestPullNamesFilesItLeavesOut(t *testing.T) {
	const want = "The repo now ignores examples/mine.aml (.anfra/config.yml), so anfra won't publish or load it. The file stays in this folder."
	for _, publishing := range []bool{false, true} {
		srv, _, dir, config := ignoringRepo(t)
		srv.publishAs("anna@acme.com", map[string]string{"a.aml": "a\n", repoformat.ConfigFile: config + ignoreExamples})
		write(t, dir, map[string]string{"examples/mine.aml": "mine\n"})
		var said string
		if publishing {
			var err error
			if _, said, err = run(t, dir, Options{Pull: true}, never(t)); err != nil {
				t.Fatal(err)
			}
		} else {
			said = strings.Join(mustPull(t, dir, PullOptions{}).Hints, "\n")
		}
		if !strings.Contains(said, want) {
			t.Errorf("publishing %v, said:\n%s\nwant %q", publishing, said, want)
		}
		if got := read(t, dir, "examples/mine.aml"); got != "mine\n" {
			t.Errorf("mine.aml: %q", got)
		}
	}
}

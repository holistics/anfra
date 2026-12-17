package publish

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/cloudapi"
	"github.com/holistics/anfra/internal/publish/syncstate"
	"github.com/holistics/anfra/shared/repoformat"
)

// A server that gives each member only the files they may read, and says which
// part of the repo those are (docs/designs/publish.md, Views).

// repoFiles are what bob published: the member may read marketing only, unless
// a test gives more.
var repoFiles = map[string]string{
	"finance/revenue.aml": "revenue\n", "finance/costs.aml": "costs\n",
	"marketing/ads.aml": "ads\n", "marketing/leads.aml": "leads\n",
}

func newViewServer(t *testing.T, readable ...string) (*server, string) {
	t.Helper()
	srv, url := newServer(t)
	srv.views, srv.repoConfig = true, &cloudapi.RepoConfigOut{}
	srv.publishAs("bob@acme.com", repoFiles)
	srv.give(readable...)
	return srv, url
}

// with is repoFiles with some files replaced, or removed with "".
func with(changes map[string]string) map[string]string {
	out := maps.Clone(repoFiles)
	for p, content := range changes {
		if out[p] = content; content == "" {
			delete(out, p)
		}
	}
	return out
}

// published is what the org serves now, but for the settings file, which the
// folder's own org.url changes.
func published(srv *server) map[string]string {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	out := map[string]string{}
	for _, f := range srv.deployed {
		out[f.Path] = string(srv.blobs[f.OID])
	}
	delete(out, repoformat.ConfigFile)
	return out
}

func mustPublish(t *testing.T, dir string, o Options) {
	t.Helper()
	if _, said, err := run(t, dir, o, never(t)); err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
}

func changesOf(res PullResult) map[string]string {
	out := map[string]string{}
	for _, c := range res.Changes {
		out[c.Path] = c.Change
	}
	return out
}

// A pull gives part of the repo and says so, and a publish from it changes that
// part alone: what it deletes there is deleted, and the rest is kept.
func TestPullAndPublishPartOfTheRepo(t *testing.T) {
	srv, url := newViewServer(t, "marketing")
	dir := newRepo(t, nil)
	res := mustPull(t, dir, PullOptions{SetOrg: url})
	if read(t, dir, "marketing/ads.aml") != "ads\n" || read(t, dir, "finance/revenue.aml") != "<absent>" {
		t.Error("want marketing's files alone")
	}
	hints := strings.Join(res.Hints, " ")
	if !strings.Contains(hints, "You can read only part of the repo") || strings.Contains(hints, "finance") {
		t.Errorf("hints %v", res.Hints)
	}
	if res := mustPull(t, dir, PullOptions{}); !strings.Contains(res.Message, "already has everything you can read on") {
		t.Errorf("%s", res.Message)
	}
	if err := os.Remove(filepath.Join(dir, "marketing", "leads.aml")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, map[string]string{"marketing/ads.aml": "ads 2\n"})
	mustPublish(t, dir, Options{})
	if got, want := published(srv), with(map[string]string{"marketing/ads.aml": "ads 2\n", "marketing/leads.aml": ""}); !maps.Equal(got, want) {
		t.Errorf("published %v, want %v", got, want)
	}
	// And again, from what the publish recorded.
	write(t, dir, map[string]string{"marketing/ads.aml": "ads 3\n"})
	mustPublish(t, dir, Options{})
	if got := published(srv); got["marketing/ads.aml"] != "ads 3\n" || got["finance/costs.aml"] != "costs\n" {
		t.Errorf("published %v", got)
	}
}

// A folder the member was given arrives with the next pull, whether or not
// someone published since.
func TestPullAFolderGivenSince(t *testing.T) {
	for _, published := range []bool{false, true} {
		srv, url := newViewServer(t, "marketing")
		dir := newRepo(t, nil)
		mustPull(t, dir, PullOptions{SetOrg: url})
		srv.give("finance", "marketing")
		if published {
			srv.publishAs("bob@acme.com", with(map[string]string{"marketing/ads.aml": "ads 2\n"}))
		}
		res := mustPull(t, dir, PullOptions{})
		want := map[string]string{"finance/revenue.aml": "added", "finance/costs.aml": "added"}
		if published {
			want["marketing/ads.aml"] = "updated"
		}
		if got := changesOf(res); !maps.Equal(got, want) || len(res.Conflicts) != 0 {
			t.Errorf("published since: %v: changes %v, want %v; conflicts %v", published, got, want, res.Conflicts)
		}
		if strings.Contains(res.Message, "Nobody has published") == published {
			t.Errorf("published since: %v: %s", published, res.Message)
		}
	}
}

// A publish keeps a folder the member was given since they pulled: the folder
// here never had it, so it isn't one they deleted.
func TestPublishKeepsAFolderGivenSince(t *testing.T) {
	srv, url := newViewServer(t, "marketing")
	dir := newRepo(t, nil)
	mustPull(t, dir, PullOptions{SetOrg: url})
	srv.give("finance", "marketing")
	write(t, dir, map[string]string{"marketing/ads.aml": "ads 2\n"})
	mustPublish(t, dir, Options{})
	if got, want := published(srv), with(map[string]string{"marketing/ads.aml": "ads 2\n"}); !maps.Equal(got, want) {
		t.Errorf("published %v, want %v", got, want)
	}
	// The folder still arrives with the next pull.
	if got := changesOf(mustPull(t, dir, PullOptions{})); len(got) != 2 || got["finance/costs.aml"] != "added" {
		t.Errorf("changes %v", got)
	}
}

// A folder the member lost goes: the files they didn't edit are deleted, and
// one they edited is a conflict that says why, without the base's content.
func TestPullAFolderTakenAway(t *testing.T) {
	srv, url := newViewServer(t, "finance", "marketing")
	dir := newRepo(t, nil)
	mustPull(t, dir, PullOptions{SetOrg: url})
	write(t, dir, map[string]string{"finance/costs.aml": "my costs\n"})
	srv.give("marketing")

	st := status(t, dir)
	if !strings.Contains(st.Message, "What you can read on") || len(st.Incoming) != 2 {
		t.Errorf("status %+v", st)
	}
	res := mustPull(t, dir, PullOptions{})
	if got := changesOf(res); !maps.Equal(got, map[string]string{"finance/revenue.aml": "deleted"}) {
		t.Errorf("changes %v", got)
	}
	if hints := strings.Join(res.Hints, " "); !strings.Contains(hints, "1 file was deleted from this folder because you can no longer read it") {
		t.Errorf("hints %v", res.Hints)
	}
	cs := res.Conflicts["modify_delete"]
	if len(cs) != 1 || cs[0].Message != "You changed finance/costs.aml, and you can no longer read it on the org." {
		t.Fatalf("conflicts %+v", res.Conflicts)
	}
	got := read(t, dir, "finance/costs.aml")
	if !strings.Contains(got, "my costs\n") || strings.Contains(got, "\ncosts\n") {
		t.Errorf("the conflict:\n%s", got)
	}
	// Taking the org's side deletes it, and the folder is then up to date.
	mustPull(t, dir, PullOptions{Take: "org", Paths: []string{"finance/costs.aml"}})
	if read(t, dir, "finance/costs.aml") != "<absent>" {
		t.Error("the file is still here")
	}
	if res := mustPull(t, dir, PullOptions{}); !strings.Contains(res.Message, "already has everything") {
		t.Errorf("%s", res.Message)
	}
	write(t, dir, map[string]string{"marketing/ads.aml": "ads 2\n"})
	mustPublish(t, dir, Options{})
	if got := published(srv); got["finance/costs.aml"] != "costs\n" || got["marketing/ads.aml"] != "ads 2\n" {
		t.Errorf("published %v", got)
	}
}

// One folder given and another taken away, with no publish between, arrive in
// one pull.
func TestPullAFolderGivenAndAnotherTakenAway(t *testing.T) {
	srv, url := newViewServer(t, "marketing")
	dir := newRepo(t, nil)
	mustPull(t, dir, PullOptions{SetOrg: url})
	write(t, dir, map[string]string{"marketing/ads.aml": "my ads\n"})
	srv.give("finance")
	res := mustPull(t, dir, PullOptions{})
	want := map[string]string{"finance/revenue.aml": "added", "finance/costs.aml": "added", "marketing/leads.aml": "deleted"}
	if got := changesOf(res); !maps.Equal(got, want) || len(res.Conflicts["modify_delete"]) != 1 {
		t.Errorf("changes %v, conflicts %v", got, res.Conflicts)
	}
	mustPull(t, dir, PullOptions{Abort: true})
	if read(t, dir, "marketing/ads.aml") != "my ads\n" || read(t, dir, "marketing/leads.aml") != "leads\n" || read(t, dir, "finance/costs.aml") != "<absent>" {
		t.Error("the pull wasn't undone")
	}
}

// A file published where the member can't read stays here: the server doesn't
// list it, which doesn't mean they lost it.
func TestAFilePublishedOutsideTheViewStays(t *testing.T) {
	srv, url := newViewServer(t, "marketing")
	dir := newRepo(t, nil)
	mustPull(t, dir, PullOptions{SetOrg: url})
	write(t, dir, map[string]string{"finance/mine.aml": "mine\n"})
	mustPublish(t, dir, Options{})
	if published(srv)["finance/mine.aml"] != "mine\n" {
		t.Fatal("not published")
	}
	srv.publishAs("bob@acme.com", with(map[string]string{"finance/mine.aml": "mine\n", "marketing/ads.aml": "ads 2\n", repoformat.ConfigFile: read(t, dir, repoformat.ConfigFile)}))
	if got := changesOf(mustPull(t, dir, PullOptions{})); !maps.Equal(got, map[string]string{"marketing/ads.aml": "updated"}) {
		t.Errorf("changes %v", got)
	}
	if read(t, dir, "finance/mine.aml") != "mine\n" {
		t.Error("the file is gone")
	}
}

// A file published outside the view can't be changed from here: the org's
// version may be another by now, which this member can't see. Given the folder,
// they pull that version, and can.
func TestChangingAFileOutsideTheView(t *testing.T) {
	srv, url := newViewServer(t, "marketing")
	dir := newRepo(t, nil)
	mustPull(t, dir, PullOptions{SetOrg: url})
	write(t, dir, map[string]string{"finance/mine.aml": "mine\n"})
	mustPublish(t, dir, Options{})
	write(t, dir, map[string]string{"finance/mine.aml": "mine 2\n"})
	if _, _, err := run(t, dir, Options{}, never(t)); !cloudapi.IsCode(err, "files_not_pulled") {
		t.Errorf("%v, want files_not_pulled", err)
	}
	srv.give("finance", "marketing")
	if res := mustPull(t, dir, PullOptions{}); len(res.Conflicts["add_add"]) != 1 {
		t.Errorf("conflicts %v", res.Conflicts)
	}
	mustPull(t, dir, PullOptions{Take: "local", Paths: []string{"finance/mine.aml"}})
	mustPublish(t, dir, Options{})
	if got := published(srv); got["finance/mine.aml"] != "mine 2\n" || got["finance/costs.aml"] != "costs\n" {
		t.Errorf("published %v", got)
	}
}

// A folder an older anfra pulled has no record of what it was given. It carries
// on for a member who can read the whole repo, and asks anyone else to start a
// new folder, changing nothing.
func TestACopyFromBeforeViews(t *testing.T) {
	for _, whole := range []bool{true, false} {
		srv, url := newViewServer(t, "marketing")
		srv.mu.Lock()
		srv.readable = nil
		srv.mu.Unlock()
		dir := newRepo(t, nil)
		mustPull(t, dir, PullOptions{SetOrg: url})
		forgetCopy(t, dir, url)
		if !whole {
			srv.give("marketing")
		}
		write(t, dir, map[string]string{"marketing/ads.aml": "ads 2\n"})
		_, _, publishErr := run(t, dir, Options{}, never(t))
		if whole {
			if publishErr != nil || !slices.Equal(srv.sent, syncstate.View{""}) || syncOf(t, dir, url).Copy == nil {
				t.Errorf("whole: %v, sent %q", publishErr, srv.sent)
			}
			continue
		}
		_, pullErr := pull(t, dir, PullOptions{})
		for _, err := range []error{publishErr, pullErr} {
			if err == nil || !strings.Contains(err.Error(), "Pull into a new folder") {
				t.Errorf("part: %v", err)
			}
		}
		if read(t, dir, "finance/costs.aml") != "costs\n" || !maps.Equal(published(srv), repoFiles) {
			t.Error("part: something changed")
		}
	}
}

// A folder pulled from a server from before views holds the whole repo, and is
// recorded so: when the server takes them, the folder carries on.
func TestServerUpgradedToViews(t *testing.T) {
	srv, url := newViewServer(t)
	srv.views, srv.readable = false, nil
	dir := newRepo(t, nil)
	mustPull(t, dir, PullOptions{SetOrg: url})
	write(t, dir, map[string]string{"marketing/ads.aml": "ads 2\n"})
	mustPublish(t, dir, Options{}) // without a view, which that server refuses
	srv.views = true
	srv.give("marketing")
	res := mustPull(t, dir, PullOptions{})
	if got := changesOf(res); !maps.Equal(got, map[string]string{"finance/revenue.aml": "deleted", "finance/costs.aml": "deleted"}) {
		t.Errorf("changes %v", got)
	}
}

// forgetCopy leaves the sync state as an anfra from before views wrote it.
func forgetCopy(t *testing.T, dir, url string) {
	t.Helper()
	f := syncstate.For(dir)
	s, err := f.Load()
	if err != nil {
		t.Fatal(err)
	}
	s[url].Copy = nil
	if err := f.Save(s); err != nil {
		t.Fatal(err)
	}
}

package publish

import (
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/cloudapi"
	"github.com/holistics/anfra/shared/repoformat"
)

// When the org's server has another version of the rule for which files make up
// a repo, publish, pull and publish status stop at the first call, saying which
// side to update.
func TestFilesVersionsMustMatch(t *testing.T) {
	for name, c := range map[string]struct {
		theirs int
		want   []string
	}{
		"an older server": {0, []string{"this anfra needs a newer anfra Cloud", "ANFRA_VERSION", lastVersionWithOlderFiles}},
		"a newer server":  {repoformat.FilesVersion + 1, []string{"Run `anfra update`, then try again."}},
	} {
		t.Run(name, func(t *testing.T) {
			srv, url := newServer(t)
			srv.publishAs("bob@acme.com", map[string]string{"b.aml": "b"})
			srv.filesVersion = c.theirs
			dir := newRepo(t, map[string]string{"a.aml": "a", repoformat.ConfigFile: "org:\n  url: " + url + "\n"})
			_, _, published := run(t, dir, Options{}, never(t))
			_, pulled := pull(t, dir, PullOptions{})
			env, _, _ := testEnv(nil)
			_, compared := Status(t.Context(), dir, env)
			for what, err := range map[string]error{"publish": published, "pull": pulled, "status": compared} {
				if err == nil {
					t.Errorf("%s didn't stop", what)
					continue
				}
				for _, want := range c.want {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("%s: %v\nwant %q", what, err, want)
					}
				}
			}
			if want := []string{cloudapi.OpStatus, cloudapi.OpStatus, cloudapi.OpStatus}; !slices.Equal(srv.ops, want) {
				t.Errorf("called %v, want %v only", srv.ops, want)
			}
			if got := read(t, dir, "b.aml"); got != "<absent>" {
				t.Errorf("pull wrote b.aml: %q", got)
			}
		})
	}
}

// Resolving a conflict with the org's version reads from the org, so it checks
// the version too.
func TestTakeChecksTheFilesVersion(t *testing.T) {
	srv, url := newServer(t)
	srv.publishAs("bob@acme.com", map[string]string{"a.aml": "org\n"})
	dir := newRepo(t, map[string]string{"a.aml": "mine\n"})
	if res := mustPull(t, dir, PullOptions{SetOrg: url}); len(res.Conflicts) == 0 {
		t.Fatal("no conflict to resolve")
	}
	before := read(t, dir, "a.aml")
	srv.filesVersion = repoformat.FilesVersion + 1
	if _, err := pull(t, dir, PullOptions{Take: "org", Paths: []string{"a.aml"}}); err == nil || !strings.Contains(err.Error(), "Run `anfra update`") {
		t.Errorf("take org: %v", err)
	}
	if got := read(t, dir, "a.aml"); got != before {
		t.Errorf("a.aml changed: %q", got)
	}
}

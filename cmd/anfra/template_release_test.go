package main

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/sidecartest"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

const releaseID = "acme/anfra-templates"

// gitOut is git's output in dir, trimmed.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// withOrigin makes repo a git repo on main, every file committed, pushed
// to a local bare repo as its origin, which it returns.
func withOrigin(t *testing.T, repo string) string {
	t.Helper()
	origin := t.TempDir()
	gitIn(t, origin, "init", "-q", "--bare", "-b", "main")
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "config", "user.name", "t")
	gitIn(t, repo, "config", "user.email", "t@example.com")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "templates")
	gitIn(t, repo, "remote", "add", "origin", origin)
	gitIn(t, repo, "push", "-q", "-u", "origin", "main")
	return origin
}

// githubAPI stands in for GitHub's REST API: it creates releases and takes
// their assets, recording each call, and fails an upload when failUpload.
type githubAPI struct {
	t          *testing.T
	origin     string
	failUpload bool
	mu         sync.Mutex
	calls      []string
	assets     map[string][]byte
	// mainAtUpload is the subject of origin's main when an asset came.
	mainAtUpload string
	// atUpload, when set, runs when an asset comes.
	atUpload func()
}

func serveGitHubAPI(t *testing.T, origin string, failUpload bool) *githubAPI {
	t.Helper()
	api := &githubAPI{t: t, origin: origin, failUpload: failUpload, assets: map[string][]byte{}}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.mu.Lock()
		defer api.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/"+releaseID+"/releases":
			var in struct {
				Tag string `json:"tag_name"`
			}
			if err := jsonkit.Unmarshal(body, &in); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			// GitHub would make the tag itself: it must be on origin already.
			if _, err := git(api.origin, "rev-parse", "--verify", "refs/tags/"+in.Tag); err != nil {
				http.Error(w, `{"message":"no such tag"}`, http.StatusUnprocessableEntity)
				return
			}
			api.calls = append(api.calls, "release "+in.Tag)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"html_url":"https://github.com/` + releaseID + `/releases/tag/x","upload_url":"` + srv.URL + `/uploads/1/assets{?name,label}"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/uploads/1/assets":
			name := r.URL.Query().Get("name")
			api.calls = append(api.calls, "upload "+name)
			api.mainAtUpload, _ = git(api.origin, "log", "-1", "--format=%s", "main")
			if api.atUpload != nil {
				api.atUpload()
			}
			if api.failUpload {
				http.Error(w, `{"message":"Server Error"}`, http.StatusBadGateway)
				return
			}
			api.assets[name] = body
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	saved := templateGitHubAPIURL
	templateGitHubAPIURL = srv.URL
	t.Cleanup(func() { templateGitHubAPIURL = saved })
	t.Setenv("GITHUB_TOKEN", "test-token")
	return api
}

// releaseRepo is the published fixture, with its data, in a git repo
// pushed to a local bare origin, which it returns.
func releaseRepo(t *testing.T) (string, string) {
	t.Helper()
	repo := publishedRepo(t)
	return repo, withOrigin(t, repo)
}

// originIndex is the index.json origin holds at rev.
func originIndex(t *testing.T, origin, rev string) templates.Index {
	t.Helper()
	var idx templates.Index
	if err := jsonkit.Unmarshal([]byte(gitOut(t, origin, "show", rev+":index.json")), &idx); err != nil {
		t.Fatal(err)
	}
	return idx
}

func TestTemplateReleasePublishesInOrder(t *testing.T) {
	repo, origin := releaseRepo(t)
	gitIn(t, repo, "tag", overview+"@1.0.0")
	gitIn(t, repo, "push", "-q", "origin", overview+"@1.0.0")
	api := serveGitHubAPI(t, origin, false)

	stdout, stderr, code := anfra(t, "template", "release", overview, "--bump", "minor", "--yes", "--id", releaseID, "--json")
	if code != 0 {
		t.Fatalf("release failed: %s", stderr)
	}
	const tag = overview + "@1.1.0"
	asset := overview + "_v1.1.0.tar.gz"
	if strings.Join(api.calls, ", ") != "release "+tag+", upload "+asset {
		t.Errorf("the GitHub API got %v", api.calls)
	}
	if api.mainAtUpload != "templates" {
		t.Errorf("origin's main was at %q when the asset came, so its index.json listed a tarball that wasn't uploaded", api.mainAtUpload)
	}
	var res templateReleaseResult
	if err := jsonkit.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatal(err)
	}
	if res.Tag != tag {
		t.Errorf("result %+v", res)
	}

	if got := gitOut(t, origin, "log", "--format=%s", "main"); got != tag+"\ntemplates" {
		t.Errorf("origin's main is\n%s\nwant the release as one commit", got)
	}
	if gitOut(t, origin, "rev-parse", tag+"^{commit}") != gitOut(t, origin, "rev-parse", "main") {
		t.Error("the tag isn't the release's commit")
	}
	if got := gitOut(t, origin, "show", "--format=", "--name-only", "main"); got != overview+"/anfra-template.json\nindex.json" {
		t.Errorf("the release's commit changes\n%s", got)
	}
	var m templates.Manifest
	if err := jsonkit.Unmarshal([]byte(gitOut(t, origin, "show", tag+":"+overview+"/anfra-template.json")), &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.1.0" {
		t.Errorf("the release's manifest has version %s", m.Version)
	}
	e := originIndex(t, origin, tag).Templates[releaseID+"/"+overview]
	latest := e.Releases[len(e.Releases)-1]
	released, err := templates.ReadTemplate(os.DirFS(repo), overview)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := released.FilesHash()
	if e.Latest != "1.1.0" || err != nil || latest.Hash != hash || !strings.HasSuffix(latest.Tarball, "/releases/download/"+tag+"/"+asset) {
		t.Errorf("the index at the tag lists %+v; the released files hash to %s (%v)", e, hash, err)
	}
	if err := templates.CheckTarball(api.assets[asset], overview, latest.Hash); err != nil {
		t.Errorf("the asset uploaded isn't the release the index lists: %v", err)
	}
	if status := gitOut(t, repo, "status", "--porcelain"); status != "" {
		t.Errorf("release left changes:\n%s", status)
	}

	// The index.json the release committed is the one index builds again.
	if _, stderr, code := anfra(t, "template", "index", ".", "--id", releaseID); code != 0 {
		t.Fatalf("index failed: %s", stderr)
	}
	if status := gitOut(t, repo, "status", "--porcelain"); status != "" {
		t.Errorf("index, run after the release, changes:\n%s", gitOut(t, repo, "diff"))
	}
}

// A version that is no longer the latest installs as its own release
// describes it, from the index.json its release committed at its tag.
func TestTemplateAddOfAnOlderReleaseReadsTheIndexAtItsTag(t *testing.T) {
	sidecartest.NeedCanal(t)
	repo, origin := releaseRepo(t)
	api := serveGitHubAPI(t, origin, false)
	release := func(version string) {
		t.Helper()
		if _, stderr, code := anfra(t, "template", "release", overview, version, "--yes", "--id", releaseID); code != 0 {
			t.Fatalf("release %s failed: %s", version, stderr)
		}
	}
	release("1.1.0")
	// 1.2.0 drops the refunds app, and with it the fields only that app uses.
	gitIn(t, repo, "rm", "-q", overview+"/apps/refunds.html")
	manifest := filepath.Join(repo, overview, "anfra-template.json")
	write(t, manifest, strings.Replace(readFile(t, repo, overview+"/anfra-template.json"), `, "apps/refunds.html"`, "", 1))
	gitIn(t, repo, "commit", "-q", "-am", "drop refunds")
	gitIn(t, repo, "push", "-q", "origin", "main")
	release("1.2.0")

	const id = releaseID + "/" + overview
	served := map[string][]byte{"/" + releaseID + "/HEAD/index.json": []byte(gitOut(t, origin, "show", "main:index.json"))}
	for _, version := range []string{"1.1.0", "1.2.0"} {
		tag := overview + "@" + version
		asset := overview + "_v" + version + ".tar.gz"
		served["/"+releaseID+"/refs/tags/"+tag+"/index.json"] = []byte(gitOut(t, origin, "show", tag+":index.json"))
		served["/"+releaseID+"/releases/download/"+tag+"/"+asset] = api.assets[asset]
	}
	serveGitHub(t, served)

	fetch := func(version string) templates.Template {
		t.Helper()
		tpl, err := newTemplateFetcher().Fetch(t.Context(), templates.Ref{ID: id, Version: version})
		if err != nil {
			t.Fatalf("fetch %s: %v", version, err)
		}
		return tpl
	}
	old, latest := fetch("1.1.0"), fetch("")
	const onlyInRefunds = "apps/refunds.html"
	oldEntry, latestEntry := originIndex(t, origin, overview+"@1.1.0").Templates[id], originIndex(t, origin, "main").Templates[id]
	if _, ok := old.Files[onlyInRefunds]; !ok || latest.Version != "1.2.0" || latest.Files[onlyInRefunds] != nil {
		t.Fatalf("1.1.0 holds %v, and the latest, %s, holds %v", slices.Sorted(maps.Keys(old.Files)), latest.Version, slices.Sorted(maps.Keys(latest.Files)))
	}
	if len(oldEntry.Fields) <= len(latestEntry.Fields) {
		t.Fatalf("the test needs 1.1.0 to use fields 1.2.0 doesn't: %d and %d", len(oldEntry.Fields), len(latestEntry.Fields))
	}
	if !old.Described || !maps.EqualFunc(old.Fields, oldEntry.Fields, func(a, b templates.Field) bool { return a.Kind == b.Kind && a.Type == b.Type }) {
		t.Errorf("1.1.0 is described with the fields %v, want its own release's, %v", slices.Sorted(maps.Keys(old.Fields)), slices.Sorted(maps.Keys(oldEntry.Fields)))
	}
	if !maps.EqualFunc(latest.Fields, latestEntry.Fields, func(a, b templates.Field) bool { return a.Kind == b.Kind }) {
		t.Errorf("the latest is described with the fields %v", slices.Sorted(maps.Keys(latest.Fields)))
	}

	data := t.TempDir()
	if _, err := initRepo(t.Context(), data, initOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(data)
	if _, stderr, code := anfra(t, "template", "add", id+"@1.1.0", "--untrusted", "--modeling", "--data", "--yes"); code != 0 {
		t.Fatalf("add of 1.1.0 failed: %s", stderr)
	}
	block, issue := templates.ReadAppBlock([]byte(readFile(t, data, "apps/"+overview+"/refunds.html")))
	if commit := gitOut(t, origin, "rev-parse", overview+"@1.1.0^{commit}"); issue != nil || block == nil || block.Version != "1.1.0" || block.Commit != commit {
		t.Errorf("installed %+v (%v), want 1.1.0 at its tag's commit, %s", block, issue, commit)
	}
}

func TestTemplateReleaseSaysWhatsLeftWhenTheUploadFails(t *testing.T) {
	repo, origin := releaseRepo(t)
	serveGitHubAPI(t, origin, true)
	const tag = overview + "@0.2.0"
	_, stderr, code := anfra(t, "template", "release", overview, "0.2.0", "--yes", "--id", releaseID)
	if code == 0 {
		t.Fatal("release passed with the upload failing")
	}
	for _, want := range []string{"upload", "Done", "Left", "--tarballs", "git push origin main"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("release's failure doesn't say %s:\n%s", want, stderr)
		}
	}
	if got := gitOut(t, origin, "log", "-1", "--format=%s", "main"); got != "templates" {
		t.Errorf("origin's main is at %q, so its index.json lists a tarball that isn't uploaded", got)
	}
	if gitOut(t, origin, "rev-parse", tag+"^{commit}") != gitOut(t, repo, "rev-parse", "HEAD") {
		t.Error("the tag on origin isn't the release's commit, which the checkout holds")
	}

	// What the failure says to run finishes the release.
	tarballs := t.TempDir()
	if _, stderr, code := anfra(t, "template", "index", ".", "--id", releaseID, "--tarballs", tarballs); code != 0 {
		t.Fatalf("index failed: %s", stderr)
	}
	if status := gitOut(t, repo, "status", "--porcelain"); status != "" {
		t.Errorf("index changes the release's commit:\n%s", status)
	}
	tarball, err := os.ReadFile(filepath.Join(tarballs, overview+"_v0.2.0.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	e := originIndex(t, repo, "HEAD").Templates[releaseID+"/"+overview]
	if err := templates.CheckTarball(tarball, overview, e.Releases[len(e.Releases)-1].Hash); err != nil {
		t.Errorf("the tarball index writes isn't the release the index lists: %v", err)
	}
	gitIn(t, repo, "push", "-q", "origin", "main")
	if gitOut(t, origin, "rev-parse", "main") != gitOut(t, origin, "rev-parse", tag+"^{commit}") {
		t.Error("the push left origin's main off the tag")
	}
}

// Someone pushes to origin's main while the release runs, so its last step,
// the push of its commit, is refused.
func TestTemplateReleaseSaysHowToFinishWhenOriginMoved(t *testing.T) {
	repo, origin := releaseRepo(t)
	api := serveGitHubAPI(t, origin, false)
	api.atUpload = func() {
		other := t.TempDir()
		gitIn(t, other, "clone", "-q", origin, ".")
		gitIn(t, other, "config", "user.name", "t")
		gitIn(t, other, "config", "user.email", "t@example.com")
		gitIn(t, other, "commit", "-q", "--allow-empty", "-m", "elsewhere")
		gitIn(t, other, "push", "-q", "origin", "main")
	}
	const tag = overview + "@0.2.0"
	asset := overview + "_v0.2.0.tar.gz"
	_, stderr, code := anfra(t, "template", "release", overview, "0.2.0", "--yes", "--id", releaseID)
	if code == 0 {
		t.Fatal("release passed with origin's main moved under it")
	}
	for _, want := range []string{"Done", "create the GitHub Release", "Left", "push the commit to origin's main", "git pull --no-rebase origin main", "git push origin main"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("release's failure doesn't say %s:\n%s", want, stderr)
		}
	}
	if api.assets[asset] == nil || gitOut(t, origin, "log", "-1", "--format=%s", "main") != "elsewhere" {
		t.Fatalf("the asset is uploaded: %v, and origin's main is at %q", api.assets[asset] != nil, gitOut(t, origin, "log", "-1", "--format=%s", "main"))
	}

	// What the failure says to run finishes the release.
	gitIn(t, repo, "pull", "-q", "--no-rebase", "--no-edit", "origin", "main")
	gitIn(t, repo, "push", "-q", "origin", "main")
	if _, err := git(origin, "merge-base", "--is-ancestor", tag, "main"); err != nil {
		t.Errorf("origin's main doesn't hold the tag's commit: %v", err)
	}
	e := originIndex(t, origin, "main").Templates[releaseID+"/"+overview]
	if e.Latest != "0.2.0" || templates.CheckTarball(api.assets[asset], overview, e.Releases[len(e.Releases)-1].Hash) != nil {
		t.Errorf("origin's index lists %+v, which isn't the asset uploaded", e)
	}
}

func TestTemplateReleaseRefuses(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	repo := t.TempDir()
	write(t, filepath.Join(repo, "featured.json"), "[]\n")
	write(t, filepath.Join(repo, "shop", "anfra-template.json"), `{"title": "Shop", "version": "1.0.0"}`+"\n")
	origin := withOrigin(t, repo)
	gitIn(t, repo, "tag", "shop@1.0.0")
	gitIn(t, repo, "push", "-q", "origin", "shop@1.0.0")
	t.Chdir(repo)
	t.Setenv("GITHUB_TOKEN", "test-token")

	refuses := func(name, want string, args ...string) {
		t.Helper()
		_, stderr, code := anfra(t, append([]string{"template", "release", "--id", releaseID}, args...)...)
		if code == 0 {
			t.Errorf("%s: release passed", name)
		} else if !strings.Contains(stderr, want) {
			t.Errorf("%s: release says %s, want %q", name, stderr, want)
		}
		if tags := gitOut(t, repo, "tag", "--list"); tags != "shop@1.0.0" {
			t.Errorf("%s: release tagged %s", name, tags)
		}
	}

	write(t, filepath.Join(repo, "shop", "draft.txt"), "x")
	refuses("a dirty tree", "Commit", "shop", "--bump", "patch", "--yes")
	if err := os.Remove(filepath.Join(repo, "shop", "draft.txt")); err != nil {
		t.Fatal(err)
	}

	gitIn(t, repo, "switch", "-q", "-c", "work")
	refuses("another branch", "git switch main", "shop", "--bump", "patch", "--yes")
	gitIn(t, repo, "switch", "-q", "main")

	other := t.TempDir()
	gitIn(t, other, "clone", "-q", origin, ".")
	gitIn(t, other, "commit", "-q", "--allow-empty", "-m", "elsewhere")
	gitIn(t, other, "push", "-q", "origin", "main")
	refuses("a checkout behind origin", "origin/main", "shop", "--bump", "patch", "--yes")
	gitIn(t, repo, "pull", "-q", "--ff-only")

	refuses("an existing tag", "shop@1.0.0 exists", "shop", "1.0.0", "--yes")
	refuses("a version not above the latest", "above 1.0.0", "shop", "0.9.0", "--yes")
	refuses("a version that isn't one", "1.1", "shop", "1.1", "--yes")
	refuses("--non-interactive without a version", "--bump", "shop", "--non-interactive", "--yes")
	refuses("--non-interactive without --yes", "--yes", "shop", "--bump", "patch", "--non-interactive")

	// gh, if installed, has no login to give a token from.
	for _, name := range []string{"GITHUB_TOKEN", "GH_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
		t.Setenv(name, "")
	}
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	refuses("no token", "GITHUB_TOKEN", "shop", "--bump", "patch", "--yes")
}

func TestManifestWithVersionSetsOnlyTheTopLevelKey(t *testing.T) {
	manifest := `{
  "title": "Shop",
  "fields": { "revenue": { "description": "Revenue", "version": "keep" } },
  "version" : "0.0.0",
  "apps": []
}
`
	got, err := manifestWithVersion([]byte(manifest), "0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(manifest, `"version" : "0.0.0"`, `"version" : "0.0.1"`, 1); string(got) != want {
		t.Errorf("the manifest is\n%s", got)
	}
	if _, err := manifestWithVersion([]byte(`{"fields": {"x": {"version": "1"}}}`), "0.0.1"); err == nil {
		t.Error("a manifest with no top-level version got one")
	}
}

func TestTemplateReleaseAfterAFailedPushSaysHowToUndoIt(t *testing.T) {
	_, origin := releaseRepo(t)
	serveGitHubAPI(t, origin, false)
	write(t, filepath.Join(origin, "hooks", "pre-receive"), "#!/bin/sh\necho 'pushes are off' >&2\nexit 1\n")
	if err := os.Chmod(filepath.Join(origin, "hooks", "pre-receive"), 0o755); err != nil { //nolint:gosec // G302: a hook runs
		t.Fatal(err)
	}
	const tag = overview + "@0.2.0"
	_, stderr, code := anfra(t, "template", "release", overview, "0.2.0", "--yes", "--id", releaseID)
	if code == 0 {
		t.Fatal("release passed with origin refusing the push")
	}
	for _, want := range []string{"Done", "Left", "git tag -d " + tag, "git reset --hard origin/main"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("release's failure doesn't say %s:\n%s", want, stderr)
		}
	}

	_, stderr, code = anfra(t, "template", "release", overview, "--bump", "patch", "--yes", "--id", releaseID)
	if code == 0 {
		t.Fatal("a rerun released over the local tag")
	}
	if strings.Contains(stderr, "released already") || !strings.Contains(stderr, "git tag -d "+tag) || !strings.Contains(stderr, "isn't on origin") {
		t.Errorf("a rerun says:\n%s", stderr)
	}
}

func TestTemplateReleaseFirstPatchIsZeroZeroOne(t *testing.T) {
	repo := publishedRepo(t)
	manifest := filepath.Join(repo, overview, "anfra-template.json")
	write(t, manifest, strings.Replace(readFile(t, repo, overview+"/anfra-template.json"), `"version": "1.0.0"`, `"version": "0.0.0"`, 1))
	origin := withOrigin(t, repo)
	serveGitHubAPI(t, origin, false)
	if _, stderr, code := anfra(t, "template", "release", overview, "--bump", "patch", "--yes", "--id", releaseID); code != 0 {
		t.Fatalf("release failed: %s", stderr)
	}
	if got := gitOut(t, origin, "tag", "--list"); got != overview+"@0.0.1" {
		t.Errorf("origin's tags are %s", got)
	}
}

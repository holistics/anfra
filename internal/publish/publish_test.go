package publish

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/holistics/anfra/internal/publish/workdir"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/cliui"
	"github.com/holistics/anfra/internal/cloudapi"
	"github.com/holistics/anfra/internal/publish/syncstate"
	"github.com/holistics/anfra/internal/repoconfig"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/repoformat"
)

// write creates files under dir, path to content.
func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	base := []string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}
	cmd := exec.Command("git", append(base, args...)...) //nolint:gosec // G204: a test's own git, on its own folder
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
}

// A publish carries the repo's .aml files and Data Apps, wherever they are in
// the folder, and nothing else: not .anfra/ (credentials), not a .env, notes or
// build output beside the repo, not dot-folders nor node_modules. .gitignore
// plays no part, in git or not.
func TestSelectFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"models/orders.aml":               "o",
		"datasets/sales.aml":              "d",
		"nested/deep/x.AML":               "x",
		"apps/dash/index.html":            "<html>",
		"apps/dash/data/rows.json":        "[]",
		"apps/dash/node_modules/lib/i.js": "js",
		".anfra/data_sources.yml":         "password: hunter2",
		".anfra/config.yml":               "org:\n  url: https://bi.example.com/o/acme\n",
		".env":                            "TOKEN=x",
		".gitignore":                      "models/\n", // says nothing about publishing
		".git/config":                     "[core]",
		".hidden/draft.aml":               "h",
		".holistics/settings/tags.aml":    "t",
		".holistics/notes.md":             "n",
		".claude/worktrees/fix/a.aml":     "w",
		"README.md":                       "readme",
		"build/out.js":                    "b",
	})
	tree, err := readFolder(dir, verbPublish)
	if err != nil {
		t.Fatal(err)
	}
	got := tree.Paths()
	want := []string{".anfra/config.yml", ".holistics/settings/tags.aml", "apps/dash/data/rows.json", "apps/dash/index.html", "datasets/sales.aml", "models/orders.aml", "nested/deep/x.AML"}
	if !slices.Equal(got, want) {
		t.Errorf("files = %v\nwant    %v", got, want)
	}
}

// A publish's default message is HEAD's commit, in a git repo, marked when the
// repo has changes not in it; outside git, none.
func TestGitMessage(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()
	if got := gitMessage(context.Background(), dir); got != "" {
		t.Errorf("outside git: %q, want none", got)
	}
	write(t, dir, map[string]string{"a.aml": "a"})
	git(t, dir, "init", "-q")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "Add orders")
	if got := gitMessage(context.Background(), dir); !strings.HasSuffix(got, " Add orders") {
		t.Errorf("clean: %q, want HEAD's short id and subject", got)
	}
	write(t, dir, map[string]string{"a.aml": "a2"})
	if got := gitMessage(context.Background(), dir); !strings.HasSuffix(got, " Add orders (with uncommitted changes)") {
		t.Errorf("dirty: %q", got)
	}
}

// A symlink among the repo's files is refused by name, never skipped (which
// would delete it on the server) nor followed out of the repo; one elsewhere in
// the folder is no concern of a publish.
func TestSelectFilesRefusesSymlinks(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"models/a.aml": "a"})
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "models", "link.aml")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	_, err := readFolder(dir, verbPublish)
	if err == nil || !strings.Contains(err.Error(), "models/link.aml (a symlink)") || strings.Contains(err.Error(), "notes.txt") {
		t.Errorf("err = %v, want the repo's symlink refused by name, and only it", err)
	}
}

// server is a fake anfra-cloud serving the publish ops, in memory.
type server struct {
	mu       sync.Mutex
	blobs    map[string][]byte
	deployed []cloudapi.File
	revision int
	by       *cloudapi.Person
	limits   cloudapi.Limits
	uploads  int  // create_blobs calls
	forget   bool // drop every blob once, as housekeeping would
	bearer   string
	// The org's data sources, name to type, and what it was sent for each one
	// created; listing or creating refused when set.
	sources      map[string]string
	created      map[string]map[string]any
	settings     map[string]map[string]any // the settings each one was created with
	forbidList   bool
	forbidCreate bool
	unreachable  map[string]string // a data source's check failing, with this reason
	tested       int               // data_sources.test calls
	// repoConfig is the org's repo settings; nil: a server from before them,
	// without repo_config.get, which neither lists nor takes the settings file.
	repoConfig *cloudapi.RepoConfigOut
	history    map[string][]cloudapi.File // every revision's files, for repos.list_files
	// race, when set, is published by someone else just before the next
	// publish arrives, as if they published in between.
	race map[string]string
	base string // the base the last publish named
	// sharesRemoved is what the next publish that changes something says it
	// removed, as anfra-cloud does.
	sharesRemoved []cloudapi.RemovedShares
	// warnings are what each publish is answered with, one that changes nothing
	// too, as anfra-cloud does.
	warnings []cloudapi.Warning
	// views is a server that takes views, as anfra-cloud from after them;
	// readable is then what the member may read, nil for the whole repo.
	views    bool
	readable syncstate.View
	sent     syncstate.View // the view the last publish sent
	// filesVersion is the version of the files rule the server has; 0: from
	// before versions, so it doesn't send one, and refuses the field.
	filesVersion int
	ops          []string // the ops called, in order
}

// view is the member's view, as repos.list_files answers it.
func (s *server) view() syncstate.View {
	if s.readable == nil {
		return syncstate.View{""}
	}
	return append(slices.Clone(s.readable), repoformat.ConfigFile)
}

// give makes readable what the member may read of the repo.
func (s *server) give(readable ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readable = append(syncstate.View{}, readable...)
}

// publishAs publishes files to the org as email, as another member would.
func (s *server) publishAs(email string, files map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publishLocked(email, files)
}

func (s *server) publishLocked(email string, files map[string]string) {
	var list []cloudapi.File
	for _, p := range slices.Sorted(maps.Keys(files)) {
		id := repoformat.BlobID([]byte(files[p]))
		s.blobs[id] = []byte(files[p])
		list = append(list, cloudapi.File{Path: p, OID: id})
	}
	s.deployed, s.revision, s.by = list, s.revision+1, &cloudapi.Person{ID: "u2", Email: email}
	s.history[s.rev()] = list
}

func (s *server) rev() string { return "repo@" + strings.Repeat(string(rune('0'+s.revision)), 40) }

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bearer = r.Header.Get("Authorization")
	if r.Header.Get("Cookie") != "" {
		panic("publish combined cookie and bearer credentials")
	}
	op, ok := strings.CutPrefix(r.URL.Path, "/api/o/acme/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	reply := func(v any) { w.Header().Set("Content-Type", "application/json"); _ = jsonkit.MarshalWrite(w, v) }
	rev := s.rev
	s.ops = append(s.ops, op)
	switch op {
	case cloudapi.OpStatus:
		reply(cloudapi.StatusOut{Revision: rev(), PublishedBy: s.by, PublishedAt: time.Now(), Limits: s.limits, Views: s.views, ProjectFilesVersion: s.filesVersion})
	case cloudapi.OpListMissingBlobs:
		var in cloudapi.ListMissingBlobsIn
		_ = jsonkit.UnmarshalRead(r.Body, &in)
		out := cloudapi.ListMissingBlobsOut{OIDs: []string{}}
		for _, oid := range in.OIDs {
			if _, ok := s.blobs[oid]; !ok {
				out.OIDs = append(out.OIDs, oid)
			}
		}
		reply(out)
	case cloudapi.OpCreateBlobs:
		var in cloudapi.CreateBlobsIn
		_ = jsonkit.UnmarshalRead(r.Body, &in)
		s.uploads++
		out := cloudapi.CreateBlobsOut{}
		for _, b := range in.Blobs {
			s.blobs[repoformat.BlobID(b)] = b
			out.OIDs = append(out.OIDs, repoformat.BlobID(b))
		}
		reply(out)
	case cloudapi.OpPublish:
		var in cloudapi.PublishIn
		_ = jsonkit.UnmarshalRead(r.Body, &in)
		s.base, s.sent = in.Base, in.View
		if in.ProjectFilesVersion != s.filesVersion {
			refuse(w, http.StatusUnprocessableEntity, "validation_failed")
			return
		}
		if in.Base == "" { // as anfra-cloud: a publish names what it was built on
			refuse(w, http.StatusUnprocessableEntity, "validation_failed")
			return
		}
		if (in.View != nil) != s.views {
			refuse(w, http.StatusUnprocessableEntity, "validation_failed")
			return
		}
		if s.race != nil {
			s.publishLocked("bob@example.com", s.race)
			s.race = nil
		}
		if in.Base != "" && in.Base != rev() {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = jsonkit.MarshalWrite(w, apperr.Envelope{Error: apperr.Response{Code: cloudapi.CodeBaseOutdated, Message: "m",
				Details: cloudapi.LiveRevision{Revision: rev(), PublishedBy: s.by, PublishedAt: time.Now()}}})
			return
		}
		if s.forget {
			s.blobs, s.forget = map[string][]byte{}, false
		}
		if in.View != nil {
			// As anfra-cloud: the base's files outside the view are kept.
			// One sent with other content is refused.
			for _, f := range s.history[in.Base] {
				if s.sent.Covers(f.Path) {
					continue
				}
				switch i := slices.IndexFunc(in.Files, func(g cloudapi.File) bool { return g.Path == f.Path }); {
				case i < 0:
					in.Files = append(in.Files, f)
				case in.Files[i].OID != f.OID:
					refuse(w, http.StatusConflict, "files_not_pulled")
					return
				}
			}
			slices.SortFunc(in.Files, func(a, b cloudapi.File) int { return strings.Compare(a.Path, b.Path) })
		}
		if !in.WithConfig {
			// As anfra-cloud: the settings file only with with_config, and the
			// published one kept without it.
			if slices.ContainsFunc(in.Files, func(f cloudapi.File) bool { return f.Path == repoformat.ConfigFile }) {
				refuse(w, http.StatusUnprocessableEntity, "validation_failed")
				return
			}
			if i := slices.IndexFunc(s.deployed, func(f cloudapi.File) bool { return f.Path == repoformat.ConfigFile }); i >= 0 {
				in.Files = append(in.Files, s.deployed[i])
				slices.SortFunc(in.Files, func(a, b cloudapi.File) int { return strings.Compare(a.Path, b.Path) })
			}
		}
		var missing []string
		for _, f := range in.Files {
			if _, ok := s.blobs[f.OID]; !ok {
				missing = append(missing, f.OID)
			}
		}
		if len(missing) > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = jsonkit.MarshalWrite(w, apperr.Envelope{Error: apperr.Response{Code: "blobs_missing", Message: "m", Details: cloudapi.MissingBlobs{OIDs: missing}}})
			return
		}
		if slices.Equal(in.Files, s.deployed) {
			reply(cloudapi.PublishOut{Revision: rev(), Warnings: s.warnings})
			return
		}
		replaced := &cloudapi.Replaced{Revision: rev(), PublishedBy: s.by}
		s.deployed, s.revision, s.by = in.Files, s.revision+1, &cloudapi.Person{ID: "u1", Email: "ada@example.com"}
		s.history[rev()] = in.Files
		reply(cloudapi.PublishOut{Revision: rev(), Changed: true, Replaced: replaced, SharesRemoved: s.sharesRemoved, Warnings: s.warnings})
		s.sharesRemoved = nil
	case cloudapi.OpListFiles:
		var in cloudapi.ListFilesIn
		_ = jsonkit.UnmarshalRead(r.Body, &in)
		if in.ProjectFilesVersion != s.filesVersion {
			refuse(w, http.StatusUnprocessableEntity, "validation_failed")
			return
		}
		files, ok := s.history[in.Revision]
		if !ok {
			refuse(w, http.StatusNotFound, "not_found")
			return
		}
		if in.WithView != s.views {
			refuse(w, http.StatusUnprocessableEntity, "validation_failed") // a field it doesn't know, or a client from before views
			return
		}
		if in.WithView {
			out := cloudapi.ListFilesOut{Files: []cloudapi.File{}, View: s.view()}
			for _, f := range files {
				if s.view().Covers(f.Path) {
					out.Files = append(out.Files, f)
				}
			}
			reply(out)
			return
		}
		listed := []cloudapi.File{}
		for _, f := range files {
			if in.WithConfig || f.Path != repoformat.ConfigFile {
				listed = append(listed, f)
			}
		}
		reply(cloudapi.ListFilesOut{Files: listed})
	case cloudapi.OpGetBlobs:
		var in cloudapi.GetBlobsIn
		_ = jsonkit.UnmarshalRead(r.Body, &in)
		out := cloudapi.GetBlobsOut{Omitted: []string{}}
		if (in.Revision != "") != s.views {
			refuse(w, http.StatusUnprocessableEntity, "validation_failed")
			return
		}
		for _, id := range in.OIDs {
			if s.views && !slices.ContainsFunc(s.history[in.Revision], func(f cloudapi.File) bool { return f.OID == id && s.view().Covers(f.Path) }) {
				refuse(w, http.StatusNotFound, "not_found")
				return
			}
			out.Blobs = append(out.Blobs, cloudapi.BlobContent{OID: id, Content: s.blobs[id]})
		}
		reply(out)
	case cloudapi.OpRepoConfig:
		if s.repoConfig == nil {
			refuse(w, http.StatusNotFound, "not_found") // as a server without the op answers
			return
		}
		reply(s.repoConfig)
	case cloudapi.OpListDataSources:
		if s.forbidList {
			refuse(w, http.StatusForbidden, "forbidden")
			return
		}
		out := cloudapi.ListDataSourcesOut{DataSources: []cloudapi.DataSource{}}
		for name, typ := range s.sources {
			out.DataSources = append(out.DataSources, cloudapi.DataSource{Name: name, Type: typ})
		}
		reply(out)
	case cloudapi.OpCreateDataSource:
		if s.forbidCreate {
			refuse(w, http.StatusForbidden, "forbidden")
			return
		}
		var in cloudapi.CreateDataSourceIn
		_ = jsonkit.UnmarshalRead(r.Body, &in)
		s.sources[in.Name], s.created[in.Name], s.settings[in.Name] = in.Type, in.Connection, in.Settings
		reply(cloudapi.DataSource{Name: in.Name, Type: in.Type})
	case cloudapi.OpTestDataSource:
		if s.forbidCreate { // checking a connection is the admin's, as adding one is
			refuse(w, http.StatusForbidden, "forbidden")
			return
		}
		s.tested++
		var in cloudapi.TestDataSourceIn
		_ = jsonkit.UnmarshalRead(r.Body, &in)
		reason, failing := s.unreachable[in.Name]
		reply(cloudapi.TestDataSourceOut{OK: !failing, Message: reason})
	default:
		http.NotFound(w, r)
	}
}

func newServer(t *testing.T) (*server, string) {
	t.Helper()
	s := &server{blobs: map[string][]byte{}, sources: map[string]string{}, created: map[string]map[string]any{}, settings: map[string]map[string]any{}, limits: cloudapi.Limits{Files: 100, UploadBlobs: 1000, UploadBytes: 1 << 20, DownloadBlobs: 1000, DownloadBytes: 1 << 20},
		history: map[string][]cloudapi.File{}, filesVersion: repoformat.FilesVersion}
	s.history[s.rev()] = nil // the org's starting files: none a publish carries
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	t.Setenv("ANFRA_HOME", t.TempDir())
	return s, srv.URL + "/o/acme"
}

// testEnv is a publish's surroundings, as the command gives them: ask answering,
// local validation passing (no sidecars here), and a bearer token for a
// credential.
func testEnv(ask Prompt) (Env, *bytes.Buffer, *bytes.Buffer) {
	var out, errOut bytes.Buffer
	return Env{
		ErrOut: &errOut, Ask: ask,
		// A warning beside the progress, as the command's stderr has them.
		Warn: func(code, message string, details ...string) {
			fmt.Fprintf(&errOut, "%s: %s\n", code, message)
			for _, d := range details {
				fmt.Fprintf(&errOut, "  %s\n", d)
			}
		},
		Validate: func(context.Context) error { return nil },
		Credential: func(context.Context, cloudapi.Org) (func(*http.Request) error, error) {
			return func(r *http.Request) error { r.Header.Set("Authorization", "Bearer dev-token"); return nil }, nil
		},
		UserAgent: "anfra/test",
	}, &out, &errOut
}

// Files that fail validation here are not published: nothing is uploaded.
func TestPublishValidatesFirst(t *testing.T) {
	s, url := newServer(t)
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.aml": "Model {"})
	env, _, _ := testEnv(never(t))
	env.Validate = func(context.Context) error {
		return errors.New("not published, because the repo has errors. Fix them, and publish again")
	}
	if _, err := Run(context.Background(), dir, Options{SetOrg: url}, env); err == nil || !strings.Contains(err.Error(), "has errors") {
		t.Errorf("err = %v, want the validation's refusal", err)
	}
	if s.uploads != 0 || s.deployed != nil {
		t.Errorf("%d uploads, deployed %v: want nothing sent", s.uploads, s.deployed)
	}
}

// run publishes, and answers the result's message, and what it said: its
// progress and warnings, then its hints.
func run(t *testing.T, dir string, o Options, ask Prompt) (string, string, error) {
	t.Helper()
	env, _, errOut := testEnv(ask)
	res, err := Run(context.Background(), dir, o, env)
	message, said := saidBy(res, errOut)
	return message, said, err
}

// saidBy is a result's message, and what the run said: errOut, then the result's
// hints, a line each.
func saidBy(res any, errOut *bytes.Buffer) (message, said string) {
	var hints []string
	switch r := res.(type) {
	case Result:
		message, hints = r.Message, r.Hints
	case CheckResult:
		message, hints = r.Message, r.Hints
	}
	for _, h := range hints {
		fmt.Fprintf(errOut, "hint: %s\n", h)
	}
	return message, errOut.String()
}

func never(t *testing.T) Prompt {
	return func(q string, choices ...string) (int, bool) { t.Errorf("asked %q", q); return len(choices) - 1, true }
}

// noTerminal is a prompt nobody can answer.
func noTerminal(string, ...string) (int, bool) { return 0, false }

// script answers questions in turn, each by its choice's name, and records
// them: what a person at a terminal would.
type script struct {
	t       *testing.T
	answers []string
	asked   []string
	choices [][]string // each question's
}

func (s *script) ask(question string, choices ...string) (int, bool) {
	s.t.Helper()
	s.asked = append(s.asked, question)
	s.choices = append(s.choices, choices)
	if len(s.answers) == 0 {
		s.t.Fatalf("asked %q, with no answer left", question)
	}
	answer := s.answers[0]
	s.answers = s.answers[1:]
	i := slices.IndexFunc(choices, func(c string) bool { return c == answer || cliui.ChoiceName(c) == answer })
	if i < 0 {
		s.t.Fatalf("asked %q with %v; the answer %q is not among them", question, choices, answer)
	}
	return i, true
}

// A publish uploads what the server lacks, then publishes every file; publishing
// again uploads nothing and changes nothing; an edit uploads the one file.
func TestPublish(t *testing.T) {
	s, url := newServer(t)
	dir := t.TempDir()
	write(t, dir, map[string]string{"models/a.aml": "a", "models/b.aml": "b", "copy.aml": "a", ".anfra/data_sources.yml": "secret"})
	o := Options{SetOrg: url, Message: "first"}

	out, _, err := run(t, dir, o, never(t))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "as revision repo@") || s.bearer != "Bearer dev-token" {
		t.Errorf("out = %q, bearer %q", out, s.bearer)
	}
	paths := func() (ps []string) {
		for _, f := range s.deployed {
			ps = append(ps, f.Path)
		}
		return ps
	}
	if want := []string{"copy.aml", "models/a.aml", "models/b.aml"}; !slices.Equal(paths(), want) || len(s.blobs) != 2 {
		t.Errorf("deployed %v with %d blobs; want %v, and the shared content once", paths(), len(s.blobs), want)
	}

	uploads := s.uploads
	if out, _, err = run(t, dir, o, never(t)); err != nil || !strings.Contains(out, "Nothing changed") || s.uploads != uploads {
		t.Errorf("again: %q, %v, %d uploads; want nothing changed, nothing uploaded", out, err, s.uploads-uploads)
	}

	write(t, dir, map[string]string{"models/b.aml": "b2"})
	if _, _, err = run(t, dir, o, never(t)); err != nil {
		t.Fatal(err)
	}
	if s.uploads != uploads+1 || len(s.blobs) != 3 {
		t.Errorf("an edit: %d upload calls, %d blobs; want one more call, one more blob", s.uploads-uploads, len(s.blobs))
	}
}

// Line endings alone aren't a change: a folder saved with CRLF publishes
// nothing more than the LF one did, and an edited CRLF file is sent as LF. A
// binary file is sent as it is, CRLF bytes included.
func TestPublishLineEndings(t *testing.T) {
	if !workdir.ReadsCRLFAsLF {
		t.Skip("CRLF reads as LF on Windows only (workdir.ReadsCRLFAsLF)")
	}
	s, url := newServer(t)
	dir := t.TempDir()
	write(t, dir, map[string]string{"models/a.aml": "a\n1\n", "models/b.aml": "b\n"})
	o := Options{SetOrg: url}
	if _, _, err := run(t, dir, o, never(t)); err != nil {
		t.Fatal(err)
	}
	uploads := s.uploads
	write(t, dir, map[string]string{"models/a.aml": "a\r\n1\r\n", "models/b.aml": "b\r\n"})
	if out, _, err := run(t, dir, o, never(t)); err != nil || !strings.Contains(out, "Nothing changed") || s.uploads != uploads {
		t.Errorf("saved with CRLF: %q, %v, %d uploads; want nothing changed", out, err, s.uploads-uploads)
	}
	pdf := "%PDF-1.7\r\n%\xe2\xe3\xcf\xd3\r\n1 0 obj\r\n" // no zero byte
	write(t, dir, map[string]string{"models/a.aml": "a\r\n2\r\n", "apps/doc.pdf": pdf})
	if _, _, err := run(t, dir, o, never(t)); err != nil {
		t.Fatal(err)
	}
	for _, f := range s.deployed {
		if f.Path == "models/a.aml" && string(s.blobs[f.OID]) != "a\n2\n" {
			t.Errorf("sent %q, want the LF content", s.blobs[f.OID])
		}
		if f.Path == "apps/doc.pdf" && string(s.blobs[f.OID]) != pdf {
			t.Errorf("sent the PDF as %q, want it as it is", s.blobs[f.OID])
		}
	}
}

// Uploads are batched within the server's limits, not the client's.
func TestPublishBatchesUploads(t *testing.T) {
	s, url := newServer(t)
	s.limits.UploadBlobs = 2
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.aml": "1", "b.aml": "2", "c.aml": "3", "d.aml": "4", "e.aml": "5"})
	if _, _, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil {
		t.Fatal(err)
	}
	if s.uploads != 3 {
		t.Errorf("%d upload calls for 5 blobs at 2 a call, want 3", s.uploads)
	}
}

// A file past the server's largest is refused by name, before anything is
// uploaded; a server that does not say takes any file one upload call fits.
func TestPublishRefusesLargeFiles(t *testing.T) {
	s, url := newServer(t)
	s.limits.FileBytes = 4
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.aml": "1", "big.aml": "12345"})
	if _, _, err := run(t, dir, Options{SetOrg: url}, never(t)); err == nil || !strings.Contains(err.Error(), "big.aml is 5 bytes") {
		t.Errorf("past file_bytes: %v", err)
	}
	if s.uploads != 0 {
		t.Errorf("%d upload calls, want none", s.uploads)
	}
	s.limits.FileBytes = 0
	if _, _, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil {
		t.Errorf("without file_bytes: %v", err)
	}
}

// Content collected between upload and publish is uploaded again, once.
func TestPublishUploadsAgainWhatWasCollected(t *testing.T) {
	s, url := newServer(t)
	s.forget = true
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.aml": "a"})
	if _, _, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil {
		t.Fatal(err)
	}
	if s.uploads != 2 || len(s.deployed) != 1 {
		t.Errorf("%d uploads, deployed %v; want the content uploaded again and published", s.uploads, s.deployed)
	}
}

// Someone published since this folder last published: the publish goes
// through only when a pull would change nothing here, and names its base, so
// the server refuses it when someone publishes in between.
func TestPublishRequiresPull(t *testing.T) {
	start := map[string]string{"a.aml": "a", "b.aml": "b"}
	for _, c := range []struct {
		name   string
		org    map[string]string // what bob publishes
		folder map[string]string // this folder's changes; "" deletes
		ok     bool
	}{
		{"their change already here", map[string]string{"a.aml": "a2", "b.aml": "b"}, map[string]string{"a.aml": "a2"}, true},
		{"their change and ours, apart", map[string]string{"a.aml": "a2", "b.aml": "b"}, map[string]string{"a.aml": "a2", "c.aml": "c"}, true},
		{"they added a file", map[string]string{"a.aml": "a", "b.aml": "b", "r.aml": "r"}, map[string]string{"b.aml": "b2"}, false},
		{"they deleted a file", map[string]string{"a.aml": "a"}, nil, false},
		{"we both changed a file", map[string]string{"a.aml": "a2", "b.aml": "b"}, map[string]string{"a.aml": "a3"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, url := newServer(t)
			dir := t.TempDir()
			write(t, dir, start)
			o := Options{SetOrg: url}
			if _, _, err := run(t, dir, o, never(t)); err != nil {
				t.Fatal(err)
			}
			s.publishAs("bob@example.com", c.org)
			bobs := s.rev()
			for p, content := range c.folder {
				if content == "" {
					_ = os.Remove(filepath.Join(dir, p))
				} else {
					write(t, dir, map[string]string{p: content})
				}
			}
			_, said, err := run(t, dir, o, never(t))
			if !c.ok {
				if codeOf(err) != clierr.PullRequired.Code() || !strings.Contains(err.Error(), "bob@example.com") || !strings.Contains(err.Error(), "anfra pull") {
					t.Fatalf("err = %v, want pull_required naming bob and `anfra pull`", err)
				}
				if s.rev() != bobs {
					t.Errorf("published over bob's revision")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if s.base != bobs || !strings.Contains(said, "already in this folder") {
				t.Errorf("base %q, said %q: want bob's revision as the base, and that said", s.base, said)
			}
			// Bob's revision is now the base: the next publish needs no check.
			write(t, dir, map[string]string{"a.aml": "a4"})
			if _, _, err := run(t, dir, o, never(t)); err != nil || s.base == "" {
				t.Errorf("publishing again: %v, base %q", err, s.base)
			}
		})
	}
}

// Someone publishing between the check and the publish is refused by the
// server, and read as the same pull_required.
func TestPublishRace(t *testing.T) {
	s, url := newServer(t)
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.aml": "a"})
	o := Options{SetOrg: url}
	if _, _, err := run(t, dir, o, never(t)); err != nil {
		t.Fatal(err)
	}
	write(t, dir, map[string]string{"a.aml": "a2"})
	s.race = map[string]string{"a.aml": "a", "r.aml": "r"}
	_, _, err := run(t, dir, o, never(t))
	if codeOf(err) != clierr.PullRequired.Code() {
		t.Fatalf("err = %v, want pull_required", err)
	}
	if d, ok := apperr.DetailsOf(err, clierr.PullRequired); !ok || d.Revision != s.rev() || d.PublishedBy != "bob@example.com" {
		t.Errorf("details = %+v, want bob's revision", d)
	}
}

// A folder with no record of syncing publishes over the org's files only when
// it has them all, unchanged.
func TestPublishWithoutBase(t *testing.T) {
	s, url := newServer(t)
	s.publishAs("bob@example.com", map[string]string{"a.aml": "a"})
	dir := t.TempDir()
	write(t, dir, map[string]string{"b.aml": "b"})
	_, _, err := run(t, dir, Options{SetOrg: url}, never(t))
	if codeOf(err) != clierr.PullRequired.Code() || !strings.Contains(err.Error(), "no record") {
		t.Fatalf("missing the org's file: %v, want pull_required saying there's no record", err)
	}
	write(t, dir, map[string]string{"a.aml": "a"})
	if _, _, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil {
		t.Fatalf("with the org's file: %v", err)
	}
}

// A publish that removes shared items lists them in one warning, whom each was
// shared with where the server says, and carries them in its result.
func TestPublishSaysWhichSharesItRemoved(t *testing.T) {
	s, url := newServer(t)
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.aml": "a"})
	member := cloudapi.Recipient{Kind: "role", Key: "builtin.member", Name: "Member"}
	analyst := cloudapi.Recipient{Kind: "role", Key: "builtin.analyst", Name: "Analyst"}
	s.sharesRemoved = []cloudapi.RemovedShares{
		{Kind: "data_app", ID: "apps/board.html", Count: 1, Shares: []cloudapi.GoneShare{{Recipient: member, Action: "data_app.read"}}},
		{Kind: "dataset", ID: "old", Count: 3, Shares: []cloudapi.GoneShare{
			{Recipient: analyst, Action: "dataset.read"}, {Recipient: member, Action: "dataset.read"},
			{Recipient: cloudapi.Recipient{Kind: "member", ID: "u2", Name: "Bob"}, Action: "dataset.edit"}}},
		{Kind: "dataset", ID: "orders", Count: 2},
		{Kind: "folder", ID: "teams/a", Count: 1, Shares: []cloudapi.GoneShare{{Recipient: member, Action: "folder.read"}}},
	}
	removed := s.sharesRemoved
	env, _, errOut := testEnv(never(t))
	res, err := Run(context.Background(), dir, Options{SetOrg: url}, env)
	if err != nil {
		t.Fatal(err)
	}
	want := "shares_removed: The publish removed 4 shared items, and their 7 shares with them:\n" +
		"  Data App apps/board.html: Member (role) could read it\n" +
		"  dataset old: Analyst (role) and Member (role) could read it, Bob (member): dataset.edit\n" +
		"  dataset orders: 2 shares (but you don't have permission to manage those shares)\n" +
		"  folder teams/a (now empty): Member (role) could read it\n"
	if !strings.Contains(errOut.String(), want) {
		t.Errorf("said:\n%s\nwant:\n%s", errOut, want)
	}
	if got := res.(Result).SharesRemoved; !reflect.DeepEqual(got, removed) {
		t.Errorf("result's shares_removed = %+v", got)
	}

	s.sharesRemoved = []cloudapi.RemovedShares{{Kind: "dataset", ID: "old", Count: 1}}
	write(t, dir, map[string]string{"a.aml": "a2"})
	if _, said, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil ||
		!strings.Contains(said, "The publish removed a shared item, and its share with it:\n  dataset old: 1 share (but you don't have permission to manage that share)\n") {
		t.Errorf("err %v, said:\n%s", err, said)
	}

	write(t, dir, map[string]string{"a.aml": "a3"})
	res, err = Run(context.Background(), dir, Options{SetOrg: url}, env)
	if err != nil || strings.Count(errOut.String(), "shares_removed") != 1 {
		t.Errorf("err %v, said:\n%s\nwant no more warnings when none were removed", err, errOut)
	}
	if got := res.(Result).SharesRemoved; got == nil || len(got) != 0 {
		t.Errorf("shares_removed = %#v, want empty, not null", got)
	}
}

// --yes still parses, and says it does nothing.
func TestPublishYesIgnored(t *testing.T) {
	_, url := newServer(t)
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.aml": "a"})
	_, said, err := run(t, dir, Options{SetOrg: url, Yes: true}, never(t))
	if err != nil || !strings.Contains(said, "yes_ignored") {
		t.Errorf("err %v, said %q: want the yes_ignored warning", err, said)
	}
}

// A publish's unresolved conflicts from a pull refuse it, naming the files.
func TestPublishRefusesUnresolvedConflicts(t *testing.T) {
	s, url := newServer(t)
	dir := newRepo(t, map[string]string{"a.aml": "a\n"})
	if _, _, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil {
		t.Fatal(err)
	}
	s.publishAs("bob@example.com", map[string]string{"a.aml": "bob\n"})
	write(t, dir, map[string]string{"a.aml": "ada\n"})
	mustPull(t, dir, PullOptions{})
	_, _, err := run(t, dir, Options{}, never(t))
	if codeOf(err) != clierr.ConflictsUnresolved.Code() || !strings.Contains(err.Error(), "Not published") {
		t.Errorf("err = %v, want conflicts_unresolved", err)
	}
}

// Without a credential, or an org, a publish says what to do.
func TestPublishSaysWhatIsMissing(t *testing.T) {
	_, url := newServer(t)
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.aml": "a"})
	if _, _, err := run(t, dir, Options{}, never(t)); err == nil || !strings.Contains(err.Error(), "--set-org") {
		t.Errorf("no org: %v", err)
	}
	env, _, _ := testEnv(never(t))
	env.Credential = func(context.Context, cloudapi.Org) (func(*http.Request) error, error) {
		return nil, errors.New("not signed in")
	}
	if _, err := Run(context.Background(), dir, Options{SetOrg: url}, env); err == nil || err.Error() != "not signed in" {
		t.Errorf("no credential: %v", err)
	}
}

// --set-org records the org in .anfra/config.yml, where the next publish
// finds it; a dry run records nothing.
func TestSetOrg(t *testing.T) {
	s, url := newServer(t)
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.aml": "a"})
	if _, _, err := run(t, dir, Options{SetOrg: url, Check: true}, never(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(repoconfig.Path(dir)); err == nil {
		t.Error("a dry run wrote .anfra/config.yml")
	}
	if _, _, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil {
		t.Fatal(err)
	}
	if r, ok, err := readOrg(dir); err != nil || !ok || r.String() != url {
		t.Errorf("org = %v %v %v, want %s", r, ok, err, url)
	}
	write(t, dir, map[string]string{"a.aml": "a2"})
	if _, _, err := run(t, dir, Options{}, never(t)); err != nil || len(s.deployed) != 1 {
		t.Errorf("publishing to the recorded org: %v", err)
	}
}

func refuse(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = jsonkit.MarshalWrite(w, apperr.Envelope{Error: apperr.Response{Code: code, Message: code}})
}

// Destination writes happen only after explicit selection and successful
// credential loading, but before any remote publish work.
func TestFirstPublishDestinationOrdering(t *testing.T) {
	for _, scenario := range []string{"success", "cancel", "credential failure", "config failure", "publish failure", "list"} {
		t.Run(scenario, func(t *testing.T) {
			s, address := newServer(t)
			org, err := cloudapi.ParseOrg(address)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			original := "# keep this comment\nquery:\n  cache:\n    enabled: true # untouched\n"
			write(t, dir, map[string]string{"a.aml": "a", ".anfra/config.yml": original})
			env, _, _ := testEnv(never(t))
			selected, loaded := 0, 0
			env.SelectOrg = func(context.Context) (cloudapi.Org, error) {
				selected++
				if scenario == "cancel" {
					return cloudapi.Org{}, errors.New("cancelled login")
				}
				return org, nil
			}
			env.Credential = func(_ context.Context, got cloudapi.Org) (func(*http.Request) error, error) {
				loaded++
				if got != org {
					t.Fatalf("credentials selected for %v", got)
				}
				before, err := os.ReadFile(repoconfig.Path(dir))
				if err != nil || string(before) != original {
					t.Fatal("config changed before credential loading")
				}
				if scenario == "credential failure" {
					return nil, errors.New("login/save failed")
				}
				if scenario == "config failure" {
					if err := os.Mkdir(repoconfig.Path(dir)+".lock", 0o700); err != nil {
						t.Fatal(err)
					}
				}
				return func(r *http.Request) error { r.Header.Set("Authorization", "Bearer selected"); return nil }, nil
			}
			env.Validate = func(context.Context) error {
				got, ok, err := readOrg(dir)
				if err != nil || !ok || got != org {
					t.Fatal("validation began before destination was saved")
				}
				if scenario == "publish failure" {
					return errors.New("validation refused publish")
				}
				return nil
			}
			_, err = Run(context.Background(), dir, Options{Check: scenario == "list"}, env)
			success := scenario == "success" || scenario == "list"
			if (err == nil) != success {
				t.Fatalf("result: %v", err)
			}
			if scenario == "list" && (selected != 0 || loaded != 0) {
				t.Fatal("list selected org/authenticated")
			}
			after, readErr := os.ReadFile(repoconfig.Path(dir))
			if readErr != nil {
				t.Fatal(readErr)
			}
			if scenario == "success" || scenario == "publish failure" {
				if !strings.HasPrefix(string(after), original) || !strings.Contains(string(after), "url: "+address) {
					t.Fatalf("unrelated config changed: %q", after)
				}
			} else if string(after) != original {
				t.Fatalf("failed or dry publish changed config: %q", after)
			}
			if scenario != "success" && s.deployed != nil {
				t.Fatal("failed flow published")
			}
		})
	}
}

func TestConfiguredPublishNeverSubstitutesStoredOrg(t *testing.T) {
	_, address := newServer(t)
	dir := t.TempDir()
	write(t, dir, map[string]string{"a.aml": "a", ".anfra/config.yml": "org:\n  url: " + address + "\n"})
	env, _, _ := testEnv(never(t))
	env.SelectOrg = func(context.Context) (cloudapi.Org, error) {
		t.Fatal("configured destination opened picker")
		return cloudapi.Org{}, nil
	}
	env.Credential = func(_ context.Context, org cloudapi.Org) (func(*http.Request) error, error) {
		if org.String() != address {
			t.Fatal("selected different org")
		}
		return nil, errors.New("use anfra auth login " + address)
	}
	if _, err := Run(context.Background(), dir, Options{Yes: true}, env); err == nil {
		t.Fatal("missing credentials accepted")
	}
	org, _, err := readOrg(dir)
	if err != nil || org.String() != address {
		t.Fatal("configured destination changed")
	}
}

func TestConfiguredPublishAuthenticationRecovery(t *testing.T) {
	for _, scenario := range []string{"same org", "switch org", "cancel", "credentials still missing", "list"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			linked, _ := cloudapi.ParseOrg("https://cloud.example.com/o/acme")
			selected := linked
			if scenario == "switch org" || scenario == "credentials still missing" {
				selected, _ = cloudapi.ParseOrg("https://cloud.example.com/o/beta")
			}
			original := "# keep\norg:\n  url: " + linked.String() + "\nquery:\n  cache:\n    enabled: true # untouched\n"
			write(t, dir, map[string]string{"a.aml": "a", ".anfra/config.yml": original})
			env, _, _ := testEnv(never(t))
			missing := errors.New("authentication required")
			// The publish's first request to the org stops it: recovery got
			// it that far, with the chosen destination saved.
			reached := errors.New("org reached")
			loaded, recovered := 0, false
			env.Credential = func(_ context.Context, org cloudapi.Org) (func(*http.Request) error, error) {
				before, err := os.ReadFile(repoconfig.Path(dir))
				if err != nil || string(before) != original {
					t.Fatal("destination changed before authentication succeeded")
				}
				loaded++
				if loaded == 1 || scenario == "credentials still missing" {
					return nil, missing
				}
				if org != selected {
					t.Fatalf("loaded credentials for %v instead of %v", org, selected)
				}
				return func(*http.Request) error {
					if org, _, err := readOrg(dir); err != nil || org != selected {
						t.Fatal("the publish reached the org before the selected destination was saved")
					}
					return reached
				}, nil
			}
			env.RecoverOrg = func(_ context.Context, org cloudapi.Org, cause error) (cloudapi.Org, error) {
				if org != linked || cause != missing {
					t.Fatalf("recovery context: %v, %v", org, cause)
				}
				recovered = true
				if scenario == "cancel" {
					return cloudapi.Org{}, context.Canceled
				}
				return selected, nil
			}
			_, err := Run(context.Background(), dir, Options{Yes: true, Check: scenario == "list"}, env)
			switch scenario {
			case "list":
				if err != nil || recovered || loaded != 0 {
					t.Fatalf("list authenticated: %v", err)
				}
			case "cancel":
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation: %v", err)
				}
			case "credentials still missing":
				if !errors.Is(err, missing) {
					t.Fatalf("credential failure: %v", err)
				}
			default:
				if !errors.Is(err, reached) || !recovered {
					t.Fatalf("recovered publish did not reach the org: %v", err)
				}
			}
			after, readErr := os.ReadFile(repoconfig.Path(dir))
			if readErr != nil {
				t.Fatal(readErr)
			}
			if scenario == "switch org" {
				if !strings.Contains(string(after), selected.String()) || !strings.Contains(string(after), "# keep") || !strings.Contains(string(after), "enabled: true # untouched") {
					t.Fatalf("destination or unrelated config lost: %s", after)
				}
			} else if string(after) != original {
				t.Fatalf("destination changed unexpectedly: %s", after)
			}
		})
	}
}

// publish check refuses as publish would for a pull not finished, offline,
// changing nothing.
func TestPublishCheckSeesConflicts(t *testing.T) {
	s, url := newServer(t)
	dir := newRepo(t, map[string]string{"a.aml": "a\n"})
	if _, _, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil {
		t.Fatal(err)
	}
	s.publishAs("bob@example.com", map[string]string{"a.aml": "bob\n"})
	write(t, dir, map[string]string{"a.aml": "ada\n"})
	mustPull(t, dir, PullOptions{})
	_, _, err := run(t, dir, Options{Check: true}, never(t))
	if codeOf(err) != clierr.ConflictsUnresolved.Code() || !strings.Contains(err.Error(), "Wouldn't publish, because a.aml") {
		t.Errorf("err = %v, want conflicts_unresolved", err)
	}
}

// publish --pull merges what someone published since into the folder, then
// validates the merged files and publishes them.
func TestPublishPull(t *testing.T) {
	s, url := newServer(t)
	dir := newRepo(t, map[string]string{"a.aml": "a\n", "b.aml": "b\n"})
	if _, _, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil {
		t.Fatal(err)
	}
	s.publishAs("bob@example.com", map[string]string{"a.aml": "a\n", "b.aml": "b\n", "r.aml": "r\n"})
	bobs := s.rev()
	write(t, dir, map[string]string{"a.aml": "ada\n"})

	env, _, errOut := testEnv(never(t))
	var validated bool
	env.Validate = func(context.Context) error {
		_, err := os.Stat(filepath.Join(dir, "r.aml"))
		validated = err == nil
		return nil
	}
	res, err := Run(context.Background(), dir, Options{Pull: true}, env)
	if err != nil {
		t.Fatal(err)
	}
	out := res.(Result)
	if out.Pulled == nil || out.Pulled.Revision != bobs || !slices.Equal(paths(out.Pulled.Changes), []string{"r.aml added"}) {
		t.Errorf("pulled = %+v", out.Pulled)
	}
	if !validated || s.base != bobs || len(s.deployed) != 3 || !strings.Contains(errOut.String(), "Pulled bob@example.com's changes: 1 file added.") {
		t.Errorf("validated after the pull %v, base %q, deployed %v, said %q", validated, s.base, s.deployed, errOut.String())
	}

	// Nothing to pull: it publishes as usual.
	write(t, dir, map[string]string{"a.aml": "ada2\n"})
	res, err = Run(context.Background(), dir, Options{Pull: true}, env)
	if err != nil || res.(Result).Pulled != nil {
		t.Errorf("nothing to pull: %v %+v", err, res)
	}
}

// publish --pull stops when the merge leaves conflicts, naming each with its
// kind, and publishes nothing.
func TestPublishPullConflicts(t *testing.T) {
	s, url := newServer(t)
	dir := newRepo(t, map[string]string{"a.aml": "a\n"})
	if _, _, err := run(t, dir, Options{SetOrg: url}, never(t)); err != nil {
		t.Fatal(err)
	}
	s.publishAs("bob@example.com", map[string]string{"a.aml": "bob\n"})
	bobs := s.rev()
	write(t, dir, map[string]string{"a.aml": "ada\n"})
	_, _, err := run(t, dir, Options{Pull: true}, never(t))
	if codeOf(err) != clierr.ConflictsUnresolved.Code() || !strings.Contains(err.Error(), "pulling bob@example.com's changes left 1 conflict, in a.aml (content)") {
		t.Fatalf("err = %v", err)
	}
	if d, ok := apperr.DetailsOf(err, clierr.ConflictsUnresolved); !ok || len(d.Conflicts) != 1 || d.Conflicts[0].Kind != "content" {
		t.Errorf("details = %+v", d)
	}
	if s.rev() != bobs {
		t.Error("published over bob's revision")
	}
	if content, _ := os.ReadFile(filepath.Join(dir, "a.aml")); !strings.Contains(string(content), "<<<<<<<") {
		t.Errorf("a.aml = %q, want conflict markers", content)
	}
	// A second try refuses for the same conflicts, and says where to see them.
	if _, _, err := run(t, dir, Options{Pull: true}, never(t)); codeOf(err) != clierr.ConflictsUnresolved.Code() || !strings.Contains(err.Error(), "`anfra publish status` says how") {
		t.Errorf("again: %v", err)
	}
}

// A publish passes on the server's warnings as the server words them, whatever
// their codes and whether or not it changed anything, and says nothing more when
// there are none.
func TestPublishPassesOnTheServersWarnings(t *testing.T) {
	srv, url := newServer(t)
	dir := newRepo(t, map[string]string{"a.aml": "a"})
	srv.warnings = []cloudapi.Warning{{Code: "first_code", Message: "50% of it has no effect."}, {Code: "second_code", Message: "Another."}}
	for _, publish := range []string{"Published", "Nothing changed"} {
		message, said, err := run(t, dir, Options{SetOrg: url}, never(t))
		if err != nil {
			t.Fatalf("%v\n%s", err, said)
		}
		if !strings.HasPrefix(message, publish) {
			t.Errorf("message = %q, want %q", message, publish)
		}
		for _, want := range []string{"first_code: 50% of it has no effect.", "second_code: Another."} {
			if !strings.Contains(said, want) {
				t.Errorf("%s: said:\n%s\nwant %q", publish, said, want)
			}
		}
	}
	srv.warnings = nil
	write(t, dir, map[string]string{"a.aml": "b"})
	if _, said, err := run(t, dir, Options{}, never(t)); err != nil || strings.Contains(said, "_code: ") {
		t.Errorf("err = %v, said:\n%s\nwant no warning", err, said)
	}
}

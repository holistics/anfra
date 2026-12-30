package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/docs"
	"github.com/holistics/anfra/internal/meta"
)

// extract writes files on this machine, so it's never an op that a server
// would run for its callers.
func TestDocsExtractIsNotAnOp(t *testing.T) {
	if _, ok := app.Find("docs.extract"); ok {
		t.Error("docs.extract is a registered command, so it is served as an op")
	}
}

// useTestDocs has every test here read docs of one page, whatever docs the
// checkout has built. TestMain calls it, because a process loads the docs
// once, for good, and any test may be the first to.
func useTestDocs() (remove func(), err error) {
	var asset bytes.Buffer
	text := "Rank rows.\n"
	if err := docs.WriteAsset(&asset, docs.Corpus{Pages: []docs.Page{
		{ID: "amql:/aql/rank", Title: "Ranking", Text: text, Chunks: docs.Chunks(text)},
	}}); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "anfra-docs-test")
	if err != nil {
		return nil, err
	}
	file := filepath.Join(dir, "docs.gob.gz")
	if err := os.WriteFile(file, asset.Bytes(), 0o600); err != nil {
		return nil, err
	}
	return func() { _ = os.RemoveAll(dir) }, os.Setenv("ANFRA_DOCS_ASSET", file)
}

func TestDocsExtract(t *testing.T) {
	t.Cleanup(resetOutput)
	repo := t.TempDir()
	t.Chdir(repo)
	extract := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), append([]string{"docs", "extract"}, args...), &stdout, &stderr, runOptions{})
		return code, stdout.String(), stderr.String()
	}

	code, out, errOut := extract(".anfra/docs", "--jq", ".message, .version, .pages")
	want := "Extracted anfra " + meta.Version + "'s docs, 1 page, to " + filepath.Join(".anfra", "docs", meta.Version) + ".\n" + meta.Version + "\n1\n"
	if code != 0 || out != want {
		t.Errorf("exit %d:\n%s%s\nwant:\n%s", code, out, errOut, want)
	}
	if _, err := os.Stat(filepath.Join(repo, ".anfra", "docs", meta.Version, "amql", "aql", "rank.md")); err != nil {
		t.Error(err)
	}

	theirs := t.TempDir()
	if err := os.MkdirAll(filepath.Join(theirs, meta.Version, "notes"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no folder":             {nil, "Name the folder to extract the docs to"},
		"someone else's folder": {[]string{theirs}, "holds other files"},
		"a version's folder":    {[]string{".anfra/docs/" + meta.Version}, "Name the folder above it"},
	} {
		if code, _, errOut := extract(c.args...); code != 1 || !strings.Contains(errOut, c.want) {
			t.Errorf("%s: exit %d, %s\nwant an error with %q", name, code, errOut, c.want)
		}
	}

	// Replacing the folder a shell is in would leave the shell in a deleted one.
	t.Chdir(filepath.Join(repo, ".anfra", "docs", meta.Version, "amql"))
	if code, _, errOut := extract(filepath.Join(repo, ".anfra", "docs")); code != 1 || !strings.Contains(errOut, "from outside") {
		t.Errorf("inside the folder: exit %d, %s", code, errOut)
	}
}

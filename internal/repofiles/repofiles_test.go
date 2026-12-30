package repofiles_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/repofiles"
)

func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func amlOf(t *testing.T, dir string) []string {
	t.Helper()
	files, err := repofiles.AML(dir)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// Local commands compile the repo's own AML: not a coding agent's copies of
// the repo, nor what the repo ignores, but its .holistics.
func TestAML(t *testing.T) {
	dir := repo(t, map[string]string{
		".anfra/config.yml":                             "ignore:\n  - /examples\nnot_a_setting: 1\n", // another setting's mistake is not its to report
		"models/orders.model.aml":                       "",
		"examples/demo.model.aml":                       "",
		".holistics/settings/tags.aml":                  "",
		".claude/worktrees/fix/models/orders.model.aml": "",
		"node_modules/lib/x.aml":                        "",
		"apps/sales.html":                               "",
		"README.md":                                     "",
	})
	want := []string{".holistics/settings/tags.aml", "models/orders.model.aml"}
	if got := amlOf(t, dir); !slices.Equal(got, want) {
		t.Errorf("AML = %v, want %v", got, want)
	}
	// The rule looks at paths inside the repo only: a worktree is a repo of its own.
	if got := amlOf(t, filepath.Join(dir, ".claude", "worktrees", "fix")); !slices.Equal(got, []string{"models/orders.model.aml"}) {
		t.Errorf("in a worktree: %v", got)
	}
	if got := amlOf(t, t.TempDir()); got == nil || len(got) != 0 {
		t.Errorf("a repo without AML: %#v, want an empty list, not nil", got)
	}
}

// A symlink to a folder isn't followed, though the repo itself may be reached
// through one, and a symlink to a file is that file.
func TestAMLSymlinks(t *testing.T) {
	dir := repo(t, map[string]string{"models/orders.model.aml": ""})
	link := filepath.Join(t.TempDir(), "repo")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	for name, to := range map[string]string{"loop": dir, "loop.aml": dir, "models/same.aml": filepath.Join(dir, "models", "orders.model.aml")} {
		if err := os.Symlink(to, filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"models/orders.model.aml", "models/same.aml"}
	for _, d := range []string{dir, link} {
		if got := amlOf(t, d); !slices.Equal(got, want) {
			t.Errorf("AML(%s) = %v, want %v", d, got, want)
		}
	}
}

// A list that can't be read is an error, never no list.
func TestReadIgnoreRefuses(t *testing.T) {
	for content, want := range map[string]string{
		"ignore: [examples]\n":  "doesn't start with /",
		"ignore: /examples\n":   "ignores",
		"ignore: [/a\n":         "ignores",
		"<<<<<<< yours\na: 1\n": "ignores",
	} {
		_, err := repofiles.AML(repo(t, map[string]string{".anfra/config.yml": content}))
		if err == nil || !strings.Contains(err.Error(), ".anfra/config.yml") || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", content, err, want)
		}
	}
}

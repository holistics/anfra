package repoformat_test

import (
	"os/exec"
	"path"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/repoformat"
)

// BlobID is git's own name for the content, as hash-object computes it with no
// filters.
func TestBlobIDIsGits(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	for _, content := range []string{"", "Model orders {}\n", "a\r\nb\r\n", strings.Repeat("x", 100000)} {
		cmd := exec.Command("git", "hash-object", "--no-filters", "--stdin")
		cmd.Stdin = strings.NewReader(content)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if got, want := repoformat.BlobID([]byte(content)), strings.TrimSpace(string(out)); got != want {
			t.Errorf("BlobID(%d bytes) = %s, git says %s", len(content), got, want)
		}
	}
}

// A publish carries the repo's AML, Data Apps and settings, and nothing else.
func TestPublishable(t *testing.T) {
	for path, want := range map[string]bool{
		"models/orders.aml":                 true,
		"datasets/sales.AML":                true,
		"orders.aml":                        true,
		"apps/dash/index.html":              true,
		"apps/dash/data/rows.json":          true,
		"apps":                              false, // a file named apps
		".anfra/config.yml":                 true,
		".anfra/config.local.yml":           false,
		".anfra/config.yml.lock":            false,
		"sub/.anfra/config.yml":             false,
		".anfra/data_sources.yml":           false,
		".anfra/context_sources.yml":        false,
		".git/config":                       false,
		"lib/.git":                          false,
		".hidden/x.aml":                     false,
		".holistics/settings/tags.aml":      true,
		".holistics/modules/m/a.aml":        true,
		".holistics/README.md":              false, // only its AML
		".holistics/apps/x.html":            false,
		".holistics/.cache/a.aml":           false,
		".holistics/node_modules/a.aml":     false,
		".holistics":                        false, // a file of that name
		"sub/.holistics/tags.aml":           false, // only the one at the root
		"apps/.holistics/x.html":            false,
		".claude/worktrees/fix/m/a.aml":     false,
		"models/.draft.aml":                 false,
		"apps/dash/node_modules/x/index.js": false,
		"apps/dash/.cache/x":                false,
		".env":                              false,
		"README.md":                         false,
		"scripts/build.sh":                  false,
		"models/orders.aml.bak":             false,
		"":                                  false,
		"models//a.aml":                     false,
	} {
		if got := repoformat.Publishable(path); got != want {
			t.Errorf("Publishable(%q) = %v, want %v", path, got, want)
		}
	}
}

// A Data App is an .html file under apps/ that a publish carries; what it refers to is not one.
func TestDataApp(t *testing.T) {
	for path, want := range map[string]bool{
		"apps/sales.html":            true,
		"apps/team/Overview.HTML":    true,
		"apps/dash/logo.png":         false,
		"apps/.hidden/private.html":  false,
		"apps/x/node_modules/a.html": false,
		"index.html":                 false,
		"models/apps/x.html":         false,
		"apps":                       false,
	} {
		if got := repoformat.DataApp(path); got != want {
			t.Errorf("DataApp(%q) = %v, want %v", path, got, want)
		}
	}
}

// A Data App is called by its <title>, tidied, or else by its file name.
func TestAppLabel(t *testing.T) {
	for _, c := range []struct{ path, html, want string }{
		{"apps/sales.html", "<html><head><title> Sales &amp;\n  Returns </title></head></html>", "Sales & Returns"},
		{"apps/team/overview.html", `<TITLE lang="en">Team</TITLE>`, "Team"},
		{"apps/untitled.html", "<html></html>", "untitled.html"},
		{"apps/blank.html", "<title>   </title>", "blank.html"},
	} {
		if got := repoformat.AppLabel(c.path, []byte(c.html)); got != c.want {
			t.Errorf("AppLabel(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// A publish carries each starting file, and none of them is a Data App, so each
// keeps its folder in the org's repo too, and defines nothing there.
func TestStartingFilesArePublished(t *testing.T) {
	for _, f := range repoformat.StartingFiles {
		if !repoformat.Publishable(f.Path) {
			t.Errorf("%s isn't publishable", f.Path)
		}
		if repoformat.DataApp(f.Path) {
			t.Errorf("%s is a Data App", f.Path)
		}
	}
}

// A resource folder is one where resource files can be, whether or not one is
// there now: not one with a resource-ignored part, such as the settings file's,
// nor installed dependencies.
func TestIsResourceFolder(t *testing.T) {
	for dir, want := range map[string]bool{
		"":                              true,
		"shared":                        true,
		"apps/shared":                   true,
		"models/finance":                true,
		path.Dir(repoformat.ConfigFile): false,
		".git":                          false,
		"apps/.cache":                   false,
		"apps/board/node_modules":       false,
	} {
		if got := repoformat.IsResourceFolder(dir); got != want {
			t.Errorf("IsResourceFolder(%q) = %v, want %v", dir, got, want)
		}
	}
	for _, f := range repoformat.StartingFiles {
		if !repoformat.IsResourceFolder(path.Dir(f.Path)) {
			t.Errorf("%s's folder isn't a resource folder", f.Path)
		}
	}
}

// A resource file is one in a resource folder whose own name isn't
// resource-ignored, and that's AML or under AppsDir. The settings file isn't
// one, though a publish carries it.
func TestIsResourceFile(t *testing.T) {
	for p, want := range map[string]bool{
		"a/b":                    false,
		"a/b.aml":                true,
		"b.aml":                  true,
		"apps/b":                 true,
		"apps/x/b.png":           true,
		"a/.b.aml":               false,
		".anfra/a.aml":           false,
		repoformat.ConfigFile:    false,
		"apps/node_modules/x.js": false,
		"a//b.aml":               false,
		"/a.aml":                 false,
	} {
		if got := repoformat.IsResourceFile(p); got != want {
			t.Errorf("IsResourceFile(%q) = %v, want %v", p, got, want)
		}
	}
	if !repoformat.Publishable(repoformat.ConfigFile) {
		t.Error("the settings file isn't publishable")
	}
}

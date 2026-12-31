package repoformat_test

import (
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/repoformat"
)

// An entry leaves out the file or folder it names, with everything in it, and
// nothing whose name only starts the same. It never brings a file in.
func TestIgnore(t *testing.T) {
	ig := repoformat.Ignore{"/examples", "/models/draft.model.aml", "/apps/old/", "/.claude"}
	if err := ig.Check(); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		"examples/demo.model.aml":      false,
		"examples/deep/x.aml":          false,
		"examples2/x.aml":              true,
		"models/examples/x.aml":        true, // from the root only
		"models/draft.model.aml":       false,
		"models/draft.model.aml.aml":   true,
		"models/orders.model.aml":      true,
		"apps/old/index.html":          false,
		"apps/new/index.html":          true,
		".claude/worktrees/a/x.aml":    false,
		".holistics/settings/tags.aml": true,
		".anfra/config.yml":            true,
		"README.md":                    false,
	} {
		if got := ig.Publishable(path); got != want {
			t.Errorf("Publishable(%q) = %v, want %v", path, got, want)
		}
	}
	if (repoformat.Ignore{"/.holistics"}).Publishable(".holistics/settings/tags.aml") {
		t.Error("a repo can't ignore its .holistics")
	}
	if ig.Folder("examples") || ig.Folder("apps/old") || !ig.Folder("models") || !ig.Folder("") {
		t.Error("Folder disagrees with the entries")
	}
}

func TestIgnoreCheck(t *testing.T) {
	for entry, want := range map[string]string{
		"/examples":          "",
		"/examples/":         "",
		"/apps/[id]/a.html":  "", // no wildcard here: a name
		"/my models":         "",
		"/.anfra-old":        "",
		"examples":           "doesn't start with /",
		"":                   "doesn't start with /",
		"!/examples":         "doesn't start with /",
		"/":                  "the whole repo",
		"/*.aml":             "no wildcards",
		"/a/**":              "no wildcards",
		"/a/../b":            "isn't a plain path",
		"/..":                "isn't a plain path",
		"//a":                "isn't a plain path",
		"/./a":               "isn't a plain path",
		`/a\b`:               "isn't a plain path",
		"/.anfra":            "holds this setting",
		"/.anfra/":           "holds this setting",
		"/.anfra/config.yml": "holds this setting",
	} {
		err := repoformat.Ignore{entry}.Check()
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", entry, err, want)
		}
	}
}

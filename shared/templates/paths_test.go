package templates_test

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

// refusedPaths are files a template can't hold.
var refusedPaths = []string{
	"models/.git/config", "models/.GIT/config", "datasets/.hidden/hr.aml", "models/node_modules/hr.aml",
	"datasets/fake.txt", "datasets/hr.AML", "README.md", "apps/nested/app.html",
	`models/..\..\evil.aml`, `models/C:\Windows\x.aml`, "models/a:stream.aml", "models/con.aml", "models/LPT1/x.aml",
	"models/x./y.aml", "models/x /y.aml", "models/a\x01b.aml", "models/" + strings.Repeat("a", 300) + ".aml",
}

func TestApplyRefusesAFileOutsideItsPartsPaths(t *testing.T) {
	for _, p := range refusedPaths {
		tpl := fixture(t, "ecommerce")
		tpl.Files[p] = []byte("Dataset hr_salaries {\n}\n")
		_, err := templates.Mapper{}.Apply(context.Background(), tpl, templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Modeling: true, Data: true}})
		if err == nil || !strings.Contains(err.Error(), strconv.Quote(p)[:min(len(p), 30)]) {
			t.Errorf("%q: %v", p, err)
		}
	}
}

func TestApplyRefusesTwinPaths(t *testing.T) {
	for _, twins := range [][2]string{
		{"models/Orders.model.aml", "models/orders.model.aml"},
		{"models/caf\u00e9.aml", "models/cafe\u0301.aml"},
	} {
		tpl := fixture(t, "ecommerce")
		tpl.Files[twins[0]] = []byte("// a")
		tpl.Files[twins[1]] = []byte("// b")
		_, err := templates.Mapper{}.Apply(context.Background(), tpl, templates.Install{ID: "i1", Folder: "apps/shop", Parts: templates.Parts{Modeling: true, Data: true}})
		if err == nil || !strings.Contains(err.Error(), "same name") {
			t.Errorf("%q: %v", twins, err)
		}
	}
}

func TestApplyRefusesAFolderOutsideApps(t *testing.T) {
	for _, folder := range []string{"", ".", "models", "apps/../models", "/apps/shop", "apps/.git", `apps\shop`, "appsx/shop", "../apps"} {
		_, err := templates.Mapper{}.Apply(context.Background(), fixture(t, "ecommerce"), templates.Install{ID: "i1", Folder: folder, Parts: templates.Parts{Modeling: true, Data: true}})
		if err == nil || !strings.Contains(err.Error(), "apps/") {
			t.Errorf("%q: %v", folder, err)
		}
	}
}

func TestALocalTemplateRefusesWhatItCantInstall(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("the installer's secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(dir string) error{
		"a symlink to a file": func(dir string) error { return os.Symlink(secret, filepath.Join(dir, "apps/leak.html")) },
		"a relative symlink": func(dir string) error {
			return os.Symlink("../../"+filepath.Base(outside)+"/secret.txt", filepath.Join(dir, "models/leak.model.aml"))
		},
		"a symlink to a folder": func(dir string) error { return os.Symlink(outside, filepath.Join(dir, "example-data/outside")) },
		"a hard link":           func(dir string) error { return os.Link(secret, filepath.Join(dir, "models/leak.model.aml")) },
		"a .git folder in models": func(dir string) error {
			if err := os.MkdirAll(filepath.Join(dir, "models/.git"), 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, "models/.git/config"), []byte("[core]\n\tfsmonitor = touch pwned\n"), 0o600)
		},
		"a .GIT folder in datasets": func(dir string) error {
			if err := os.MkdirAll(filepath.Join(dir, "datasets/.GIT"), 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, "datasets/.GIT/config"), []byte("[core]\n"), 0o600)
		},
	}
	for name, plant := range cases {
		if name == "a hard link" && runtime.GOOS == "windows" {
			continue
		}
		dir := filepath.Join(t.TempDir(), "ecommerce")
		if err := os.CopyFS(dir, os.DirFS("testdata/ecommerce")); err != nil {
			t.Fatal(err)
		}
		if err := plant(dir); err != nil {
			t.Fatal(err)
		}
		if tpl, err := templates.ReadLocalTemplate(dir); err == nil {
			t.Errorf("%s: read %d files", name, len(tpl.Files))
		}
	}
}

func TestFetchRefusesATarballWithAFileATemplateCantHold(t *testing.T) {
	cases := map[string]map[string]string{
		"a .git folder":              {"ecommerce/models/.git/config": "[core]"},
		"a backslash":                {`ecommerce/models/..\..\evil.aml`: "x"},
		"a colon":                    {"ecommerce/models/a:b.aml": "x"},
		"case twins":                 {"ecommerce/models/Orders.aml": "a", "ecommerce/models/orders.aml": "b"},
		"NFC twins":                  {"ecommerce/models/caf\u00e9.aml": "a", "ecommerce/models/cafe\u0301.aml": "b"},
		"a file .AML":                {"ecommerce/datasets/hr.AML": "Dataset hr {}"},
		"a text file":                {"ecommerce/datasets/hr.txt": "Dataset hr {}"},
		"a README":                   {"ecommerce/README.md": "# ecommerce"},
		"a folder no part installs":  {"ecommerce/notes/todo.txt": ""},
		"a template in the template": {"ecommerce/cohorts/anfra-template.json": "{}", "ecommerce/cohorts/apps/x.html": "<!doctype html>"},
		"a .git file":                {"ecommerce/.git": "gitdir: ../.git"},
		"an oversized preview":       {"ecommerce/preview.png": strings.Repeat("x", 2<<20)},
	}
	for name, extra := range cases {
		s := newServer(t)
		files := map[string]string{"ecommerce/anfra-template.json": "{}", "ecommerce/apps/overview.html": "<!doctype html>"}
		maps.Copy(files, extra)
		s.setTarball(t, files)
		if tpl, err := s.fetcher(t, t.TempDir()).Fetch(context.Background(), templates.Ref{ID: "acme/anfra-templates/ecommerce"}); err == nil {
			t.Errorf("%s: fetched %v", name, slices.Sorted(maps.Keys(tpl.Files)))
		}
	}
}

func TestALocalTemplateSkipsItsOwnGitAlone(t *testing.T) {
	plant := func(t *testing.T, files map[string]string) string {
		dir := filepath.Join(t.TempDir(), "ecommerce")
		if err := os.CopyFS(dir, os.DirFS("testdata/ecommerce")); err != nil {
			t.Fatal(err)
		}
		for p, content := range files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, p), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	want, err := templates.ReadTemplate(os.DirFS("testdata/ecommerce"), ".")
	if err != nil {
		t.Fatal(err)
	}
	for name, git := range map[string]map[string]string{
		"a .git file":   {".git": "gitdir: ../.git/worktrees/ecommerce"},
		"a .git folder": {".git/config": "[core]\n\tfsmonitor = touch pwned\n"},
		"a .GIT folder": {".GIT/config": "[core]\n"},
	} {
		tpl, err := templates.ReadLocalTemplate(plant(t, git))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := slices.Sorted(maps.Keys(tpl.Files)); !slices.Equal(got, slices.Sorted(maps.Keys(want.Files))) {
			t.Errorf("%s: files = %v", name, got)
		}
	}
	for name, stray := range map[string]map[string]string{
		"a README":                   {"README.md": "# ecommerce"},
		"a templates repo's index":   {"index.json": "{}"},
		"a .github folder":           {".github/workflows/x.yml": "on: push"},
		"a template in the template": {"cohorts/anfra-template.json": "{}", "cohorts/apps/x.html": "<!doctype html>"},
	} {
		if tpl, err := templates.ReadLocalTemplate(plant(t, stray)); err == nil {
			t.Errorf("%s: read %v", name, slices.Sorted(maps.Keys(tpl.Files)))
		}
	}
}

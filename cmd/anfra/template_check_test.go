package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/sidecartest"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

// The templates of testdata/templates/published: one with modeling and data,
// and an explorer.
const (
	overview = "ecommerce-overview"
	explorer = "metric-catalog"
)

// publishedRepo is a copy of testdata/templates/published, a templates repo,
// with the ecommerce template's data, as the test's working directory. Its
// tests need anfra-node.
func publishedRepo(t *testing.T) string {
	t.Helper()
	sidecartest.NeedNode(t)
	t.Setenv("ANFRA_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(templatesTestdata, "published"))); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, overview, "example-data", "ecommerce.duckdb"), string(templateData(t)))
	t.Chdir(dir)
	return dir
}

// checked runs check on dirs, and is its result, its errors and its exit
// code.
func checked(t *testing.T, dirs ...string) (templateCheckResult, []templates.Finding, int) {
	t.Helper()
	stdout, stderr, code := anfra(t, append([]string{"template", "check", "--json"}, dirs...)...)
	var res templateCheckResult
	if code == 0 {
		if err := jsonkit.Unmarshal([]byte(stdout), &res); err != nil {
			t.Fatalf("check's result %s: %v", stdout, err)
		}
		return res, nil, code
	}
	var failed struct {
		Error struct {
			Details struct {
				Problems []templates.Finding `json:"problems"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := jsonkit.Unmarshal([]byte(stderr), &failed); err != nil || len(failed.Error.Details.Problems) == 0 {
		t.Fatalf("check failed without problems (exit %d): %s", code, stderr)
	}
	return res, failed.Error.Details.Problems, code
}

// checkProblems runs check on the templates, and is the errors it finds.
func checkProblems(t *testing.T, dirs ...string) []templates.Finding {
	t.Helper()
	_, problems, _ := checked(t, dirs...)
	return problems
}

// edit replaces old with new in the file p of the working directory, which
// must hold it.
func edit(t *testing.T, p, old, new string) {
	t.Helper()
	content := readFile(t, ".", p)
	if !strings.Contains(content, old) {
		t.Fatalf("%s has no %q", p, old)
	}
	write(t, p, strings.Replace(content, old, new, 1))
}

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil { //nolint:gosec // G703: a test fixture's path
		t.Fatal(err)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...) //nolint:gosec // G204: the test's own git commands
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func TestTemplateCheckPassesATemplateWithOnlyWarnings(t *testing.T) {
	publishedRepo(t)
	res, problems, code := checked(t, overview, explorer)
	if code != 0 {
		t.Fatalf("check failed: %+v", problems)
	}
	if !slices.Equal(res.Templates, []string{overview, explorer}) {
		t.Errorf("checked %v", res.Templates)
	}
	if !slices.ContainsFunc(res.Warnings, func(f templates.Finding) bool {
		return f.File == overview+"/apps/returns.html" && f.Line == 7 && strings.Contains(f.Message, "ecommerce_refunds")
	}) {
		t.Errorf("no warning about returns.html's code: %+v", res.Warnings)
	}
}

func TestTemplateCheckFailsNamingEachErrorsFileAndLine(t *testing.T) {
	publishedRepo(t)
	edit(t, overview+"/apps/overview.html", "orders: total_orders", "orders: total_orders, total_orders")
	write(t, overview+"/notes.md", "todo")
	problems := checkProblems(t, overview)
	want := []string{
		overview + "/apps/overview.html:10: queries.byMonth has columns without an alias (total_orders)",
		overview + `/notes.md: the template holds "notes.md"`,
	}
	for _, w := range want {
		if !slices.ContainsFunc(problems, func(f templates.Finding) bool { return strings.HasPrefix(f.String(), w) }) {
			t.Errorf("no %q in %+v", w, problems)
		}
	}
	if slices.ContainsFunc(problems, func(f templates.Finding) bool { return f.Severity != templates.Error }) {
		t.Errorf("a warning is among the errors: %+v", problems)
	}
}

// A release ships what git tracks: a data source git ignores fails check
// until it is committed.
func TestTemplateCheckFailsADataSourceGitIgnores(t *testing.T) {
	repo := publishedRepo(t)
	write(t, filepath.Join(repo, ".gitignore"), "data_sources.yml\n")
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "templates")
	problems := checkProblems(t, overview)
	if len(problems) != 1 || problems[0].File != overview+"/.anfra/data_sources.yml" || !strings.Contains(problems[0].Message, "git add -f") {
		t.Fatalf("check found %+v", problems)
	}

	gitIn(t, repo, "add", "-f", overview+"/.anfra/data_sources.yml")
	gitIn(t, repo, "commit", "-q", "-m", "data source")
	if problems := checkProblems(t, overview); len(problems) > 0 {
		t.Errorf("check found %+v once it is committed", problems)
	}
}

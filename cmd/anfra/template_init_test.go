package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/shared/jsonkit"
)

const templatesWorkflow = ".github/workflows/templates.yml"

func TestTemplateInitSetsUpATemplatesRepoOnce(t *testing.T) {
	// A git whose default branch is master still gets main.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "init.defaultBranch")
	t.Setenv("GIT_CONFIG_VALUE_0", "master")
	dir := filepath.Join(t.TempDir(), "my-templates")
	stdout, stderr, code := anfra(t, "template", "init", dir, "--json")
	if code != 0 {
		t.Fatalf("init failed: %s", stderr)
	}
	if got := readFile(t, dir, "featured.json"); strings.TrimSpace(got) != "[]" {
		t.Errorf("featured.json is %q, want []", got)
	}
	readme := readFile(t, dir, "README.md")
	for _, want := range []string{"anfra template check", "anfra template add", "anfra template release", "public", "data_sources.yml"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md doesn't mention %s", want)
		}
	}
	readFile(t, dir, templatesWorkflow)
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		t.Errorf("init made no git repo: %v", err)
	}
	if got := gitOut(t, dir, "symbolic-ref", "HEAD"); got != "refs/heads/main" {
		t.Errorf("init's branch is %s, want refs/heads/main", got)
	}
	var first templateInitResult
	if err := jsonkit.Unmarshal([]byte(stdout), &first); err != nil {
		t.Fatal(err)
	}
	for _, f := range first.Files {
		if !f.Changed {
			t.Errorf("a first init kept %s", f.Path)
		}
	}

	stdout, stderr, code = anfra(t, "template", "init", dir, "--json")
	if code != 0 {
		t.Fatalf("a second init failed: %s", stderr)
	}
	var again templateInitResult
	if err := jsonkit.Unmarshal([]byte(stdout), &again); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(again.Message, "Nothing changed") {
		t.Errorf("a second init says %q", again.Message)
	}
	for _, f := range again.Files {
		if f.Changed {
			t.Errorf("a second init changed %s", f.Path)
		}
	}
}

func TestTemplateInitAddsOnlyWhatsMissing(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "featured.json"), `["acme/anfra-templates/shop"]`)
	write(t, filepath.Join(dir, "README.md"), "# Mine\n")
	stdout, stderr, code := anfra(t, "template", "init", dir, "--json")
	if code != 0 {
		t.Fatalf("init failed: %s", stderr)
	}
	var res templateInitResult
	if err := jsonkit.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatal(err)
	}
	var changed []string
	for _, f := range res.Files {
		if f.Changed {
			changed = append(changed, f.Path)
		}
	}
	if strings.Join(changed, ",") != templatesWorkflow {
		t.Errorf("init changed %v, want only the workflow", changed)
	}
	if !strings.Contains(res.Message, "featured.json") || !strings.Contains(res.Message, "README.md") {
		t.Errorf("init doesn't name the files it left alone: %q", res.Message)
	}
	if got := readFile(t, dir, "README.md"); got != "# Mine\n" {
		t.Errorf("README.md is %q", got)
	}
}

func TestTemplatesWorkflowHasItsThreeTriggers(t *testing.T) {
	dir := t.TempDir()
	if _, stderr, code := anfra(t, "template", "init", dir); code != 0 {
		t.Fatalf("init failed: %s", stderr)
	}
	var wf struct {
		On map[string]any `yaml:"on"`
	}
	if err := yaml.Unmarshal([]byte(readFile(t, dir, templatesWorkflow)), &wf); err != nil {
		t.Fatalf("the workflow isn't YAML: %v", err)
	}
	for _, trigger := range []string{"pull_request", "push", "workflow_dispatch"} {
		if _, ok := wf.On[trigger]; !ok {
			t.Errorf("the workflow has no %s trigger", trigger)
		}
	}
}

// versionCheck runs, in repo, the workflow's step that holds each
// template's version to its latest release, and is its output and whether
// it passed.
func versionCheck(t *testing.T, repo string) (string, bool) {
	t.Helper()
	var wf struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string `yaml:"name"`
				Run  string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(templateRepoFile("templates.yml"), &wf); err != nil {
		t.Fatal(err)
	}
	for _, step := range wf.Jobs["versions"].Steps {
		if step.Name != "Each version is its template's latest release" {
			continue
		}
		cmd := exec.Command("bash", "-e", "-c", step.Run) //nolint:gosec // G204: the workflow's own step
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GITHUB_REPOSITORY=acme/anfra-templates")
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	t.Fatal("the workflow's versions job runs nothing")
	return "", false
}

func TestTemplatesWorkflowHoldsVersionsToTheirTags(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	manifest := func(dir, version string) {
		write(t, filepath.Join(repo, dir, "anfra-template.json"), `{"title": "T", "version": "`+version+`"}`)
	}
	manifest("shop", "1.2.0")
	manifest("retail/stock", "0.1.0")
	manifest("draft", "0.1.0")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "templates")
	gitIn(t, repo, "tag", "shop@1.1.0")
	gitIn(t, repo, "tag", "shop@1.2.0")
	gitIn(t, repo, "tag", "retail/stock@0.1.0")
	if out, ok := versionCheck(t, repo); !ok {
		t.Fatalf("the check fails on versions that match their tags:\n%s", out)
	}

	manifest("shop", "1.3.0")
	gitIn(t, repo, "commit", "-q", "-am", "a version by hand")
	out, ok := versionCheck(t, repo)
	if ok {
		t.Fatal("the check passes on a version edited by hand")
	}
	if !strings.Contains(out, "shop/anfra-template.json has version 1.3.0, but the template's latest release is shop@1.2.0") {
		t.Errorf("the check says:\n%s", out)
	}
}

func TestTemplatesWorkflowAndReleaseCountTheSameTags(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	write(t, filepath.Join(repo, "shop", "anfra-template.json"), `{"title": "T", "version": "1.2.0"}`)
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "templates")
	for _, tag := range []string{"shop@1.1.0", "shop@1.2.0", "shop@1.3.0-rc.1", "shop@2.0", "shop@1.2.0+build"} {
		gitIn(t, repo, "tag", tag)
	}
	gitIn(t, repo, "switch", "-q", "-c", "side")
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "side")
	gitIn(t, repo, "tag", "shop@1.9.0")
	gitIn(t, repo, "switch", "-q", "main")

	if out, ok := versionCheck(t, repo); !ok {
		t.Errorf("the workflow counts a tag that isn't a release:\n%s", out)
	}
	if latest, err := latestRelease(repo, "shop@"); err != nil || latest != "1.2.0" {
		t.Errorf("release's latest is %q (%v), want 1.2.0", latest, err)
	}
}

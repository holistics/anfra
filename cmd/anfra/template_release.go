package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/mod/semver"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/publish"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

// templateReleaseResult is template release's result.
type templateReleaseResult struct {
	Message  string `json:"message"`
	Template string `json:"template" doc:"the template released, by folder"`
	Version  string `json:"version" doc:"the version released"`
	Tag      string `json:"tag" doc:"the release's git tag, <folder>@<version>"`
	Release  string `json:"release" doc:"the GitHub Release's page"`
	Tarball  string `json:"tarball" doc:"the release's tarball, a GitHub Release asset, as index.json lists it"`
}

// templateGitHubAPIURL is GitHub's REST API, which release creates GitHub
// Releases through. Tests serve their own.
var templateGitHubAPIURL = "https://api.github.com"

func newTemplateReleaseCmd() *cobra.Command {
	var bump, id string
	var yes bool
	cmd := &cobra.Command{
		Use:   "release <folder> [<version>]",
		Short: "Release a template: index it, tag it, and upload it to a GitHub Release",
		Example: "  anfra template release ecommerce-overview --bump minor\n" +
			"  anfra template release ecommerce-overview 2.0.0 --yes",
		Long: "Release the template in <folder> as <version>, or as its latest release with --bump's part of the\n" +
			"version raised. A first release raises 0.0.0, the version `anfra template new` writes, so\n" +
			"--bump patch releases 0.0.1 and --bump minor 0.1.0. Without either, release asks which part to raise.\n\n" +
			"release runs from the templates repo's default branch, with no uncommitted change, and level with its\n" +
			"origin remote. It prints what it will do and asks to go ahead (--yes skips the question), then:\n\n" +
			"  1. checks the template, as `anfra template check` does\n" +
			"  2. sets the version in its anfra-template.json, builds index.json, as `anfra template index` does,\n" +
			"     commits both in one commit, and tags the commit <folder>@<version>\n" +
			"  3. pushes the tag to origin\n" +
			"  4. creates the tag's GitHub Release, and uploads the template's tarball to it\n" +
			"  5. pushes the commit to origin's default branch\n\n" +
			"If a step fails, release stops and says which steps are done and which are left. The commit\n" +
			"reaches the default branch last, so the index.json that `anfra template add` reads there never\n" +
			"lists a tarball that isn't uploaded. The index.json in a release's commit describes that release,\n" +
			"and add reads it at the release's tag when it installs a version that is no longer the latest.\n\n" +
			"release creates the GitHub Release with the token in GITHUB_TOKEN, or, without it, the one\n" +
			"`gh auth token` prints. The templates workflow that `anfra template init` sets up runs release from\n" +
			"a button in GitHub Actions.",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			version := ""
			if len(args) == 2 {
				version = args[1]
			}
			res, err := releaseTemplate(cmd, args[0], version, bump, id, yes)
			if err != nil {
				return err
			}
			return writeResult(cmd, res)
		},
	}
	cmd.Flags().StringVar(&bump, "bump", "", "the part of the latest release's version to raise: patch, minor, or major")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "release without asking to go ahead")
	cmd.Flags().StringVar(&id, "id", "", "the repo as template IDs start, owner/repo (default: its origin remote's, on GitHub)")
	markInteractable(cmd)
	markPrettyOutput(cmd)
	resultIs[templateReleaseResult](cmd)
	return cmd
}

// templateRelease is a release about to be made: the template in dir of
// repo, a checkout of branch, the default branch of the GitHub repo id.
type templateRelease struct {
	repo, dir, id, branch string
	version, tag          string
	token                 string
}

// releaseStep is one step of a release: what it does, as done or left, and
// what to do when it fails.
type releaseStep struct {
	does     string
	run      func(context.Context) error
	ifFailed string
}

func releaseTemplate(cmd *cobra.Command, folder, version, bump, id string, yes bool) (templateReleaseResult, error) {
	ctx := cmd.Context()
	var res templateReleaseResult
	repo, dir, err := templatesRepoOf(folder)
	if err != nil {
		return res, err
	}
	if id == "" {
		if id, err = repoID(repo); err != nil {
			return res, err
		}
	}
	branch, err := releaseBranch(repo)
	if err != nil {
		return res, err
	}
	if dir == "." {
		return res, clierr.Precondition("%s is the templates repo's root, and a template is a folder inside the repo. Move it into a folder of its own.", folder)
	}
	prefix := dir + "@"
	if err := refuseLocalTags(repo, prefix, branch); err != nil {
		return res, err
	}
	if err := levelWithOrigin(repo, branch); err != nil {
		return res, err
	}
	prompt, input := stdinQuestions(ctx, cmd.InOrStdin(), cmd.ErrOrStderr())
	latest, err := latestRelease(repo, prefix)
	if err != nil {
		return res, err
	}
	if version, err = releaseVersion(version, bump, latest, input); err != nil {
		return res, err
	}
	r := templateRelease{repo: repo, dir: dir, id: id, branch: branch, version: version, tag: prefix + version}
	if _, err := git(repo, "rev-parse", "-q", "--verify", "refs/tags/"+r.tag); err == nil {
		return res, clierr.Precondition("The tag %s exists, so %s is released already. Release a version above %s.", r.tag, version, latest)
	}
	if latest != "" && semver.Compare("v"+version, "v"+latest) <= 0 {
		return res, clierr.Precondition("Release a version above %s, the latest release (%s%s), instead of %s.", latest, prefix, latest, version)
	}
	if r.token, err = githubToken(); err != nil {
		return res, err
	}

	asset, err := releaseAsset(r.tag)
	if err != nil {
		return res, err
	}
	steps := r.steps(asset, &res)
	from := "no release yet"
	if latest != "" {
		from = "the latest is " + latest
	}
	plan := fmt.Sprintf("Release %s %s (%s) from %s, as %s on GitHub:\n", dir, version, from, branch, id)
	for i, s := range steps {
		plan += fmt.Sprintf("  %d. %s\n", i+1, s.does)
	}
	fmt.Fprint(cmd.ErrOrStderr(), plan)
	if !yes {
		if output.nonInteractive {
			return res, flagViolated("--yes", "release asks before it releases, and --non-interactive asks nothing. Pass --yes to release without asking.")
		}
		ok, answered := publish.Confirm(prompt, "Release "+r.tag+"?")
		if !answered {
			return res, flagViolated("--yes", "release asks before it releases, and there's no terminal to ask at. Pass --yes to release without asking.")
		}
		if !ok {
			return res, clierr.Precondition("Nothing was released, because you answered no.")
		}
	}

	for i, s := range steps {
		if err := s.run(ctx); err != nil {
			return res, releaseFailed(r, steps, i, err)
		}
	}
	res.Template, res.Version, res.Tag = dir, version, r.tag
	res.Message = fmt.Sprintf("Released %s. `anfra template add %s/%s` installs it.", r.tag, id, dir)
	return res, nil
}

// steps are r's steps, in order, each setting what it makes in res. The
// tarball is uploaded as asset. The commit reaches origin's branch last, so
// the index there never lists a release whose tarball isn't uploaded.
func (r templateRelease) steps(asset string, res *templateReleaseResult) []releaseStep {
	var release templates.Release
	var tarball []byte
	undo := fmt.Sprintf("The release's commit and the tag are only in this checkout. Undo them with `git tag -d %s` and `git reset --hard origin/%s`, then release again.", r.tag, r.branch)
	upload := fmt.Sprintf("The tag is on origin, and the release's commit is only in this checkout, so finish by hand. Run `anfra template index . --tarballs <dir>`, which writes %s into <dir>. Upload it to the GitHub Release of the tag %s, creating that release if it isn't there. Then run `git push origin %s`, so that index.json lists %s only once its tarball is uploaded.", asset, r.tag, r.branch, r.version)
	push := fmt.Sprintf("The release is on GitHub, and only its commit isn't on origin's %s. Run `git push origin %s`. If origin's %s has moved since the release began, run `git pull --no-rebase origin %s` first, because a merge keeps the commit the tag names, and a rebase would replace it. If index.json conflicts in that merge, run `anfra template index .` and commit the index.json it writes.", r.branch, r.branch, r.branch, r.branch)
	return []releaseStep{
		{"check the template", func(ctx context.Context) error {
			_, err := checkTemplates(ctx, []string{filepath.Join(r.repo, filepath.FromSlash(r.dir))})
			return err
		}, ""},
		{fmt.Sprintf("set version %s in %s, build index.json, commit both, and tag the commit %s", r.version, filepath.ToSlash(filepath.Join(r.dir, "anfra-template.json")), r.tag), func(ctx context.Context) error {
			var err error
			release, err = r.commit(ctx)
			res.Tarball = release.Tarball
			return err
		}, undo},
		{fmt.Sprintf("push the tag %s to origin", r.tag), func(context.Context) error {
			var err error
			if tarball, err = tagTarball(r.repo, r.dir, r.id, r.tag); err != nil {
				return err
			}
			if err := templates.CheckTarball(tarball, r.dir, release.Hash); err != nil {
				return err
			}
			_, err = git(r.repo, "push", "--quiet", "origin", "refs/tags/"+r.tag)
			return err
		}, undo},
		{fmt.Sprintf("create the GitHub Release %s, and upload %s to it", r.tag, asset), func(ctx context.Context) error {
			page, err := r.publish(ctx, asset, tarball)
			res.Release = page
			return err
		}, upload},
		{fmt.Sprintf("push the commit to origin's %s", r.branch), func(context.Context) error {
			_, err := git(r.repo, "push", "--quiet", "origin", "HEAD:refs/heads/"+r.branch)
			return err
		}, push},
	}
}

// releaseFailed is the failure of steps[failed], saying which steps are
// done and which are left, and what to do about them. A failure of the
// first step, the check, changed nothing, so it is the check's own.
func releaseFailed(r templateRelease, steps []releaseStep, failed int, err error) error {
	if failed == 0 {
		return err
	}
	var done, left []string
	for i, s := range steps {
		if i < failed {
			done = append(done, s.does)
		} else {
			left = append(left, s.does)
		}
	}
	list := func(items []string) string {
		if len(items) == 0 {
			return "\n  (nothing)"
		}
		return "\n  - " + strings.Join(items, "\n  - ")
	}
	msg := fmt.Sprintf("Released %s only in part, because the step to %s failed: %s.\nDone:%s\nLeft:%s",
		r.tag, steps[failed].does, strings.TrimSuffix(sentence(err), "."), list(done), list(left))
	msg += "\n" + steps[failed].ifFailed
	return commandFailedWith(msg, map[string]any{"done": done, "left": left})
}

// releaseBranch is the default branch of repo's origin, which the checkout
// must be on, clean, and fetches it.
func releaseBranch(repo string) (string, error) {
	if status, err := git(repo, "status", "--porcelain"); err != nil {
		return "", err
	} else if status != "" {
		return "", clierr.Precondition("The checkout has changes that aren't committed. Commit or stash them, then release again, so the release holds only what is committed.")
	}
	head, err := git(repo, "ls-remote", "--symref", "origin", "HEAD")
	if err != nil {
		return "", clierr.Precondition("Can't read the default branch of the origin remote, which release pushes to: %v.", err)
	}
	ref, _, _ := strings.Cut(strings.TrimPrefix(head, "ref: "), "\t")
	branch, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok {
		return "", clierr.Precondition("The origin remote has no default branch, which release pushes to. Push a branch to origin first.")
	}
	if current, _ := git(repo, "symbolic-ref", "--short", "-q", "HEAD"); current != branch {
		return "", clierr.Precondition("release runs on the default branch, %s, and the checkout is on %s. Run `git switch %s`, then release again.", branch, cmp.Or(current, "no branch"), branch)
	}
	_, err = git(repo, "fetch", "--quiet", "--tags", "origin", branch)
	return branch, err
}

// refuseLocalTags refuses a release tag prefix<version> that the checkout
// has and origin doesn't: a release that stopped before its push left it,
// with its version commit.
func refuseLocalTags(repo, prefix, branch string) error {
	local, err := git(repo, "tag", "--list", prefix+"*")
	if err != nil {
		return err
	}
	remote, err := git(repo, "ls-remote", "--tags", "--refs", "origin", "refs/tags/"+prefix+"*")
	if err != nil {
		return err
	}
	pushed := map[string]bool{}
	for _, line := range strings.Split(remote, "\n") {
		if _, ref, ok := strings.Cut(line, "\t"); ok {
			pushed[strings.TrimPrefix(ref, "refs/tags/")] = true
		}
	}
	for _, tag := range strings.Fields(local) {
		if _, ok := releasedVersion(tag, prefix); ok && !pushed[tag] {
			return clierr.Precondition("The tag %s is in this checkout but isn't on origin, so an earlier release stopped before pushing it. Undo it with `git tag -d %s` and `git reset --hard origin/%s`, then release again.", tag, tag, branch)
		}
	}
	return nil
}

// levelWithOrigin refuses a checkout that isn't at origin's branch, as
// fetched, since release pushes only the release's own commits.
func levelWithOrigin(repo, branch string) error {
	local, err := git(repo, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	remote, err := git(repo, "rev-parse", "FETCH_HEAD")
	if err != nil {
		return err
	}
	if local != remote {
		return clierr.Precondition("The checkout isn't at origin/%s, and release pushes only the release's own commits. Run `git pull`, or push your commits, then release again.", branch)
	}
	return nil
}

// latestRelease is the highest version a release tag prefix<version> on
// HEAD's history releases, "" when none does.
func latestRelease(repo, prefix string) (string, error) {
	tags, err := git(repo, "tag", "--list", "--merged", "HEAD", prefix+"*")
	if err != nil {
		return "", err
	}
	latest := ""
	for _, tag := range strings.Fields(tags) {
		if v, ok := releasedVersion(tag, prefix); ok && (latest == "" || semver.Compare("v"+v, "v"+latest) > 0) {
			latest = v
		}
	}
	return latest, nil
}

// releaseVersionPattern is a release's version, major.minor.patch. The
// templates workflow's version check holds tags to the same pattern.
var releaseVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// releasedVersion is the version tag releases, when it is a release tag
// prefix<version>.
func releasedVersion(tag, prefix string) (string, bool) {
	v, ok := strings.CutPrefix(tag, prefix)
	return v, ok && releaseVersionPattern.MatchString(v)
}

// releaseVersion is the version to release: version, or latest with bump's
// part raised, asked for when neither is given and someone can answer.
func releaseVersion(version, bump, latest string, input publish.Input) (string, error) {
	if version != "" && bump != "" {
		return "", flagViolated("--bump", "Pass a version or --bump, not both.")
	}
	if version != "" {
		if !releaseVersionPattern.MatchString(version) {
			return "", clierr.Precondition("%q isn't a release version. Write major.minor.patch, such as 1.2.0.", version)
		}
		return version, nil
	}
	if bump == "" {
		if output.nonInteractive {
			return "", flagViolated("--bump", "Pass the version to release, or --bump patch, minor, or major.")
		}
		answer, ok := input("Raise which part of the version: patch, minor, or major?")
		if !ok {
			return "", flagViolated("--bump", "There's no terminal to ask which version to release at. Pass the version, or --bump patch, minor, or major.")
		}
		bump = answer
	}
	parts := [3]int{}
	if m := releaseVersionPattern.FindStringSubmatch(latest); m != nil {
		for i := range parts {
			parts[i], _ = strconv.Atoi(m[i+1])
		}
	}
	switch bump {
	case "major":
		parts = [3]int{parts[0] + 1, 0, 0}
	case "minor":
		parts = [3]int{parts[0], parts[1] + 1, 0}
	case "patch":
		parts[2]++
	default:
		return "", flagViolated("--bump", fmt.Sprintf("--bump %q isn't patch, minor, or major.", bump))
	}
	return fmt.Sprintf("%d.%d.%d", parts[0], parts[1], parts[2]), nil
}

// githubToken is the token release creates GitHub Releases with:
// GITHUB_TOKEN's, else the GitHub CLI's.
func githubToken() (string, error) {
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		return token, nil
	}
	if _, err := exec.LookPath("gh"); err == nil {
		if out, err := exec.Command("gh", "auth", "token").Output(); err == nil && len(bytes.TrimSpace(out)) > 0 {
			return string(bytes.TrimSpace(out)), nil
		}
	}
	return "", clierr.Precondition("release needs a GitHub token to create the GitHub Release. Set GITHUB_TOKEN to one that can write the repo's contents, or log in with `gh auth login`.")
}

// manifestWithVersion is manifest with its top-level version set to
// version, every other byte as it is.
func manifestWithVersion(manifest []byte, version string) ([]byte, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(manifest))
	if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '{' {
		return nil, errors.New("isn't a JSON object")
	}
	for dec.PeekKind() == '"' {
		key, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		isVersion := key.String() == "version"
		value, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		if isVersion {
			quoted, err := jsonkit.Marshal(version)
			if err != nil {
				return nil, err
			}
			end := int(dec.InputOffset())
			return slices.Concat(manifest[:end-len(value)], quoted, manifest[end:]), nil
		}
	}
	return nil, errors.New("has no version")
}

// commit makes r's commit and tags it: the template's manifest at r's
// version, and the index.json that lists the release, which it returns.
//
// The index is built from the release's tag, so the commit is made and
// tagged without the index first, then amended with it, and the tag moved
// to the amended commit. Nothing is pushed yet. The template's folder is
// the same in both commits, so the release's hash and what the index says of
// it hold for the amended one, and so does the index's updated_at, since the
// amended commit keeps the first one's date.
func (r templateRelease) commit(ctx context.Context) (templates.Release, error) {
	manifest := filepath.Join(r.repo, filepath.FromSlash(r.dir), "anfra-template.json")
	content, err := os.ReadFile(manifest) //nolint:gosec // G304: the template's own manifest
	if err != nil {
		return templates.Release{}, err
	}
	updated, err := manifestWithVersion(content, r.version)
	if err != nil {
		return templates.Release{}, fmt.Errorf("%s %w", manifest, err)
	}
	if err := os.WriteFile(manifest, updated, 0o644); err != nil { //nolint:gosec // G306: a public manifest
		return templates.Release{}, err
	}
	// The manifest may hold the version already, and the release still gets a
	// commit of its own, for its index.json.
	for _, args := range [][]string{
		{"add", "--", manifest},
		{"commit", "--quiet", "--allow-empty", "-m", r.tag},
		{"tag", r.tag},
	} {
		if _, err := git(r.repo, args...); err != nil {
			return templates.Release{}, err
		}
	}
	idx, _, err := buildIndex(ctx, r.repo, r.id, "")
	if err != nil {
		return templates.Release{}, err
	}
	entry := idx.Templates[r.id+"/"+r.dir]
	listed := slices.IndexFunc(entry.Releases, func(l templates.Release) bool { return l.Version == r.version })
	if listed < 0 {
		return templates.Release{}, fmt.Errorf("the index built from the tag %s doesn't list %s", r.tag, r.version)
	}
	body, err := jsonkit.MarshalIndent(idx)
	if err != nil {
		return templates.Release{}, err
	}
	if err := os.WriteFile(filepath.Join(r.repo, "index.json"), append(body, '\n'), 0o644); err != nil { //nolint:gosec // G306: a public index
		return templates.Release{}, err
	}
	if _, err := git(r.repo, "add", "index.json"); err != nil {
		return templates.Release{}, err
	}
	committed, err := git(r.repo, "log", "-1", "--format=%cI")
	if err != nil {
		return templates.Release{}, err
	}
	amend := exec.Command("git", "commit", "--quiet", "--amend", "--no-edit")
	amend.Dir = r.repo
	amend.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+committed)
	if out, err := amend.CombinedOutput(); err != nil {
		return templates.Release{}, fmt.Errorf("git commit --amend: %w: %s", err, bytes.TrimSpace(out))
	}
	if _, err := git(r.repo, "tag", "--force", r.tag); err != nil {
		return templates.Release{}, err
	}
	return entry.Releases[listed], nil
}

// publish creates the GitHub Release of r's tag, and uploads the tarball to
// it as asset, and is the release's page.
func (r templateRelease) publish(ctx context.Context, asset string, tarball []byte) (string, error) {
	body, err := jsonkit.Marshal(map[string]string{"tag_name": r.tag, "name": r.tag})
	if err != nil {
		return "", err
	}
	var created struct {
		Page      string `json:"html_url"`
		UploadURL string `json:"upload_url"`
	}
	if err := r.github(ctx, templateGitHubAPIURL+"/repos/"+r.id+"/releases", "application/json", body, &created); err != nil {
		return "", fmt.Errorf("create the GitHub Release: %w", err)
	}
	upload, _, _ := strings.Cut(created.UploadURL, "{")
	if err := r.github(ctx, upload+"?name="+url.QueryEscape(asset), "application/gzip", tarball, nil); err != nil {
		return created.Page, fmt.Errorf("upload %s: %w", asset, err)
	}
	return created.Page, nil
}

// github POSTs body to GitHub's API at u, and decodes its answer into out,
// unless it is nil.
func (r templateRelease) github(ctx context.Context, u, contentType string, body []byte, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return clierr.Unreachablef(clierr.GitHub, err, "GitHub didn't answer: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Message string `json:"message"`
		}
		_ = jsonkit.Unmarshal(answer, &e)
		return fmt.Errorf("GitHub answered %s: %s", resp.Status, cmp.Or(e.Message, strings.TrimSpace(string(answer))))
	}
	if out == nil {
		return nil
	}
	return jsonkit.Unmarshal(answer, out)
}

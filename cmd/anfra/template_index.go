package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/mod/semver"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

// templateIndexResult is index's result.
type templateIndexResult struct {
	Message    string   `json:"message"`
	Index      string   `json:"index" doc:"the index.json written"`
	Templates  []string `json:"templates" doc:"the templates indexed, by ID"`
	Unreleased []string `json:"unreleased" doc:"the templates left out because no tag releases them, by folder"`
}

func newTemplateIndexCmd() *cobra.Command {
	var out, baseURL, id string
	cmd := &cobra.Command{
		Use:     "index <repo>",
		Short:   "Build index.json for a templates repo, with a tarball per release",
		Example: "  anfra template index . --out site/templates",
		Long: "Build index.json for a templates repo: the index every gallery, the CLI and cloud read. <repo> is the\n" +
			"repo's checkout, with its tags.\n\n" +
			"Each template is released by a tag <folder>@<version>, such as ecommerce-overview@1.2.0, and a\n" +
			"template no tag releases is left out. For each release it writes the template's tarball under\n" +
			"--out's releases/ folder, as GitHub's archive of the tag would hold it, and lists its URL under\n" +
			"--base-url and its SHA-256. Per template the index has the manifest's keys, its rank in\n" +
			"featured.json, its latest release and when it was made, the files of each part with their sizes,\n" +
			"whether its models are portable, the fields its apps use per dataset, and per field what its apps\n" +
			"and its own modeling and data say of it, merged with the manifest's meaning. It reads the templates\n" +
			"as they are checked out, running their apps against their own data: it needs anfra-node and\n" +
			"canal-query.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			if id == "" {
				if id, err = repoID(repo); err != nil {
					return err
				}
			}
			idx, res, err := buildIndex(cmd.Context(), repo, id, out, baseURL)
			if err != nil {
				return templateFailed(err)
			}
			body, err := jsonkit.MarshalIndent(idx)
			if err != nil {
				return err
			}
			res.Index = filepath.Join(out, "index.json")
			if err := os.WriteFile(res.Index, append(body, '\n'), 0o644); err != nil { //nolint:gosec // G306: a public index
				return err
			}
			res.Message = fmt.Sprintf("Indexed %s into %s.", count(len(res.Templates), "template"), res.Index)
			for _, dir := range res.Unreleased {
				printWarning(cmd.ErrOrStderr(), "template_unreleased", fmt.Sprintf("Left %s out: no tag %s@<version> releases it.", dir, dir))
			}
			return writeResult(cmd, res)
		},
	}
	cmd.Flags().StringVar(&out, "out", ".", "the folder to write index.json and the releases' tarballs into")
	cmd.Flags().StringVar(&baseURL, "base-url", "https://anfra.ai/templates", "the URL --out is published at, which the tarballs' URLs start with")
	cmd.Flags().StringVar(&id, "id", "", "the repo as template IDs start, owner/repo (default: its origin remote's, on GitHub)")
	markPrettyOutput(cmd)
	resultIs[templateIndexResult](cmd)
	return cmd
}

// buildIndex indexes the templates of repo, a checkout whose templates have
// IDs under id, and writes their releases' tarballs into out.
func buildIndex(ctx context.Context, repo, id, out, baseURL string) (templates.Index, templateIndexResult, error) {
	idx := templates.Index{Templates: map[string]templates.IndexEntry{}}
	res := templateIndexResult{Templates: []string{}, Unreleased: []string{}}
	var featured []string
	if content, err := os.ReadFile(filepath.Join(repo, "featured.json")); err == nil { //nolint:gosec // G304: the repo's own file
		if err := jsonkit.Unmarshal(content, &featured); err != nil {
			return idx, res, fmt.Errorf("featured.json isn't a list of template IDs: %w", err)
		}
	}
	tags, err := git(repo, "tag", "--list")
	if err != nil {
		return idx, res, err
	}
	dirs, err := templates.TemplateDirs(os.DirFS(repo))
	if err != nil {
		return idx, res, err
	}
	for _, dir := range dirs {
		releases, err := templateReleases(repo, dir, path.Base(id), strings.Fields(tags), out, baseURL)
		if err != nil {
			return idx, res, err
		}
		if len(releases) == 0 {
			res.Unreleased = append(res.Unreleased, dir)
			continue
		}
		tid := id
		if dir != "." {
			tid = id + "/" + dir
		}
		var entry templates.IndexEntry
		err = withTemplateChecker(ctx, repo, dir, func(ctx context.Context, c templates.Checker) error {
			t, err := templates.ReadTemplate(os.DirFS(repo), dir)
			if err != nil {
				return err
			}
			entry, err = c.Entry(ctx, t)
			return err
		})
		if err != nil {
			return idx, res, fmt.Errorf("index %s: %w", dir, err)
		}
		latest := releases[len(releases)-1]
		entry.Releases, entry.Latest = releases, latest.Version
		if entry.UpdatedAt, err = git(repo, "log", "-1", "--format=%cI", latest.Commit); err != nil {
			return idx, res, err
		}
		entry.Featured = slices.Index(featured, tid) + 1
		idx.Templates[tid] = entry
		res.Templates = append(res.Templates, tid)
	}
	return idx, res, nil
}

// templateReleases are the releases of the template in dir, from its tags,
// oldest first, each with its tarball written under out.
func templateReleases(repo, dir, repoName string, tags []string, out, baseURL string) ([]templates.Release, error) {
	prefix := dir + "@"
	if dir == "." {
		prefix = repoName + "@"
	}
	var releases []templates.Release
	for _, tag := range tags {
		version, ok := strings.CutPrefix(tag, prefix)
		if !ok || !semver.IsValid("v"+version) {
			continue
		}
		commit, err := git(repo, "rev-list", "-n", "1", tag)
		if err != nil {
			return nil, err
		}
		tarball, err := archive(repo, dir, repoName+"-"+version, commit)
		if err != nil {
			return nil, err
		}
		name := path.Join("releases", tag+".tar.gz")
		to := filepath.Join(out, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil { //nolint:gosec // G301: public releases
			return nil, err
		}
		if err := os.WriteFile(to, tarball, 0o644); err != nil { //nolint:gosec // G306: a public release
			return nil, err
		}
		sum := sha256.Sum256(tarball)
		releases = append(releases, templates.Release{
			Version: version, Commit: commit, Tarball: strings.TrimSuffix(baseURL, "/") + "/" + name, SHA256: hex.EncodeToString(sum[:]),
		})
	}
	slices.SortFunc(releases, func(a, b templates.Release) int { return semver.Compare("v"+a.Version, "v"+b.Version) })
	return releases, nil
}

// archive is the template in dir at commit as GitHub archives a repo: every
// file under one top folder, top, and the commit in the global header. git
// writes the tar the same each time, and it is compressed with no name or
// time, so the same commit gives the same bytes.
func archive(repo, dir, top, commit string) ([]byte, error) {
	args := []string{"archive", "--format=tar", "--prefix=" + top + "/", commit}
	if dir != "." {
		args = append(args, "--", dir)
	}
	cmd := exec.Command("git", args...) //nolint:gosec // G204: git, with the repo's own tags
	cmd.Dir = repo
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	tar, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git archive %s: %w: %s", commit, err, strings.TrimSpace(stderr.String()))
	}
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	if _, err := gz.Write(tar); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// git runs git in repo, and is its output, trimmed.
func git(repo string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

var githubRemote = regexp.MustCompile(`github\.com[:/]([^/]+/[^/]+?)(\.git)?/?$`)

// repoID is repo's owner/name on GitHub, from its origin remote.
func repoID(repo string) (string, error) {
	url, err := git(repo, "remote", "get-url", "origin")
	if m := githubRemote.FindStringSubmatch(url); err == nil && m != nil {
		return m[1], nil
	}
	return "", clierr.Precondition("The repo's origin remote isn't on GitHub, so its template IDs aren't known. Pass --id owner/repo.")
}

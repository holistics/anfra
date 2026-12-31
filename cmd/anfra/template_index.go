package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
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
	var tarballs, id string
	cmd := &cobra.Command{
		Use:     "index <repo>",
		Short:   "Build index.json for a templates repo, from its release tags",
		Example: "  anfra template index .",
		Long: "Build index.json for a templates repo: the index `anfra template add` reads from the repo, as galleries\n" +
			"and cloud do. <repo> is the repo's checkout, with its tags. index writes index.json at the repo's root.\n" +
			"Commit it, and keep the repo public on GitHub: add reads index.json there, at the default branch, at\n" +
			"an older release's tag, or at the commit a <template>#<commit> names. `anfra template release` builds\n" +
			"index.json itself and commits it in the release's commit, so run index to build it again, such as\n" +
			"after featured.json changes.\n\n" +
			"Each template is a folder of the repo, released by a tag <folder>@<version>, such as\n" +
			"ecommerce-overview@1.2.0, on the history of the checked-out commit: a tag on another branch is left\n" +
			"out, as is a template no tag releases. A release's tarball is an asset of the GitHub Release of its\n" +
			"tag, named after the tag with each _ written __, each / written _-, each @ written _v and each +\n" +
			"written _p, since an asset's name keeps only letters, digits, and . - _: retail/ecommerce-overview@1.2.0\n" +
			"is the asset retail_-ecommerce-overview_v1.2.0.tar.gz.\n\n" +
			"The index lists each release's version, its tarball's URL, and the hash of the template's files as\n" +
			"the tag holds them, which add checks the tarball's files against. A release is listed once: one\n" +
			"that the committed index.json already lists is kept as listed, and index fails when the latest\n" +
			"release's tag no longer holds the files listed for it. --tarballs writes every release's tarball\n" +
			"into a folder, to upload, each built from its tag as GitHub's archive of the tag would hold the\n" +
			"template.\n\n" +
			"Per template the index has the manifest's keys, its rank in featured.json, its latest release and\n" +
			"when it was made, the files of each part with their sizes, the datasets each app lists, whether its\n" +
			"models are portable, and its models. Per app it says when add can't map it: an app of a template with\n" +
			"modeling that has neither an app declaration nor a template params block. The fields the apps use\n" +
			"are read from their app declarations and template params blocks, never from their code: per dataset\n" +
			"the fields used, and per field its kind, type, label and definition, the manifest's meaning, and\n" +
			"some of a text field's values from the template's data. It reads each template as its latest\n" +
			"release's tag holds it, and runs none of its apps: it needs anfra-node and canal-query. All of that\n" +
			"describes the latest release alone. An older release is described by the index.json committed at\n" +
			"its tag, which add reads when it installs that version.",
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
			idx, res, err := buildIndex(cmd.Context(), repo, id, tarballs)
			if err != nil {
				return templateFailed(err)
			}
			body, err := jsonkit.MarshalIndent(idx)
			if err != nil {
				return err
			}
			res.Index = filepath.Join(repo, "index.json")
			if err := os.WriteFile(res.Index, append(body, '\n'), 0o644); err != nil { //nolint:gosec // G306: a public index
				return err
			}
			res.Message = fmt.Sprintf("Indexed %s into %s.", count(len(res.Templates), "template"), res.Index)
			for _, dir := range res.Unreleased {
				printWarning(cmd.ErrOrStderr(), "template_unreleased", fmt.Sprintf("Left %s out: no tag %s@<version> on this branch releases it.", dir, dir))
			}
			return writeResult(cmd, res)
		},
	}
	cmd.Flags().StringVar(&tarballs, "tarballs", "", "a folder to write each release's tarball into, named as its GitHub Release asset, to upload")
	cmd.Flags().StringVar(&id, "id", "", "the repo as template IDs start, owner/repo (default: its origin remote's, on GitHub)")
	markPrettyOutput(cmd)
	resultIs[templateIndexResult](cmd)
	return cmd
}

// buildIndex indexes the templates of repo, a checkout whose templates have
// IDs under id, from the tags on its history, and writes their releases'
// tarballs into tarballs, unless it is "".
func buildIndex(ctx context.Context, repo, id, tarballs string) (templates.Index, templateIndexResult, error) {
	idx := templates.Index{Templates: map[string]templates.IndexEntry{}}
	res := templateIndexResult{Templates: []string{}, Unreleased: []string{}}
	var featured []string
	if content, err := os.ReadFile(filepath.Join(repo, "featured.json")); err == nil { //nolint:gosec // G304: the repo's own file
		if err := jsonkit.Unmarshal(content, &featured); err != nil {
			return idx, res, fmt.Errorf("featured.json isn't a list of template IDs: %w", err)
		}
	}
	tags, err := git(repo, "tag", "--merged", "HEAD")
	if err != nil {
		return idx, res, err
	}
	dirs, err := templates.TemplateDirs(os.DirFS(repo))
	if err != nil {
		return idx, res, err
	}
	published, err := publishedIndex(repo)
	if err != nil {
		return idx, res, err
	}
	for _, dir := range dirs {
		if dir == "." {
			continue
		}
		tid := id + "/" + dir
		releases, err := templateReleases(repo, dir, id, strings.Fields(tags), tarballs, published.Templates[tid].Releases)
		if err != nil {
			return idx, res, err
		}
		if len(releases) == 0 {
			res.Unreleased = append(res.Unreleased, dir)
			continue
		}
		latest := releases[len(releases)-1]
		tag := dir + "@" + latest.Version
		entry, err := releasedEntry(ctx, repo, dir, tag, latest.Hash)
		if err != nil {
			return idx, res, fmt.Errorf("index %s@%s: %w", dir, latest.Version, err)
		}
		entry.Releases, entry.Latest = releases, latest.Version
		if entry.UpdatedAt, err = git(repo, "log", "-1", "--format=%cI", tag); err != nil {
			return idx, res, err
		}
		entry.Featured = slices.Index(featured, tid) + 1
		idx.Templates[tid] = entry
		res.Templates = append(res.Templates, tid)
	}
	return idx, res, nil
}

// publishedIndex is the index.json committed at the checkout's HEAD: the
// one add reads, whose releases' tarballs are uploaded. It is empty when
// none is committed.
func publishedIndex(repo string) (templates.Index, error) {
	var idx templates.Index
	if _, err := git(repo, "cat-file", "-e", "HEAD:index.json"); err != nil {
		return idx, nil
	}
	body, err := git(repo, "show", "HEAD:index.json")
	if err != nil {
		return idx, err
	}
	if err := jsonkit.Unmarshal([]byte(body), &idx); err != nil {
		return idx, fmt.Errorf("the committed index.json can't be read: %w", err)
	}
	return idx, nil
}

// templateReleases are the releases of the template in dir, from tags,
// oldest first, each a release asset on GitHub of the repo id. A release
// published lists is kept as it is listed, since a release's line is
// written once. Every release's tarball is written into tarballs, unless it
// is "".
func templateReleases(repo, dir, id string, tags []string, tarballs string, published []templates.Release) ([]templates.Release, error) {
	prefix := dir + "@"
	var releases []templates.Release
	for _, tag := range tags {
		version, ok := releasedVersion(tag, prefix)
		if !ok {
			continue
		}
		asset, err := releaseAsset(tag)
		if err != nil {
			return nil, err
		}
		listed := slices.IndexFunc(published, func(p templates.Release) bool {
			return p.Version == version && p.Hash != "" && p.Tarball != ""
		})
		if listed >= 0 {
			releases = append(releases, published[listed])
		} else {
			t, tree, err := templateAt(repo, dir, tag)
			if err != nil {
				return nil, err
			}
			_ = os.RemoveAll(tree)
			hash, err := t.FilesHash()
			if err != nil {
				return nil, err
			}
			releases = append(releases, templates.Release{
				Version: version, Hash: hash,
				Tarball: "https://github.com/" + id + "/releases/download/" + url.PathEscape(tag) + "/" + asset,
			})
		}
		if tarballs == "" {
			continue
		}
		tarball, err := tagTarball(repo, dir, id, tag)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(tarballs, 0o755); err != nil { //nolint:gosec // G301: public releases
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(tarballs, asset), tarball, 0o644); err != nil { //nolint:gosec // G306: a public release
			return nil, err
		}
	}
	slices.SortFunc(releases, func(a, b templates.Release) int { return semver.Compare("v"+a.Version, "v"+b.Version) })
	return releases, nil
}

// tagTarball is the tarball of the release tag makes of the template in
// dir, of the repo id: the template as GitHub's archive of the tag holds it.
func tagTarball(repo, dir, id, tag string) ([]byte, error) {
	return archive(repo, dir, path.Base(id)+"-"+strings.TrimPrefix(tag, dir+"@"), tag)
}

// assetName is what GitHub keeps of a release asset's name as it is: it
// documents renaming "special characters", with no list, so only letters,
// digits and . - _ count.
var assetName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// assetEscapes write each character of a tag that an asset's name can't
// hold, and _ itself, as _ and one character. No escape starts another, so
// no two tags share a name.
var assetEscapes = strings.NewReplacer("_", "__", "/", "_-", "@", "_v", "+", "_p")

// releaseAsset is the name of the release asset of tag, a template's
// <folder>@<version>: the tag escaped by assetEscapes, and .tar.gz.
func releaseAsset(tag string) (string, error) {
	name := assetEscapes.Replace(tag) + ".tar.gz"
	if !assetName.MatchString(name) {
		return "", fmt.Errorf("the tag %s can't name a GitHub Release asset: name a template's folder with letters, digits, and . - _ / only", tag)
	}
	return name, nil
}

// archive is the template in dir at rev, a tag or a commit, as GitHub
// archives a repo: every file under one top folder, top, and the commit in
// the global header.
func archive(repo, dir, top, rev string) ([]byte, error) {
	body, err := gitTar(repo, dir, top+"/", rev)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	if _, err := gz.Write(body); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// templateAt is the template in dir as rev, a tag or a commit, holds it,
// read from a copy in a new folder, tree, which the caller removes.
func templateAt(repo, dir, rev string) (t templates.Template, tree string, err error) {
	body, err := gitTar(repo, dir, "", rev)
	if err != nil {
		return templates.Template{}, "", err
	}
	if tree, err = os.MkdirTemp("", "anfra-template-"); err != nil {
		return templates.Template{}, "", err
	}
	if t, err = readTar(body, tree, dir); err != nil {
		_ = os.RemoveAll(tree)
		return templates.Template{}, "", fmt.Errorf("git archive %s: %w", rev, err)
	}
	return t, tree, nil
}

// readTar unpacks tar, git's archive of the template in dir, into tree, and
// reads the template from there.
func readTar(body []byte, tree, dir string) (templates.Template, error) {
	tr := tar.NewReader(bytes.NewReader(body))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return templates.Template{}, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if !filepath.IsLocal(h.Name) {
			return templates.Template{}, fmt.Errorf("it holds the path %q", h.Name)
		}
		to := filepath.Join(tree, filepath.FromSlash(h.Name))
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return templates.Template{}, err
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			return templates.Template{}, err
		}
		if err := os.WriteFile(to, content, 0o600); err != nil {
			return templates.Template{}, err
		}
	}
	return templates.ReadTemplate(os.DirFS(tree), dir)
}

// releasedEntry is the index entry of the template in dir as tag holds it,
// so the index describes the release its tarball installs, not the
// checkout. The tag must hold the files that hash to hash, the release's as
// the index lists it, or the entry would describe other files than add
// installs. The template is read from a copy, where its data source opens
// its data at the copy, for its fields' samples.
func releasedEntry(ctx context.Context, repo, dir, tag, hash string) (templates.IndexEntry, error) {
	t, tree, err := templateAt(repo, dir, tag)
	if err != nil {
		return templates.IndexEntry{}, err
	}
	defer os.RemoveAll(tree)
	if held, err := t.FilesHash(); err != nil {
		return templates.IndexEntry{}, err
	} else if held != hash {
		return templates.IndexEntry{}, fmt.Errorf("the tag %s doesn't hold the files the committed index.json lists for that release, so the tag moved after the release. Their hash is %s, and index.json lists %s. Move the tag back to the release's commit, or release a new version", tag, held, hash)
	}
	staged := filepath.Join(tree, filepath.FromSlash(dir))
	if sources, ok := t.Files[templates.DataSourcesFile]; ok {
		// A relative path opens from where anfra runs, not from the template.
		abs := dataPath.ReplaceAll(sources, []byte("${1}"+filepath.ToSlash(staged)+"/example-data/"))
		if err := os.WriteFile(filepath.Join(staged, filepath.FromSlash(templates.DataSourcesFile)), abs, 0o600); err != nil {
			return templates.IndexEntry{}, err
		}
	}
	var entry templates.IndexEntry
	err = withTemplateToolsAt(ctx, staged, func(ctx context.Context, tools *templateTools) error {
		c := templates.Checker{Mapper: tools.mapper, Queries: tools.cc.Clients.Node}
		var err error
		entry, err = c.Entry(ctx, t, tools.catalog.Values)
		return err
	})
	return entry, err
}

// gitTar is git's tar of dir at rev, a tag or a commit, its paths under
// prefix.
func gitTar(repo, dir, prefix, rev string) ([]byte, error) {
	// Line endings are pinned, so the files don't follow this machine's git config.
	args := []string{"-c", "core.autocrlf=false", "-c", "core.eol=lf", "archive", "--format=tar", "--prefix=" + prefix, rev}
	if dir != "." {
		args = append(args, "--", dir)
	}
	cmd := exec.Command("git", args...) //nolint:gosec // G204: git, with the repo's own tags
	cmd.Dir = repo
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git archive %s: %w: %s", rev, err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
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

// dataPath is a data source's path to the template's data, which is
// relative.
var dataPath = regexp.MustCompile(`(path:\s*['"]?)example-data/`)

var githubRemote = regexp.MustCompile(`github\.com[:/]([^/]+/[^/]+?)(\.git)?/?$`)

// repoID is repo's owner/name on GitHub, from its origin remote.
func repoID(repo string) (string, error) {
	url, err := git(repo, "remote", "get-url", "origin")
	if m := githubRemote.FindStringSubmatch(url); err == nil && m != nil {
		return m[1], nil
	}
	return "", clierr.Precondition("The repo's origin remote isn't on GitHub, so its template IDs aren't known. Pass --id owner/repo.")
}

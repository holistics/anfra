package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/appserve"
	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/templates"
)

// templateCheckResult is check's result when every template passes.
type templateCheckResult struct {
	Message   string   `json:"message"`
	Templates []string `json:"templates" doc:"the templates checked, by folder"`
}

func newTemplateCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "check <dir>...",
		Short:   "Check templates before they are published",
		Example: "  anfra template check ecommerce-overview",
		Long: "Check templates before they are published: each <dir> is a template's folder in a templates repo,\n" +
			"the folder that holds its manifest.json. It fails naming the file and line, or the field, of every\n" +
			"problem it finds:\n\n" +
			"  - manifest.json is invalid or lists missing apps, preview.png is missing, or network isn't empty\n" +
			"  - modeling ships without data, or data without modeling, or the data source isn't DuckDB, under\n" +
			"    example-data/, and read-only with external access off\n" +
			"  - the data source is committed as .anfra/data_sources.yml.example: a template commits\n" +
			"    .anfra/data_sources.yml, which holds no credentials, and git must not ignore it\n" +
			"  - a model, dataset or data source has the same name as one in another template of the repo, with\n" +
			"    other content\n" +
			"  - an app loads a file of the template with <script src>, or uses the SDK in an inline handler\n" +
			"  - with modeling: an app that isn't strict, uses aql.raw, writes a string in a hole, or has a\n" +
			"    fragment that doesn't read; an app whose <meta name=\"anfra-datasets\"> doesn't list exactly the\n" +
			"    datasets its Anfra.dataset calls name; two datasets defining the same bare field name; a startup\n" +
			"    query that doesn't validate against the template's own modeling and data, or has a column\n" +
			"    without an alias; a metric the apps use without a description in the manifest's fields\n" +
			"  - without modeling: an app that names a dataset or a field, or that lacks\n" +
			"    <meta name=\"anfra-datasets\" content=\"\">, an empty list, which add fills in with the user's datasets\n" +
			"  - the manifest's fields describe a field no query uses\n\n" +
			"The repo is the nearest folder above <dir> with featured.json or .git. Startup queries are read by\n" +
			"running each app as anfra serve does, against the template's modeling, in a sandbox.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := checkTemplates(cmd.Context(), args)
			if err != nil {
				return err
			}
			return writeResult(cmd, res)
		},
	}
	markPrettyOutput(cmd)
	resultIs[templateCheckResult](cmd)
	return cmd
}

// checkTemplates checks the template folders dirs, and fails listing every
// problem it finds.
func checkTemplates(ctx context.Context, dirs []string) (templateCheckResult, error) {
	res := templateCheckResult{Templates: []string{}}
	var failed []string
	var findings []templates.Finding
	for _, arg := range dirs {
		repo, dir, err := templatesRepoOf(arg)
		if err != nil {
			return res, err
		}
		t, err := templates.ReadTemplate(os.DirFS(repo), dir)
		if err != nil {
			return res, templateFailed(err)
		}
		var found []templates.Finding
		err = withTemplateChecker(ctx, filepath.Join(repo, filepath.FromSlash(dir)), t, func(ctx context.Context, c templates.Checker) error {
			var err error
			found, err = c.Check(ctx, os.DirFS(repo), dir)
			return err
		})
		if err != nil {
			return res, templateFailed(err)
		}
		found = append(found, ignoredDataSource(filepath.Join(repo, filepath.FromSlash(dir)), t)...)
		res.Templates = append(res.Templates, dir)
		for _, f := range found {
			f.File = filepath.ToSlash(filepath.Join(dir, f.File))
			findings = append(findings, f)
			failed = append(failed, f.String())
		}
	}
	if len(findings) > 0 {
		return res, commandFailedWith(fmt.Sprintf("The templates can't be published: %s.", count(len(findings), "problem")+"\n  - "+strings.Join(failed, "\n  - ")), map[string]any{"problems": findings})
	}
	res.Message = fmt.Sprintf("Checked %s: no problem found.", count(len(res.Templates), "template"))
	return res, nil
}

// ignoredDataSource is check's finding on t, the template in dir, when it
// ships data whose data source git ignores, as anfra init's .gitignore has
// it: a release is a git tag, so it would ship the data without it. A file
// git doesn't track yet but doesn't ignore is left to the author to commit,
// since release refuses a checkout with changes.
func ignoredDataSource(dir string, t templates.Template) []templates.Finding {
	if _, ok := t.Files[templates.DataSourcesFile]; !ok || !t.Shipped().Data {
		return nil
	}
	if _, err := git(dir, "check-ignore", "-q", templates.DataSourcesFile); err != nil {
		return nil
	}
	return []templates.Finding{{File: templates.DataSourcesFile, Message: "git ignores the data source, so a release would ship the data without it. Commit it with `git add -f " + templates.DataSourcesFile + "`, or stop ignoring it in .gitignore"}}
}

// templatesRepoOf is the templates repo that holds the template folder arg,
// and the folder within it, slash-separated: the nearest folder above it
// with featured.json or .git, else its parent.
func templatesRepoOf(arg string) (string, string, error) {
	abs, err := filepath.Abs(arg)
	if err != nil {
		return "", "", err
	}
	if _, err := os.Stat(filepath.Join(abs, "manifest.json")); err != nil {
		return "", "", clierr.Precondition("%s has no manifest.json, so it isn't a template's folder.", arg)
	}
	repo := filepath.Dir(abs)
	for d := abs; ; d = filepath.Dir(d) {
		if exists(filepath.Join(d, "featured.json")) || exists(filepath.Join(d, ".git")) {
			repo = d
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	rel, err := filepath.Rel(repo, abs)
	if err != nil {
		return "", "", err
	}
	return repo, filepath.ToSlash(rel), nil
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// withTemplateChecker runs fn with a checker of t, the template in dir:
// anfra-node reads its apps, and, when it ships modeling, its own stack,
// staged as a repo of its own in anfra's folder, answers for its modeling
// and data.
func withTemplateChecker(ctx context.Context, dir string, t templates.Template, fn func(context.Context, templates.Checker) error) error {
	staged, err := stageTemplate(dir, t)
	if err != nil {
		return err
	}
	return withRepoAt(ctx, staged, false, func(ctx context.Context, h hostContext) error {
		node := anfranode.New(h.cfg)
		if err := startSidecar(ctx, anfranode.Name, node.Start); err != nil {
			return err
		}
		defer node.Close(ctx)
		c := templates.Checker{Parser: node.Client()}
		if !t.Shipped().Modeling {
			return fn(ctx, c)
		}
		reader, err := declarationReader()
		if err != nil {
			return err
		}
		catalog := &repoCatalog{h: h, cc: h.commandContext(command.Clients{Node: node.Client()})}
		defer catalog.close()
		c.Stack = templateStack{catalog, reader}
		return fn(ctx, c)
	})
}

// stageTemplate writes t's files into a folder of anfra's own for the
// template at dir, with its data sources opening its staged data, so its
// modeling and data read as a repo. The folder is the same for the same
// template, so its caches are kept between runs.
func stageTemplate(dir string, t templates.Template) (string, error) {
	sum := sha256.Sum256([]byte(dir))
	staged := filepath.Join(home.Dir(), "templates", "check", hex.EncodeToString(sum[:8]))
	if err := os.RemoveAll(staged); err != nil {
		return "", err
	}
	files := maps.Clone(t.Files)
	// A relative path opens from where anfra runs, not from the repo, so the
	// data is opened at the staged copy.
	if sources, ok := t.Files[".anfra/data_sources.yml"]; ok {
		files[".anfra/data_sources.yml"] = bytes.ReplaceAll(sources, []byte("path: example-data/"), []byte("path: "+filepath.ToSlash(staged)+"/example-data/"))
	}
	for p, content := range files {
		to := filepath.Join(staged, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil { //nolint:gosec // G301: a copy of a public template
			return "", err
		}
		if err := os.WriteFile(to, content, 0o644); err != nil { //nolint:gosec // G306: a copy of a public template
			return "", err
		}
	}
	return staged, nil
}

// declarationBundle is the SDK's declaration bundle: the one this binary
// embeds from the SDK build anfra serve serves. Tests set the SDK's build.
var declarationBundle = appserve.DeclarationBundle

var declarationReader = sync.OnceValues(func() (*appdeclaration.Reader, error) {
	bundle, ok := declarationBundle()
	if !ok {
		return nil, errors.New("this anfra was built without its Data App pages, which hold the SDK it runs apps with to read their startup queries. From the anfra repository, run pnpm build:web, then build anfra again")
	}
	return appdeclaration.NewReader(bundle)
})

// templateStack is a template's own modeling and data, staged as a repo:
// its catalog, and its apps run in the declaration reader.
type templateStack struct {
	*repoCatalog
	reader *appdeclaration.Reader
}

func (s templateStack) Compile(ctx context.Context, dataset, aql string) (templates.Compiled, error) {
	var compiled templates.Compiled
	if err := s.op(ctx, "query.compile", map[string]any{"dataset": dataset, "query": aql}, &compiled); err != nil {
		return templates.Compiled{}, compileFailure(dataset, err)
	}
	return compiled, nil
}

func (s templateStack) Declare(ctx context.Context, app []byte) (appdeclaration.Result, error) {
	var shown anfranode.ShowResult
	if err := s.op(ctx, "show", map[string]any{}, &shown); err != nil {
		return appdeclaration.Result{}, err
	}
	var datasets []anfranode.ShowDataset
	if shown.Object.Repo != nil {
		datasets = shown.Object.Repo.Datasets
	}
	return s.reader.Read(ctx, app, datasets)
}

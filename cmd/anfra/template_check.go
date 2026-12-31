package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/templates"
)

// templateCheckResult is check's result when no template has an error.
type templateCheckResult struct {
	Message   string              `json:"message"`
	Templates []string            `json:"templates" doc:"the templates checked, by folder"`
	Warnings  []templates.Finding `json:"warnings" doc:"what the templates could do better, which doesn't keep them from being released, each with its file and line"`
}

func newTemplateCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "check <dir>...",
		Short:   "Check templates before they are released",
		Example: "  anfra template check ecommerce-overview",
		Long: "Check templates before they are released. Each <dir> is a template's folder in a templates repo, the\n" +
			"folder that holds its anfra-template.json. check reads the apps as text and runs none of them. It fails when\n" +
			"it finds an error, naming the file and line of each, and lists warnings without failing.\n\n" +
			"Errors:\n" +
			"  - what `anfra template add` refuses, with add's message: a file a template can't hold, a file over its\n" +
			"    size limit, a release over 2,000 entries, 256 MiB unpacked or 100 MiB compressed, a data source that\n" +
			"    isn't a read-only DuckDB file under example-data/, and modeling that doesn't compile on its own or\n" +
			"    queries another data source\n" +
			"  - an invalid anfra-template.json, no preview.png, modeling without data or data without modeling, a data\n" +
			"    source git ignores, and a model, dataset or data source another template of the repo has with other\n" +
			"    content\n" +
			"  - an app with a <script type=\"application/anfra-template\">, which an install wrote\n" +
			"  - with modeling, in an app declaration: AQL that isn't between backticks or can't be read, a query that\n" +
			"    doesn't validate against the template's modeling with AQL v2, a column without an alias, a name a\n" +
			"    query defines (a column, const, metric, dimension, function or parameter) that its dataset has too,\n" +
			"    unless it's a column that is that field (revenue: revenue), and a control on a field the dataset lacks\n" +
			"  - with modeling, in a template params block: a dataset, model or field the modeling doesn't have\n" +
			"  - with modeling: anfra-datasets that doesn't list exactly the datasets the app declaration and the\n" +
			"    template params block name, and a model named like a dataset-level field\n" +
			"  - without modeling: an app declaration, a template params block, or anfra-datasets that isn't\n" +
			"    content=\"\"\n\n" +
			"Warnings:\n" +
			"  - an app with neither an app declaration nor a template params block, which add can't map\n" +
			"  - a model.field or dataset: '…' of the template in an app's code, which add doesn't rewrite\n" +
			"  - a metric the apps use that the manifest's fields don't describe, and a field described that no app\n" +
			"    uses\n\n" +
			"The repo is the nearest folder above <dir> with featured.json or .git. check needs anfra-node.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := checkTemplates(cmd.Context(), args)
			if err != nil {
				return err
			}
			for _, w := range res.Warnings {
				printWarning(cmd.ErrOrStderr(), "template_warning", w.String())
			}
			return writeResult(cmd, res)
		},
	}
	markPrettyOutput(cmd)
	resultIs[templateCheckResult](cmd)
	return cmd
}

// checkTemplates checks the template folders dirs, and fails listing every
// error it finds, and the warnings.
func checkTemplates(ctx context.Context, dirs []string) (templateCheckResult, error) {
	res := templateCheckResult{Templates: []string{}, Warnings: []templates.Finding{}}
	var errs []templates.Finding
	for _, arg := range dirs {
		repo, dir, err := templatesRepoOf(arg)
		if err != nil {
			return res, err
		}
		var found []templates.Finding
		err = withTemplateChecker(ctx, filepath.Join(repo, filepath.FromSlash(dir)), func(ctx context.Context, c templates.Checker) error {
			var err error
			found, err = c.Check(ctx, os.DirFS(repo), dir)
			return err
		})
		if err != nil {
			return res, templateFailed(err)
		}
		found = append(found, ignoredDataSource(filepath.Join(repo, filepath.FromSlash(dir)))...)
		res.Templates = append(res.Templates, dir)
		for _, f := range found {
			f.File = filepath.ToSlash(filepath.Join(dir, f.File))
			if f.Severity == templates.Error {
				errs = append(errs, f)
			} else {
				res.Warnings = append(res.Warnings, f)
			}
		}
	}
	if len(errs) > 0 {
		lines := make([]string, len(errs))
		for i, f := range errs {
			lines[i] = f.String()
		}
		return res, commandFailedWith(fmt.Sprintf("The templates can't be released: %s.\n  - %s", count(len(errs), "error"), strings.Join(lines, "\n  - ")),
			map[string]any{"problems": errs, "warnings": res.Warnings})
	}
	res.Message = fmt.Sprintf("Checked %s: no error found.", count(len(res.Templates), "template"))
	if len(res.Warnings) > 0 {
		res.Message = fmt.Sprintf("Checked %s: no error found, and %s.", count(len(res.Templates), "template"), count(len(res.Warnings), "warning"))
	}
	return res, nil
}

// ignoredDataSource is check's finding on the template in dir when git
// ignores its data source, as anfra init's .gitignore does: a release is a
// git tag, so it would ship the data without it.
func ignoredDataSource(dir string) []templates.Finding {
	if !exists(filepath.Join(dir, filepath.FromSlash(templates.DataSourcesFile))) {
		return nil
	}
	if _, err := git(dir, "check-ignore", "-q", templates.DataSourcesFile); err != nil {
		return nil
	}
	return []templates.Finding{{File: templates.DataSourcesFile, Severity: templates.Error, Message: "git ignores the data source, so a release would ship the data without it. Commit it with `git add -f " + templates.DataSourcesFile + "`, or stop ignoring it in .gitignore"}}
}

// templatesRepoOf is the templates repo that holds the template folder arg,
// and the folder within it, slash-separated: the nearest folder above it
// with featured.json or .git, else its parent.
func templatesRepoOf(arg string) (string, string, error) {
	abs, err := filepath.Abs(arg)
	if err != nil {
		return "", "", err
	}
	if !exists(filepath.Join(abs, "anfra-template.json")) {
		return "", "", clierr.Precondition("%s has no anfra-template.json, so it isn't a template's folder.", arg)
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

// withTemplateChecker runs fn with a checker that starts anfra-node for the
// template in dir.
func withTemplateChecker(ctx context.Context, dir string, fn func(context.Context, templates.Checker) error) error {
	return withRepoAt(ctx, dir, hostOptions{}, func(ctx context.Context, h hostContext) error {
		node := anfranode.New(h.cfg, h.nodeCfg)
		if err := startSidecar(ctx, anfranode.Name, node.Start); err != nil {
			return err
		}
		defer node.Close(ctx)
		client := node.Client()
		return fn(ctx, templates.Checker{Mapper: templates.Mapper{Parser: client, Compiler: client}, Queries: client})
	})
}

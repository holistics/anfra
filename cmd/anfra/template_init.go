package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
)

// templateRepoFiles are what init and new write into a templates repo.
//
//go:embed templaterepo
var templateRepoFiles embed.FS

func templateRepoFile(name string) []byte {
	content, err := templateRepoFiles.ReadFile("templaterepo/" + name)
	if err != nil {
		panic(err)
	}
	return content
}

// templateInitResult is template init's result.
type templateInitResult struct {
	Message string     `json:"message"`
	Dir     string     `json:"dir" doc:"the templates repo's folder, absolute"`
	Files   []initFile `json:"files" doc:"the repo's files init sets up, and whether it made each or found it there"`
}

func newTemplateInitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "init [dir]",
		Short:   "Set up a templates repo",
		Example: "  anfra template init my-templates",
		Long: "Set up a templates repo in dir, the current folder by default: a git repo of Data App templates, which\n" +
			"anfra template add installs from. init writes:\n\n" +
			"  featured.json                      the templates the gallery shows first, by ID, which marks a templates repo\n" +
			"  README.md                          how to write, check and release a template\n" +
			"  .github/workflows/templates.yml    checks templates on pull requests and versions on pushes, and releases\n" +
			"                                     a template from a button in GitHub Actions\n\n" +
			"It runs git init, on a main branch, when dir isn't in a git repo. It keeps every file that is there already, so running it\n" +
			"again adds only what is missing. Then add a template with `anfra template new <folder>`.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			res, err := initTemplatesRepo(dir)
			if err != nil {
				return err
			}
			return writeResult(cmd, res)
		},
	}
	markPrettyOutput(cmd)
	resultIs[templateInitResult](cmd)
	return cmd
}

// initTemplatesRepo writes what dir lacks of a templates repo, and makes it a
// git repo unless it is in one.
func initTemplatesRepo(dir string) (templateInitResult, error) {
	res := templateInitResult{Files: []initFile{}}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return res, err
	}
	res.Dir = abs
	if err := os.MkdirAll(abs, 0o755); err != nil { //nolint:gosec // G301: a repo's folder
		return res, clierr.Precondition("Can't make the folder %s: %v.", dir, err)
	}
	if _, err := git(abs, "rev-parse", "--git-dir"); err != nil {
		if _, err := git(abs, "init", "-q", "-b", "main"); err != nil {
			return res, err
		}
		res.Files = append(res.Files, initFile{Path: ".git", Changed: true})
	}
	steps := []initStep{
		{"featured.json", writeNew([]byte("[]\n"), 0o644)},
		{"README.md", writeNew(templateRepoFile("README.md"), 0o644)},
		{".github/workflows/templates.yml", writeNew(templateRepoFile("templates.yml"), 0o644)},
	}
	var files initResult
	if err := runSteps(abs, steps, &files); err != nil {
		return res, err
	}
	res.Files = append(res.Files, files.Files...)
	var made, kept []string
	for _, f := range res.Files {
		if f.Changed {
			made = append(made, f.Path)
		} else {
			kept = append(kept, f.Path)
		}
	}
	where := "this folder"
	if filepath.Clean(dir) != "." {
		where = dir
	}
	switch {
	case len(made) == 0:
		res.Message = fmt.Sprintf("Nothing changed: %s is a templates repo already.", where)
	case len(kept) == 0:
		res.Message = fmt.Sprintf("Set up a templates repo in %s. Add a template with `anfra template new <folder>`.", where)
	default:
		res.Message = fmt.Sprintf("Added %s to the templates repo in %s, and kept %s, which were there already.", strings.Join(made, ", "), where, strings.Join(kept, ", "))
	}
	return res, nil
}

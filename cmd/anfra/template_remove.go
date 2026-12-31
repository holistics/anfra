package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/publish"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

// templateRemoveResult is remove's result.
type templateRemoveResult struct {
	Message     string         `json:"message" doc:"the outcome, in a sentence"`
	Install     string         `json:"install,omitempty" doc:"the install's ID. Absent for an install with no app, named by its template"`
	Template    string         `json:"template" doc:"the template it was installed from"`
	Deleted     []string       `json:"deleted" doc:"the files deleted, in order"`
	Kept        []templateKept `json:"kept" doc:"the install's files that were kept, each with why, in order"`
	DataSources []string       `json:"data_sources" doc:"the data sources removed from .anfra/data_sources.yml and its example, with the data files they read"`
}

// templateKept is a file of an install that remove keeps, and why.
type templateKept struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

func newTemplateRemoveCmd() *cobra.Command {
	var modeling bool
	cmd := &cobra.Command{
		Use:   "remove <install>",
		Short: "Remove an installed template: its apps you didn't edit, and its modeling and data if nothing uses them",
		Example: "  anfra template remove k7f3q9x2\n" +
			"  anfra template remove apps/ecommerce-overview\n" +
			"  anfra template remove <owner>/anfra-templates/ecommerce-overview@1.2.0 --modeling",
		Long: "Remove an installed template: its apps you didn't edit, and its modeling and data if nothing uses them.\n\n" +
			"<install> is the install's ID, which anfra template add printed and each of its apps' template block\n" +
			"holds, or one of its apps, or a folder holding its apps. A folder with apps of several installs is\n" +
			"refused, listing them. An install with no app is named by its template, owner/repo/path@version, which\n" +
			"is refused while apps that came with the template's modeling or data are in the repo, listing their installs.\n\n" +
			"remove finds the install's apps wherever they were moved. It deletes those you didn't edit, and keeps\n" +
			"and names those you did. Two apps that say they are the same app of the install are both kept.\n\n" +
			"For an install with the template's modeling and data, remove fetches the template at the commit it was\n" +
			"installed from, and offers to delete its files that are still the same and that nothing left in the\n" +
			"repo uses, with the data sources that read its data. It asks first, since a teammate's apps in folders\n" +
			"you can't read could use them. Without a terminal, it deletes them only with --modeling. A template\n" +
			"installed from a folder, or one that can't be fetched, keeps them.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTemplateRemove(cmd, args[0], modeling)
		},
	}
	cmd.Flags().BoolVar(&modeling, "modeling", false, "without a terminal, delete the template's modeling and data that nothing uses, without asking")
	markPrettyOutput(cmd)
	resultIs[templateRemoveResult](cmd)
	markInteractable(cmd)
	return cmd
}

// installedBlocks are the blocks of the repo's Data Apps at dir, by path, and
// every app's content.
func installedBlocks(dir string) (map[string]*templates.AppBlock, map[string][]byte, error) {
	blocks, apps := map[string]*templates.AppBlock{}, map[string][]byte{}
	err := filepath.WalkDir(filepath.Join(dir, repoformat.AppsDir), func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !repoformat.DataApp(rel) {
			return nil
		}
		content, err := os.ReadFile(p) //nolint:gosec // G304: a Data App under the repo's apps/
		if err != nil {
			return err
		}
		apps[rel] = content
		if b, _ := templates.ReadAppBlock(content); b != nil {
			blocks[rel] = b
		}
		return nil
	})
	return blocks, apps, err
}

// removed is what remove names: an install by its ID, or one with no app by
// its template.
type removed struct {
	id  string
	ref templates.Ref
}

// findInstall is the install arg names among blocks: by its ID, an app or a
// folder of its apps, or, for an install with no app, its template.
func findInstall(dir, arg string, blocks map[string]*templates.AppBlock) (removed, error) {
	ids := func(match func(p string, b *templates.AppBlock) bool) []string {
		var out []string
		for _, p := range sortedKeys(blocks) {
			if match(p, blocks[p]) && !slices.Contains(out, blocks[p].Install) {
				out = append(out, blocks[p].Install)
			}
		}
		return out
	}
	one := func(found []string, what string) (removed, bool, error) {
		switch len(found) {
		case 0:
			return removed{}, false, nil
		case 1:
			return removed{id: found[0]}, true, nil
		}
		var lines []string
		for _, id := range found {
			lines = append(lines, "  "+id+": "+describeInstall(id, blocks))
		}
		return removed{}, true, clierr.Precondition("%s holds apps of %d installs, so nothing was removed. Name one by its ID:\n%s", what, len(found), strings.Join(lines, "\n"))
	}
	if r, ok, err := one(ids(func(_ string, b *templates.AppBlock) bool { return b.Install == arg }), arg); ok {
		return r, err
	}
	abs, err := filepath.Abs(arg)
	if err != nil {
		return removed{}, err
	}
	if rel, err := filepath.Rel(dir, abs); err == nil && filepath.IsLocal(rel) {
		rel = filepath.ToSlash(rel)
		if r, ok, err := one(ids(func(p string, _ *templates.AppBlock) bool { return p == rel || strings.HasPrefix(p, rel+"/") }), arg); ok {
			return r, err
		}
	}
	if ref, err := templates.ParseRef(arg); err == nil {
		if ref.Version == "" && ref.Commit == "" {
			return removed{}, refused("install", "invalid", fmt.Sprintf("A template names only an install with no app, by its version: %s@<version>. Name an install with apps by its ID, one of its apps, or a folder of its apps.", ref.ID))
		}
		// An app that came with the template's modeling or data may use them
		// without listing a dataset, so they stay until its install goes, of
		// whatever version: two versions can share files.
		withModeling := ids(func(_ string, b *templates.AppBlock) bool {
			return b.Template == ref.ID && (slices.Contains(b.Parts, "modeling") || slices.Contains(b.Parts, "data"))
		})
		if len(withModeling) > 0 {
			var lines []string
			for _, id := range withModeling {
				lines = append(lines, "  "+id+": "+describeInstall(id, blocks))
			}
			return removed{}, clierr.Precondition("Apps that came with %s's modeling and data are still in your repo, so nothing was removed. Remove their install by its ID, which takes them too:\n%s", ref.ID, strings.Join(lines, "\n"))
		}
		return removed{ref: ref}, nil
	}
	return removed{}, refused("install", "invalid", fmt.Sprintf("No app of yours was installed as %s. Name an install by its ID, one of its apps, a folder of its apps, or its template, owner/repo/path@version.", arg))
}

// describeInstall is the install id as the user knows it: its template, and
// where its apps are.
func describeInstall(id string, blocks map[string]*templates.AppBlock) string {
	var where []string
	template := ""
	for _, p := range sortedKeys(blocks) {
		if blocks[p].Install == id {
			template = blocks[p].Template
			where = append(where, p)
		}
	}
	return template + ", in " + strings.Join(where, ", ")
}

func runTemplateRemove(cmd *cobra.Command, arg string, modelingFlag bool) error {
	dir, err := templateRepoDir()
	if err != nil {
		return err
	}
	blocks, apps, err := installedBlocks(dir)
	if err != nil {
		return err
	}
	r, err := findInstall(dir, arg, blocks)
	if err != nil {
		return err
	}
	res := templateRemoveResult{Install: r.id, Deleted: []string{}, Kept: []templateKept{}, DataSources: []string{}}
	ref, parts := r.ref, []string{"modeling", "data"}
	if r.id != "" {
		parts = nil
		installed := map[templates.InstalledApp][]string{}
		for _, p := range sortedKeys(blocks) {
			b := blocks[p]
			if b.Install != r.id {
				continue
			}
			ref = templates.Ref{ID: b.Template, Version: b.Version, Commit: b.Commit}
			parts = append(parts, b.Parts...)
			app := templates.InstalledApp{Install: b.Install, File: b.File}
			installed[app] = append(installed[app], p)
		}
		for _, copies := range installed {
			for _, p := range copies {
				switch {
				case len(copies) > 1:
					res.Kept = append(res.Kept, templateKept{p, fmt.Sprintf("these apps all say they are the same app of the install, so remove can't tell which it installed: %s", strings.Join(copies, ", "))})
				case templates.Hash(apps[p]) != blocks[p].Hash:
					res.Kept = append(res.Kept, templateKept{p, "you edited it since it was installed"})
				default:
					res.Deleted = append(res.Deleted, p)
				}
			}
		}
	}
	res.Template = ref.ID
	if ref.Version != "" {
		res.Template += "@" + ref.Version
	}
	var removal templates.Removal
	if slices.Contains(parts, "modeling") || slices.Contains(parts, "data") {
		left := map[string][]byte{}
		for p, content := range apps {
			if !slices.Contains(res.Deleted, p) {
				left[p] = content
			}
		}
		if removal, err = stackRemoval(cmd, dir, ref, left, modelingFlag); err != nil {
			return err
		}
		for _, k := range removal.Kept {
			res.Kept = append(res.Kept, templateKept{k.Name, k.Reason})
		}
		res.Deleted = append(res.Deleted, removal.Files...)
	}
	slices.Sort(res.Deleted)
	slices.SortFunc(res.Kept, func(a, b templateKept) int { return strings.Compare(a.Path, b.Path) })
	if res.DataSources, err = deleteInstalled(dir, res.Deleted); err != nil {
		return err
	}
	for _, k := range res.Kept {
		printWarning(cmd.ErrOrStderr(), "template_file_kept", fmt.Sprintf("Kept %s, because %s. Delete it yourself if you don't need it.", k.Path, k.Reason))
	}
	name := res.Install
	if name == "" {
		name = res.Template
	}
	res.Message = fmt.Sprintf("Removed %s: %s deleted, %d kept.", name, count(len(res.Deleted), "file"), len(res.Kept))
	return writeResult(cmd, res)
}

// stackRemoval is the template's modeling and data to delete from the repo at
// dir, as ref's files set against it and left, the apps that stay. They go
// once the user confirms, or with --modeling without a terminal. A template
// installed from a folder, or that can't be fetched, keeps them all.
func stackRemoval(cmd *cobra.Command, dir string, ref templates.Ref, left map[string][]byte, confirmed bool) (templates.Removal, error) {
	if strings.HasPrefix(ref.ID, "local:") {
		printWarning(cmd.ErrOrStderr(), "template_modeling_kept", fmt.Sprintf("Kept the modeling and data of %s, because it was installed from a folder, which remove can't read again. Delete them yourself if nothing uses them.", ref.ID))
		return templates.Removal{}, nil
	}
	if ref.Commit != "" {
		ref.Version = ""
	}
	t, err := newTemplateFetcher().Fetch(cmd.Context(), ref)
	if err != nil {
		printWarning(cmd.ErrOrStderr(), "template_modeling_kept", fmt.Sprintf("Kept the modeling and data of %s, because the template can't be fetched to tell which files are still its own. Delete them yourself if nothing uses them.", ref.ID), sentence(err))
		return templates.Removal{}, nil
	}
	var r templates.Removal
	err = withTemplateTools(cmd.Context(), func(ctx context.Context, tools *templateTools) error {
		repo, err := templates.ReadRepo(dir)
		if err != nil {
			return err
		}
		repo.ID = tools.h.repo.ID
		r, err = tools.mapper.Removal(ctx, t, repo, left)
		return templateFailed(err)
	})
	if err != nil || len(r.Files) == 0 {
		return r, err
	}
	terminal := newAuthTerminal(cmd.InOrStdin(), cmd.ErrOrStderr())
	if terminal.interactive {
		prompt, _ := stdinQuestions(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr())
		fmt.Fprintf(terminal.out, "These files of the template's modeling and data are still its own, and nothing in your repo uses them:\n  %s\n", strings.Join(r.Files, "\n  "))
		confirmed, _ = publish.Confirm(prompt, "Delete them? A teammate's apps in folders you can't read may still use them")
	}
	if !confirmed {
		why := "remove deletes the template's modeling and data only when you confirm, or pass --modeling"
		for _, p := range r.Files {
			r.Kept = append(r.Kept, templates.Resolved{Name: p, Reason: why})
		}
		r.Files = nil
	}
	return r, nil
}

// deleteInstalled deletes paths from the repo at dir, the folders they leave
// empty, and the data sources that read one of them, whose names it returns.
func deleteInstalled(dir string, paths []string) ([]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	names := []string{}
	var undo []func()
	err = editDataSources(root, &undo, func(content []byte) ([]byte, error) {
		out, removed, err := templates.RemoveDataSourcesOf(content, paths)
		for _, n := range removed {
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
		return out, err
	})
	if err != nil {
		for _, u := range slices.Backward(undo) {
			u()
		}
		return nil, err
	}
	for _, p := range paths {
		if err := root.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for folder := path.Dir(p); folder != "." && !slices.Contains(initLayout, folder); folder = path.Dir(folder) {
			if root.Remove(folder) != nil {
				break
			}
		}
	}
	slices.Sort(names)
	return names, nil
}

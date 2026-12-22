package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/shared/templates"
)

// findInstall is the install arg names in rec: by its name, or, when only
// one install has it, by its template or a folder its apps are in, such as
// apps/ecommerce-overview.
func findInstall(rec templates.Record, arg string) (string, templates.Install, error) {
	if in, ok := rec.Installs[arg]; ok {
		return arg, in, nil
	}
	folder := path.Clean(filepath.ToSlash(arg))
	var of []string
	for name, in := range rec.Installs {
		if in.Template == arg || hasAppIn(in, folder) {
			of = append(of, name)
		}
	}
	if len(of) == 1 {
		return of[0], rec.Installs[of[0]], nil
	}
	names := slices.Sorted(maps.Keys(rec.Installs))
	switch {
	case len(of) > 1:
		slices.Sort(of)
		return "", templates.Install{}, clierr.Precondition("%s names %d installs, %s. Name one by its name.", arg, len(of), strings.Join(of, ", "))
	case len(names) == 0:
		return "", templates.Install{}, clierr.Precondition("%s records no install: no template was added to this repo.", templates.RecordFile)
	}
	return "", templates.Install{}, clierr.Precondition("%s records no install %s. Its installs are %s.", templates.RecordFile, arg, strings.Join(names, ", "))
}

// hasAppIn reports whether one of in's apps is in folder.
func hasAppIn(in templates.Install, folder string) bool {
	for p, f := range in.Files {
		if f.App != "" && path.Dir(p) == folder {
			return true
		}
	}
	return false
}

// locateInstalls is the repo's install record at dir set against its files
// now, warning of what needs the user.
func locateInstalls(cmd *cobra.Command, dir string) (templates.Located, error) {
	rec, err := templates.Read(dir)
	if err != nil {
		return templates.Located{}, templateFailed(err)
	}
	if len(rec.Installs) == 0 {
		return templates.Located{Record: rec}, nil
	}
	repo, err := templateRepoOf(dir, templates.Changeset{})
	if err != nil {
		return templates.Located{}, err
	}
	loc := templates.Locate(rec, repo)
	for _, n := range loc.Notices() {
		if n.Warning {
			printWarning(cmd.ErrOrStderr(), "template_install", n.Message)
		}
	}
	return loc, nil
}

// readRepoFiles are the repo's files at paths, those it has.
func readRepoFiles(dir string, paths []string) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, p := range paths {
		content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p))) //nolint:gosec // G304: the install record's files
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		files[p] = content
	}
	return files, nil
}

// templateMapResult is map's result.
type templateMapResult struct {
	Message string `json:"message"`
	Install string `json:"install" doc:"the install's name"`
	// Written, Deleted and Kept are paths, each in order.
	Written           []string                 `json:"written" doc:"the files written: re-mapped, merged with your edits, or added"`
	Deleted           []string                 `json:"deleted" doc:"the files deleted: the unedited files of the parts left out that no other install lists"`
	Kept              []string                 `json:"kept" doc:"the files of the parts left out that you edited: kept, and no longer the install's"`
	Conflicts         []string                 `json:"conflicts" doc:"the files where your edits and the re-map overlap: each has conflict markers, yours, installed and re-mapped, to resolve"`
	CheckAfterInstall []templates.ControlValue `json:"check_after_install" doc:"the values the apps' filter controls set on fields, which no mapping rewrites"`
}

func newTemplateMapCmd() *cobra.Command {
	var f templateFlags
	cmd := &cobra.Command{
		Use:   "map <install>",
		Short: "Map an installed template again, keeping your edits to its apps",
		Example: "  anfra template map ecommerce-overview --field revenue=gross_revenue\n" +
			"  anfra template map ecommerce-overview --apps all\n" +
			"  anfra template map metric-catalog --datasets all",
		Long: "Map an installed template again, from the version it was installed at, keeping your edits to its apps.\n" +
			"It fetches that version as add does, through the index.json of the template's repo. A template added\n" +
			"from a folder on disk is read from that folder again, as it is now, and map fails if it is gone. Its\n" +
			"folder as it is now is also the merge's base, so the author's changes since the install don't reach\n" +
			"an app you edited.\n\n" +
			"<install> is the install's name, as .anfra/templates.yml keys it, or, when only one install has\n" +
			"it, the template or the folder its apps are in, such as apps/ecommerce-overview. It finds the\n" +
			"install's files where they are now, however you renamed or moved them, and records their paths. An\n" +
			"app you deleted stays deleted, unless --apps asks for it again. It starts from the recorded parts\n" +
			"and mapping: the flags change them as add's do, and\n" +
			"in a terminal it asks again, the recorded answers the defaults. --apps, --modeling and --data pick the\n" +
			"parts anew: once any is given, the modeling and data are the flags', and the apps --apps's, else the\n" +
			"recorded ones. A part left out is removed as remove removes it. A part added is written, and the apps\n" +
			"are mapped when they are installed without the modeling. So --apps all, with the mapping flags, moves\n" +
			"a template you tried on its own data onto yours. For a template without modeling, --datasets changes\n" +
			"the datasets its apps may use, such as --datasets all after you add a dataset.\n\n" +
			"Your edits are merged, as anfra pull merges: an app you didn't edit is replaced; one you edited is\n" +
			"merged, with conflict markers where your edits and the re-map overlap.\n\n" +
			"Its result is the files written, deleted and kept, and those in conflict.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := templateRepoDir()
			if err != nil {
				return err
			}
			loc, err := locateInstalls(cmd, dir)
			if err != nil {
				return err
			}
			rec := loc.Record
			name, in, err := findInstall(rec, args[0])
			if err != nil {
				return err
			}
			given, err := f.given()
			if err != nil {
				return err
			}
			t, err := installedTemplate(cmd.Context(), name, in)
			if err != nil {
				return err
			}
			if t.Commit != in.Commit {
				return clierr.Precondition("%s is now commit %s, not %s, which %s was installed from, so the install can't be mapped again.", templateName(t), t.Commit, in.Commit, name)
			}
			_, input := stdinQuestions(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr())
			parts, err := pickParts(cmd, input, t, f, "Map "+name, in.Parts)
			if err != nil {
				return err
			}
			repo, err := templates.ReadRepo(dir)
			if err != nil {
				return err
			}
			if given.Listed, err = listedFor(cmd, input, f, t, parts, datasetsAsked{
				title: "Datasets the apps of " + name + " may use", repo: repo.Datasets(), ticked: in.Mapping.Listed, given: given.Listed,
			}); err != nil {
				return err
			}
			others := rec
			others.Installs = maps.Clone(rec.Installs)
			delete(others.Installs, name)
			dropped, err := droppedDatasets(dir, in, parts, others)
			if err != nil {
				return err
			}

			var base, theirs templates.Changeset
			var plan *templates.Plan
			err = withMapperFor(cmd.Context(), mappedAlone(t, parts) || mappedAlone(t, in.Parts), func(ctx context.Context, m templates.Mapper, catalog templates.Catalog) error {
				if catalog != nil && len(dropped) > 0 {
					catalog = catalogWithout{catalog, dropped}
				}
				mapping, p, err := installMapping(ctx, cmd, m, catalog, mappingAsked{t: t, parts: parts, prior: in.Mapping, given: given, f: f, input: input})
				if err != nil || p != nil {
					plan = p
					return err
				}
				for _, d := range slices.Sorted(maps.Keys(mapping.Datasets)) {
					if slices.Contains(dropped, mapping.Datasets[d]) {
						return refused("--dataset", "invalid", fmt.Sprintf("The template dataset %s maps onto %s, the template's own dataset, which this map removes with its modeling. Map it onto a dataset of yours.", d, mapping.Datasets[d]))
					}
				}
				target := templates.Target{Name: name, Folder: appsFolder(name, in)}
				if base, err = m.Replay(ctx, t, in.Parts, in.Mapping, target); err != nil {
					return templateFailed(fmt.Errorf("replay the install as it was recorded: %w", err))
				}
				theirs, err = m.Apply(ctx, t, parts, mapping, target)
				return templateFailed(err)
			})
			if err != nil {
				return err
			}
			if plan != nil {
				return writeResult(cmd, plan)
			}

			base, theirs = loc.Placed(base, name), loc.Placed(theirs, name)
			added, err := resolveStack(dir, addedStack(base, theirs, in.Parts.Data))
			if err != nil {
				return err
			}
			res, err := mergeRemap(cmd.Context(), dir, in, others, base, theirs)
			if err != nil {
				return err
			}
			if err := (stackWritten{dataSources: added.dataSources}).write(dir); err != nil {
				return err
			}
			if err := removeDataSourcesOf(dir, res.Deleted); err != nil {
				return err
			}
			rec.Installs[name] = theirs.Install
			if err := templates.Write(dir, rec); err != nil {
				return err
			}
			res.Install = name
			res.CheckAfterInstall = t.Controls(parts.Apps)
			res.Message = fmt.Sprintf("Mapped %s again: %s written, %d deleted.", name, count(len(res.Written), "file"), len(res.Deleted))
			for _, p := range res.Kept {
				printWarning(cmd.ErrOrStderr(), "template_file_kept", fmt.Sprintf("Kept %s, which you edited, though its part is left out. It's no longer the install's, and no longer has an anfra-template meta.", p))
			}
			for _, p := range res.Conflicts {
				printWarning(cmd.ErrOrStderr(), "template_conflict", fmt.Sprintf("%s has conflict markers where your edits and the re-map overlap. Resolve them.", p))
			}
			return writeResult(cmd, res)
		},
	}
	f.add(cmd)
	markPrettyOutput(cmd)
	resultIs[templateMapResult](cmd)
	markInteractable(cmd)
	return cmd
}

// mergeRemap writes the re-map theirs of the install in, whose recorded
// files base replays, merged into the repo's files at dir. A file of a part
// left out is deleted when unedited and none of others lists it, and kept
// when edited.
func mergeRemap(ctx context.Context, dir string, in templates.Install, others templates.Record, base, theirs templates.Changeset) (templateMapResult, error) {
	paths := slices.Sorted(maps.Keys(base.Files))
	for p := range theirs.Files {
		if _, ok := base.Files[p]; !ok {
			paths = append(paths, p)
		}
	}
	ours, err := readRepoFiles(dir, paths)
	if err != nil {
		return templateMapResult{}, err
	}
	res := templateMapResult{Written: []string{}, Deleted: []string{}, Kept: []string{}, Conflicts: []string{}}
	written := map[string][]byte{}
	for _, p := range slices.Sorted(maps.Keys(base.Files)) {
		if _, ok := theirs.Files[p]; ok {
			continue
		}
		content, ok := ours[p]
		delete(base.Files, p)
		delete(ours, p)
		switch {
		case !ok || len(others.InstallsListing(p)) > 0:
		case templates.Hash(content) == in.Files[p].Hash:
			res.Deleted = append(res.Deleted, p)
		default:
			res.Kept = append(res.Kept, p)
			if in.Files[p].App != "" {
				written[p] = templates.Unmarked(content)
			}
		}
	}
	// An unedited file is replaced by the re-map, even when the template it
	// replays is no longer what was installed, as a folder on disk changes.
	for p, content := range ours {
		if _, ok := base.Files[p]; ok && templates.Hash(content) == in.Files[p].Hash {
			base.Files[p] = content
		}
	}
	merged, err := templates.Remap(ctx, base, theirs, ours)
	if err != nil {
		return templateMapResult{}, err
	}
	for _, p := range slices.Sorted(maps.Keys(merged.Files)) {
		if current, ok := ours[p]; !ok || !bytes.Equal(current, merged.Files[p]) {
			written[p] = merged.Files[p]
			res.Written = append(res.Written, p)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(ours)) {
		if _, ok := merged.Files[p]; !ok {
			res.Deleted = append(res.Deleted, p)
		}
	}
	slices.Sort(res.Deleted)
	res.Conflicts = append(res.Conflicts, merged.Conflicts...)
	return res, writeChangeset(dir, written, res.Deleted)
}

// templateRemoveResult is remove's result.
type templateRemoveResult struct {
	Message string   `json:"message"`
	Install string   `json:"install" doc:"the install's name"`
	Deleted []string `json:"deleted" doc:"the files deleted: those unedited that no other install lists"`
	Kept    []string `json:"kept" doc:"the files you edited, kept"`
}

func newTemplateRemoveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "remove <install>",
		Short:   "Remove an installed template: its unedited files, and its entry in .anfra/templates.yml",
		Example: "  anfra template remove ecommerce-overview",
		Long: "Remove an installed template: the files it wrote that you didn't edit and no other install lists, and\n" +
			"its entry in .anfra/templates.yml. A file you edited is kept, with a warning, and an app kept loses its\n" +
			"anfra-template meta. A data source goes with the template data file it reads.\n\n" +
			"<install> is the install's name, as .anfra/templates.yml keys it, or, when only one install has\n" +
			"it, the template or the folder its apps are in, such as apps/ecommerce-overview. Its files are\n" +
			"found where they are now, however you renamed or moved them.\n\n" +
			"Its result is the files deleted and kept.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := templateRepoDir()
			if err != nil {
				return err
			}
			loc, err := locateInstalls(cmd, dir)
			if err != nil {
				return err
			}
			rec := loc.Record
			name, in, err := findInstall(rec, args[0])
			if err != nil {
				return err
			}
			delete(rec.Installs, name)
			res := templateRemoveResult{Install: name, Deleted: []string{}, Kept: []string{}}
			paths := slices.Sorted(maps.Keys(in.Files))
			ours, err := readRepoFiles(dir, paths)
			if err != nil {
				return err
			}
			unmarked := map[string][]byte{}
			for _, p := range paths {
				content, ok := ours[p]
				switch {
				case !ok || len(rec.InstallsListing(p)) > 0 || loc.Copied(name, p):
				case templates.Hash(content) == in.Files[p].Hash:
					res.Deleted = append(res.Deleted, p)
				default:
					res.Kept = append(res.Kept, p)
					if in.Files[p].App != "" {
						unmarked[p] = templates.Unmarked(content)
					}
				}
			}
			if err := writeChangeset(dir, unmarked, res.Deleted); err != nil {
				return err
			}
			if err := removeDataSourcesOf(dir, res.Deleted); err != nil {
				return err
			}
			if err := templates.Write(dir, rec); err != nil {
				return err
			}
			for _, p := range res.Kept {
				printWarning(cmd.ErrOrStderr(), "template_file_kept", fmt.Sprintf("Kept %s, which you edited since it was installed, without its anfra-template meta. Delete it yourself if you don't need it.", p))
			}
			res.Message = fmt.Sprintf("Removed %s: %s deleted, %d kept.", name, count(len(res.Deleted), "file"), len(res.Kept))
			return writeResult(cmd, res)
		},
	}
	markPrettyOutput(cmd)
	resultIs[templateRemoveResult](cmd)
	return cmd
}

// appsFolder is where a map adds the install's apps: the folder of its
// first app, in order of path, or apps/<name> when it has none.
func appsFolder(name string, in templates.Install) string {
	for _, p := range slices.Sorted(maps.Keys(in.Files)) {
		if in.Files[p].App != "" {
			return path.Dir(p)
		}
	}
	return "apps/" + name
}

// addedStack is the part of theirs, a re-map, that base, the install as
// recorded, lacks: the modeling and data files it adds, and its data
// sources when the install had no data.
func addedStack(base, theirs templates.Changeset, hadData bool) templates.Changeset {
	added := theirs
	added.Files = map[string][]byte{}
	for p, content := range theirs.Files {
		if _, ok := base.Files[p]; !ok {
			added.Files[p] = content
		}
	}
	if hadData {
		added.DataSources = nil
	}
	return added
}

// droppedDatasets are the datasets a map to parts removes from the repo at
// dir with the install in's modeling: those its modeling files declare that
// none of others lists.
func droppedDatasets(dir string, in templates.Install, parts templates.Parts, others templates.Record) ([]string, error) {
	if !in.Parts.Modeling || parts.Modeling {
		return nil, nil
	}
	var paths []string
	for p := range in.Files {
		if isModeling(p) && len(others.InstallsListing(p)) == 0 {
			paths = append(paths, p)
		}
	}
	files, err := readRepoFiles(dir, paths)
	if err != nil {
		return nil, err
	}
	return templates.Repo{Files: files}.Datasets(), nil
}

// catalogWithout is a catalog that doesn't list the datasets drop, which a
// map removes.
type catalogWithout struct {
	templates.Catalog
	drop []string
}

func (c catalogWithout) List(ctx context.Context) ([]templates.CatalogDataset, error) {
	all, err := c.Catalog.List(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(all), func(d templates.CatalogDataset) bool { return slices.Contains(c.drop, d.Name) }), nil
}

// installedTemplate is the template in was installed from: its version or
// commit fetched again, or the folder on disk it was read from, as it is now.
func installedTemplate(ctx context.Context, name string, in templates.Install) (templates.Template, error) {
	if in.Local() {
		if _, err := os.Stat(in.Template); err != nil {
			return templates.Template{}, clierr.Precondition("%s was installed from the folder %s, which is gone, so the install can't be mapped again. Put the template back there first.", name, in.Template)
		}
		return readLocalTemplate(ctx, in.Template)
	}
	ref := templates.Ref{ID: in.Template, Version: in.Version}
	if in.Version == "" {
		ref.Commit = in.Commit
	}
	return fetchTemplate(ctx, ref)
}

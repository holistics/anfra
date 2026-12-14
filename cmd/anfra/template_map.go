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

// findInstall is the install arg names in rec: by its folder, or by its
// template when only one install has it.
func findInstall(rec templates.Record, arg string) (string, templates.Install, error) {
	folder := strings.TrimSuffix(path.Clean(filepath.ToSlash(arg)), "/")
	if in, ok := rec.Installs[folder]; ok {
		return folder, in, nil
	}
	var of []string
	for f, in := range rec.Installs {
		if in.Template == arg {
			of = append(of, f)
		}
	}
	if len(of) == 1 {
		return of[0], rec.Installs[of[0]], nil
	}
	folders := slices.Sorted(maps.Keys(rec.Installs))
	switch {
	case len(of) > 1:
		slices.Sort(of)
		return "", templates.Install{}, clierr.Precondition("%s is installed %d times, in %s. Name the install by its folder.", arg, len(of), strings.Join(of, ", "))
	case len(folders) == 0:
		return "", templates.Install{}, clierr.Precondition("%s records no install: no template was added to this repo.", templates.RecordFile)
	}
	return "", templates.Install{}, clierr.Precondition("%s records no install %s. Its installs are %s.", templates.RecordFile, arg, strings.Join(folders, ", "))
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
	Install string `json:"install" doc:"the install folder"`
	// Written, Deleted and Kept are paths, each in order.
	Written           []string                 `json:"written" doc:"the files written: re-mapped, merged with your edits, or added"`
	Deleted           []string                 `json:"deleted" doc:"the files deleted: the unedited files of the apps left out"`
	Kept              []string                 `json:"kept" doc:"the files of the apps left out that you edited: kept, and no longer the install's"`
	Conflicts         []string                 `json:"conflicts" doc:"the files where your edits and the re-map overlap: each has conflict markers, yours, installed and re-mapped, to resolve"`
	CheckAfterInstall []templates.ControlValue `json:"check_after_install" doc:"the values the apps' filter controls set on fields, which no mapping rewrites"`
}

func newTemplateMapCmd() *cobra.Command {
	var f templateFlags
	cmd := &cobra.Command{
		Use:   "map <install>",
		Short: "Map an installed template again, keeping your edits to its apps",
		Example: "  anfra template map apps/<owner>/anfra-templates/ecommerce-overview --field revenue=gross_revenue\n" +
			"  anfra template map apps/<owner>/anfra-templates/ecommerce-overview --apps all",
		Long: "Map an installed template again, from the version it was installed at, keeping your edits to its apps.\n\n" +
			"<install> is the install's folder, as .anfra/templates.yml keys it, or the template when it is\n" +
			"installed once. It starts from the recorded apps and mapping: the flags change them as add's do, and\n" +
			"in a terminal it asks again, the recorded answers the defaults. --apps picks the apps anew: an app\n" +
			"left out is removed as remove removes it, and an app added is written and mapped.\n\n" +
			"Your edits are merged, as anfra pull merges: an app you didn't edit is replaced; one you edited is\n" +
			"merged, with conflict markers where your edits and the re-map overlap.\n\n" +
			"Its result is the files written, deleted and kept, and those in conflict.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := templateRepoDir()
			if err != nil {
				return err
			}
			rec, err := templates.Read(dir)
			if err != nil {
				return templateFailed(err)
			}
			folder, in, err := findInstall(rec, args[0])
			if err != nil {
				return err
			}
			given, err := f.given()
			if err != nil {
				return err
			}
			ref := templates.Ref{ID: in.Template, Version: in.Version}
			if in.Version == "" {
				ref.Commit = in.Commit
			}
			t, err := fetchTemplate(cmd.Context(), ref)
			if err != nil {
				return err
			}
			if t.Commit != in.Commit {
				return clierr.Precondition("%s is now commit %s, not %s, which %s was installed from, so the install can't be mapped again.", templateName(t), t.Commit, in.Commit, folder)
			}
			_, input := stdinQuestions(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr())
			apps, err := pickApps(cmd, input, t, f.apps, "Map "+folder, in.Parts.Apps)
			if err != nil {
				return err
			}
			parts := in.Parts
			parts.Apps = apps

			var base, theirs templates.Changeset
			var plan *templates.Plan
			err = withMapperFor(cmd.Context(), mappedAlone(t, parts) || mappedAlone(t, in.Parts), func(ctx context.Context, m templates.Mapper, catalog templates.Catalog) error {
				mapping, p, err := installMapping(ctx, cmd, m, catalog, mappingAsked{t: t, parts: parts, prior: in.Mapping, given: given, f: f, input: input})
				if err != nil || p != nil {
					plan = p
					return err
				}
				if base, err = m.Replay(ctx, t, in.Parts, in.Mapping, folder); err != nil {
					return templateFailed(fmt.Errorf("replay the install as it was recorded: %w", err))
				}
				theirs, err = m.Apply(ctx, t, parts, mapping, folder)
				return templateFailed(err)
			})
			if err != nil {
				return err
			}
			if plan != nil {
				return writeResult(cmd, plan)
			}

			res, err := mergeRemap(cmd.Context(), dir, in, base, theirs)
			if err != nil {
				return err
			}
			rec.Installs[folder] = theirs.Install
			if err := templates.Write(dir, rec); err != nil {
				return err
			}
			res.Install = folder
			res.CheckAfterInstall = t.Controls(parts.Apps)
			res.Message = fmt.Sprintf("Mapped %s again: %s written, %d deleted.", folder, count(len(res.Written), "file"), len(res.Deleted))
			for _, p := range res.Kept {
				printWarning(cmd.ErrOrStderr(), "template_file_kept", fmt.Sprintf("Kept %s, which you edited, though its app is left out. It's no longer the install's.", p))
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
// files base replays, merged into the repo's files at dir. A file of an app
// left out is deleted when unedited, and kept when edited.
func mergeRemap(ctx context.Context, dir string, in templates.Install, base, theirs templates.Changeset) (templateMapResult, error) {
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
	for _, p := range slices.Sorted(maps.Keys(base.Files)) {
		if _, ok := theirs.Files[p]; ok {
			continue
		}
		content, ok := ours[p]
		delete(base.Files, p)
		delete(ours, p)
		switch {
		case !ok:
		case templates.Hash(content) == in.Files[p]:
			res.Deleted = append(res.Deleted, p)
		default:
			res.Kept = append(res.Kept, p)
		}
	}
	merged, err := templates.Remap(ctx, base, theirs, ours)
	if err != nil {
		return templateMapResult{}, err
	}
	written := map[string][]byte{}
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
	Install string   `json:"install" doc:"the install folder"`
	Deleted []string `json:"deleted" doc:"the files deleted: those unedited that no other install lists"`
	Kept    []string `json:"kept" doc:"the files you edited, kept"`
}

func newTemplateRemoveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "remove <install>",
		Short:   "Remove an installed template: its unedited files, and its entry in .anfra/templates.yml",
		Example: "  anfra template remove apps/<owner>/anfra-templates/ecommerce-overview",
		Long: "Remove an installed template: the files it wrote that you didn't edit and no other install lists, and\n" +
			"its entry in .anfra/templates.yml. A file you edited is kept, with a warning.\n\n" +
			"<install> is the install's folder, as .anfra/templates.yml keys it, or the template when it is\n" +
			"installed once.\n\n" +
			"Its result is the files deleted and kept.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := templateRepoDir()
			if err != nil {
				return err
			}
			rec, err := templates.Read(dir)
			if err != nil {
				return templateFailed(err)
			}
			folder, in, err := findInstall(rec, args[0])
			if err != nil {
				return err
			}
			delete(rec.Installs, folder)
			res := templateRemoveResult{Install: folder, Deleted: []string{}, Kept: []string{}}
			paths := slices.Sorted(maps.Keys(in.Files))
			ours, err := readRepoFiles(dir, paths)
			if err != nil {
				return err
			}
			for _, p := range paths {
				content, ok := ours[p]
				switch {
				case !ok || len(rec.InstallsListing(p)) > 0:
				case templates.Hash(content) == in.Files[p]:
					res.Deleted = append(res.Deleted, p)
				default:
					res.Kept = append(res.Kept, p)
				}
			}
			if err := writeChangeset(dir, nil, res.Deleted); err != nil {
				return err
			}
			if err := templates.Write(dir, rec); err != nil {
				return err
			}
			for _, p := range res.Kept {
				printWarning(cmd.ErrOrStderr(), "template_file_kept", fmt.Sprintf("Kept %s, which you edited since it was installed. Delete it yourself if you don't need it.", p))
			}
			res.Message = fmt.Sprintf("Removed %s: %s deleted, %d kept.", folder, count(len(res.Deleted), "file"), len(res.Kept))
			return writeResult(cmd, res)
		},
	}
	markPrettyOutput(cmd)
	resultIs[templateRemoveResult](cmd)
	return cmd
}

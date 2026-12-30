package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/docs"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/shared/apperr"
)

// docsExtractResult is docs extract's result: the folder, and whose docs it holds.
type docsExtractResult struct {
	Message string   `json:"message" doc:"the outcome, in a sentence"`
	Folder  string   `json:"folder" doc:"the absolute path of the folder that holds this version's docs"`
	Version string   `json:"version" doc:"the anfra version that the docs describe"`
	Removed []string `json:"removed,omitempty" doc:"the other anfra versions whose docs it removed. Absent when there were none."`
	Pages   int      `json:"pages" doc:"how many pages the folder holds"`
	Hints   []string `json:"hints,omitempty" doc:"what to do next, if any"`
}

// newDocsExtractCmd writes the docs as files, for an agent that searches them
// with its own tools (docs/designs/docs-command.md#extracting-the-docs). It is
// a CLI command only, never an op: it writes to this machine's disk, which a
// server must not do for its callers.
func newDocsExtractCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "extract <folder>",
		Short: "Write the docs to a folder as markdown files, to search with your own tools",
		Long: "Write the anfra, AML and AQL docs built into this anfra to a folder, as a markdown file per page, to\n" +
			"search with your own tools, such as rg. Try `anfra docs search`, `read` and `outline` first: they find\n" +
			"more, and cost an agent fewer tokens.\n\n" +
			"The docs go to a folder in it named after this anfra's version, such as .anfra/docs/0.31.0. Its\n" +
			docs.ExtractedFile + " says how to use them. Run extract again at the start of a session, and after anfra is\n" +
			"updated: it writes the docs of the anfra you run, and removes the other versions it wrote there.\n\n" +
			"It never replaces or removes a folder that it didn't write. In a repo, use .anfra/docs, which\n" +
			"`anfra init` has Git ignore.",
		Example: "  anfra docs extract .anfra/docs",
		Args:    cobra.MaximumNArgs(1), // none is refused below, saying what to give
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 || args[0] == "" {
				return refused("folder", "required", "Name the folder to extract the docs to, such as `anfra docs extract .anfra/docs`.")
			}
			res, err := extractDocs(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeResult(cmd, res)
		},
	}
	resultIs[docsExtractResult](cmd)
	markPrettyOutput(cmd)
	return cmd
}

// extractDocs writes this anfra's docs to folder, as the user named it.
func extractDocs(ctx context.Context, folder string) (docsExtractResult, error) {
	l, err := docs.Load()
	if err != nil {
		return docsExtractResult{}, apperr.Encapsulate(err, errcode.DocsUnavailable, err.Error())
	}
	dir, err := filepath.Abs(folder)
	if err != nil {
		return docsExtractResult{}, err
	}
	done, err := l.Extract(ctx, dir, meta.Version)
	switch {
	case errors.Is(err, docs.ErrNotExtracted):
		return docsExtractResult{}, clierr.Precondition("%s holds other files, so anfra doesn't replace it. Name another folder to extract the docs to.", filepath.Join(folder, meta.Version))
	case errors.Is(err, docs.ErrVersionFolder):
		return docsExtractResult{}, clierr.Precondition("%s holds the docs of one anfra version. Name the folder above it: `anfra docs extract` adds the version itself.", folder)
	case errors.Is(err, docs.ErrWorkingDir):
		return docsExtractResult{}, clierr.Precondition("You are in the docs that extract replaces, under %s. Run it again from outside that folder.", folder)
	case err != nil:
		return docsExtractResult{}, fmt.Errorf("extract the docs to %s: %w", folder, err)
	}
	res := docsExtractResult{
		Message: fmt.Sprintf("Extracted anfra %s's docs, %d %s, to %s.", meta.Version, done.Pages, plural(done.Pages, "page", "pages"), filepath.Join(folder, meta.Version)),
		Folder:  done.Folder, Version: meta.Version, Removed: done.Removed, Pages: done.Pages,
		Hints: []string{fmt.Sprintf("Before you search the docs in another session, or after anfra is updated, run `anfra docs extract %s` again, so that they match the anfra you run.", folder)},
	}
	return res, nil
}

package main

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/cliui"
	"github.com/holistics/anfra/internal/publish"
	"github.com/holistics/anfra/shared/templates"
)

// datasetsAsked is what the datasets an apps-only template's apps list are
// picked from: the checklist's title, the repo's datasets, those ticked to
// start with, the list the --mapping file gives, nil when it gives none, and
// whether add needs an answer.
type datasetsAsked struct {
	title               string
	repo, ticked, given []string
	required            bool
}

// listedFor is the datasets the apps of parts of t list, as pickListed picks
// them, when t ships no modeling. A template with modeling lists its own, so
// --datasets is refused for it.
func listedFor(cmd *cobra.Command, input publish.Input, f templateFlags, t templates.Template, parts templates.Parts, a datasetsAsked) ([]string, error) {
	switch {
	case t.Shipped().Modeling && cmd.Flags().Changed("datasets"):
		return nil, refused("--datasets", "invalid", "--datasets is for a template without modeling. This template's apps list its own datasets, and --dataset maps each onto one of yours.")
	case t.Shipped().Modeling || len(parts.Apps) == 0:
		return nil, nil
	}
	a.repo = slices.Compact(a.repo)
	return pickListed(cmd, input, f, a)
}

// pickListed is the datasets of the repo, a.repo, that the apps of a
// template without modeling list as the ones they may use: those --datasets
// names, or in a terminal those ticked in a checklist that starts with the
// --mapping file's list, else a.ticked, else every dataset. Without a
// terminal, the file's list is the answer; with none, add refuses, as
// a.required says, and map and --plan keep a.ticked.
func pickListed(cmd *cobra.Command, input publish.Input, f templateFlags, a datasetsAsked) ([]string, error) {
	repo, ticked := a.repo, a.ticked
	if cmd.Flags().Changed("datasets") {
		return datasetsGiven(f.listed, repo)
	}
	if a.given != nil {
		if d, ok := notInRepo(a.given, repo); ok {
			return nil, refused("--mapping", "invalid", fmt.Sprintf("%s lists %s under listed, and your repo has no dataset %s. Its datasets are %s.", f.mappingFile, d, d, strings.Join(repo, ", ")))
		}
		ticked = a.given
	}
	terminal := newAuthTerminal(cmd.InOrStdin(), cmd.ErrOrStderr())
	switch {
	case len(repo) == 0:
		return ticked, nil
	case terminal.interactive && !f.plan:
		if ticked == nil {
			ticked = repo
		}
		return askDatasets(terminal.out, input, a.title, repo, ticked)
	case a.required && a.given == nil:
		return nil, refused("--datasets", "required", "The template ships no modeling, so its apps use the datasets you give them, and add can't ask which here. "+
			"Pass --datasets all, or your datasets' names, comma-separated, such as --datasets "+repo[0]+".")
	}
	return ticked, nil
}

// datasetsGiven are the datasets of repo --datasets names: all of them, or
// those it lists, comma-separated.
func datasetsGiven(flag string, repo []string) ([]string, error) {
	if strings.TrimSpace(flag) == "all" {
		return append([]string{}, repo...), nil
	}
	var picked []string
	for _, d := range strings.Split(flag, ",") {
		if d = strings.TrimSpace(d); d != "" {
			picked = append(picked, d)
		}
	}
	if len(picked) == 0 {
		return nil, refused("--datasets", "invalid", "--datasets names no dataset. Pass all, or your datasets' names, comma-separated.")
	}
	if d, ok := notInRepo(picked, repo); ok {
		return nil, refused("--datasets", "invalid", fmt.Sprintf("Your repo has no dataset %s. Its datasets are %s.", d, strings.Join(repo, ", ")))
	}
	return slices.Compact(slices.Sorted(slices.Values(picked))), nil
}

// notInRepo is the first of names that repo, the repo's datasets, lacks.
func notInRepo(names, repo []string) (string, bool) {
	for _, d := range names {
		if !slices.Contains(repo, d) {
			return d, true
		}
	}
	return "", false
}

// askDatasets shows repo's datasets as a checklist, starting with ticked,
// and asks which to tick or untick.
func askDatasets(out io.Writer, input publish.Input, title string, repo, ticked []string) ([]string, error) {
	fmt.Fprintf(out, "%s\n", cliui.SafeText(title))
	for i, d := range repo {
		mark := "[ ]"
		if slices.Contains(ticked, d) {
			mark = "[x]"
		}
		fmt.Fprintf(out, "  %s %d. %s\n", mark, i+1, cliui.SafeText(d))
	}
	answer, _ := input("Datasets to tick or untick, by number, such as 2 or 1,3 (Enter: as they are):")
	picked := slices.Clone(ticked)
	for _, n := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
		i, err := strconv.Atoi(n)
		if err != nil || i < 1 || i > len(repo) {
			return nil, clierr.Precondition("%s isn't the number of a dataset: they are 1 to %d.", n, len(repo))
		}
		if j := slices.Index(picked, repo[i-1]); j >= 0 {
			picked = slices.Delete(picked, j, j+1)
		} else {
			picked = append(picked, repo[i-1])
		}
	}
	return append([]string{}, slices.Sorted(slices.Values(picked))...), nil
}

package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/appserve"
	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/command"
	catalogcmd "github.com/holistics/anfra/internal/command/catalog"
	querycmd "github.com/holistics/anfra/internal/command/query"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
)

// appDatasetLimit holds each call from a Data App to the datasets the Data App lists
// (repoformat.AppDatasets), whoever is using it: what the org's server does too,
// so an author finds a dataset the list lacks before publishing.
type appDatasetLimit struct {
	// repoDir holds the Data Apps, each read at each call, so an edit to a list
	// applies at once.
	repoDir string
}

// datasets are those the Data App origin names may use. limited is false for a
// call from no Data App, which isn't held to any.
func (l appDatasetLimit) datasets(origin *command.CallOrigin) (datasets []string, limited bool, err error) {
	if origin == nil || origin.DataApp == nil {
		return nil, false, nil
	}
	datasets, ok := appserve.Datasets(l.repoDir, origin.DataApp.ID)
	if !ok {
		return nil, true, apperr.New(apperr.NotFound, fmt.Sprintf("There's no Data App at %s.", origin.DataApp.ID))
	}
	return datasets, true, nil
}

// checkQuery refuses a query from a Data App on a dataset it doesn't list, or in
// SQL, which reaches past datasets.
func (l appDatasetLimit) checkQuery(q querycmd.QueryDefinition, origin *command.CallOrigin) error {
	if origin != nil && origin.DataApp != nil && q.Lang == "sql" {
		return apperr.New(clierr.DatasetNotListedInApp, "A Data App can only query the datasets it lists, in AQL, so it can't run SQL.")
	}
	return l.checkDataset(q.Dataset, origin)
}

// checkDataset refuses a call from a Data App that names a dataset it doesn't list.
func (l appDatasetLimit) checkDataset(fqn string, origin *command.CallOrigin) error {
	datasets, limited, err := l.datasets(origin)
	if err != nil || !limited || slices.Contains(datasets, fqn) {
		return err
	}
	return apperr.New(clierr.DatasetNotListedInApp, fmt.Sprintf("%s doesn't list dataset %q, so it can't use it. "+
		"Add it to the Data App's <meta name=\"anfra-datasets\">.", origin.DataApp.ID, fqn))
}

// checkLineage refuses to trace, for a Data App, a target whose parent is
// neither a dataset it lists nor a model in one.
func (l appDatasetLimit) checkLineage(ctx context.Context, cc command.CommandContext, in catalogcmd.LineageInput) error {
	datasets, limited, err := l.datasets(in.CallOrigin)
	if err != nil || !limited {
		return err
	}
	inDatasets := func(t anfranode.LineageTarget) bool { return slices.Contains(datasets, strings.TrimSpace(t.Parent)) }
	if !slices.ContainsFunc(in.Targets, func(t anfranode.LineageTarget) bool { return !inDatasets(t) }) {
		return nil
	}
	repo, err := showRepo(ctx, cc, `{}`)
	if err != nil {
		return err
	}
	listed := newDataAppDatasets(repo, anfranode.ShowRepo{}, [][]string{datasets})
	for _, t := range in.Targets {
		if !inDatasets(t) && !listed.models[strings.TrimSpace(t.Parent)] {
			return apperr.New(clierr.DatasetNotListedInApp, fmt.Sprintf("%q is in none of the datasets %s lists, so it can't trace it. "+
				"Add its dataset to the Data App's <meta name=\"anfra-datasets\">.", t.Parent, in.CallOrigin.DataApp.ID))
		}
	}
	return nil
}

// trim is res, show's answer for the repo, with only the datasets that the Data
// App the call is from lists. Its problems stay: the page shows them, not the
// Data App.
func (l appDatasetLimit) trim(res anfranode.ShowResult, origin *command.CallOrigin) (anfranode.ShowResult, error) {
	datasets, limited, err := l.datasets(origin)
	if err != nil || !limited || res.Object.Repo == nil {
		return res, err
	}
	cut := *res.Object.Repo
	cut.Datasets = slices.DeleteFunc(slices.Clone(cut.Datasets), func(ds anfranode.ShowDataset) bool { return !slices.Contains(datasets, ds.Fqn) })
	cut.Models = nil
	cut.Digests = nil
	res.Object.Repo = &cut
	return res, nil
}

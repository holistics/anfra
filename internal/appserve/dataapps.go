package appserve

import (
	"context"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/dataapp"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/repoformat"
)

// DataApps are the Data Apps in a repo on this machine, as their files are now
// (command.DataApps). Anyone who reaches them may open them all.
type DataApps struct{ RepoDir string }

func (d DataApps) List(context.Context) ([]command.DataAppEntry, error) {
	return dataApps(Catalog(d.RepoDir)), nil
}

func (d DataApps) Definition(_ context.Context, path string) ([]byte, error) {
	content, ok := dataapp.LocalDefinition(d.RepoDir, path)
	if !ok {
		return nil, apperr.NotFound
	}
	return content, nil
}

func dataApps(entries []Entry) []command.DataAppEntry {
	var apps []command.DataAppEntry
	for _, e := range entries {
		if path := repoformat.AppsDir + "/" + e.Path; e.Kind == "app" && repoformat.DataApp(path) {
			apps = append(apps, command.DataAppEntry{Path: path, Title: e.Label})
		}
		apps = append(apps, dataApps(e.Children)...)
	}
	return apps
}

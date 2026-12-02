package appdeclaration

import (
	"context"
	"errors"
	"fmt"

	"github.com/holistics/anfra/internal/aml"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// DatasetsOf are the datasets of the repo cc acts on, as show answers them. The SDK entry builds a
// Data App's datasets from them as appserve does, with the SDK's own toDescriptor: each that show
// could show in full. It needs anfra-node, as show does.
func DatasetsOf(ctx context.Context, cc command.CommandContext) ([]anfranode.ShowDataset, error) {
	if err := command.RequireSidecars(cc, command.Sidecars{Node: true}); err != nil {
		return nil, err
	}
	sources, err := cc.ResolveDataSources()
	if err != nil {
		return nil, err
	}
	shown, err := aml.Show(ctx, cc.Clients.Node, cc.Repo, sources, "", "")
	if err != nil {
		return nil, fmt.Errorf("show the repo's datasets: %w", err)
	}
	if shown.Object.Repo == nil {
		return nil, errors.New("show answered a dataset, not the repo")
	}
	return shown.Object.Repo.Datasets, nil
}

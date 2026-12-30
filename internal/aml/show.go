package aml

import (
	"context"
	"fmt"

	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// Show shows an object of the repo, read from its compiled AML: what req
// names (the repo when its type and fqn are empty, or the object the catalog
// identifies by them, for now a dataset), at its detail (full when empty).
// Show fills in the repo and its data sources' dialects. anfra-node refuses
// what it cannot find as invalid input, at the arg's path.
func Show(ctx context.Context, node *anfranode.Client, r repo.Repo, sources datasource.DataSources, req anfranode.ShowRequest) (anfranode.ShowResult, error) {
	dialects, err := sources.Dialects(ctx)
	if err != nil {
		return anfranode.ShowResult{}, fmt.Errorf("data source dialects: %w", err)
	}
	if req.RepoRef, err = anfranode.RefTo(r); err != nil {
		return anfranode.ShowResult{}, err
	}
	req.DataSources = anfranode.CompileDataSources(dialects)
	return node.ShowAML(ctx, req)
}

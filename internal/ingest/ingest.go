// Package ingest is the catalog ingestion use-case layer: it builds the request
// anfra-node needs to ingest context sources into the local search catalog.
package ingest

import (
	"context"
	"fmt"

	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
)

// Run asks anfra-node to build the repo's catalog, including the data sources'
// schema snapshots that Go read. Node loads file-backed sources and indexes the
// catalog.
func Run(ctx context.Context, node *anfranode.Client, canal *canalquery.Client, r repo.Repo, source string, dataSources []anfranode.CatalogDataSource) (string, error) {
	if node == nil {
		return "", fmt.Errorf("ingest requires the anfra-node sidecar")
	}
	if canal == nil {
		return "", fmt.Errorf("ingest requires the canal-query sidecar")
	}

	req := anfranode.CatalogIngestRequest{
		Context: anfranode.CatalogContextOf(r, canal.BaseURL()),
		Source:  source,
	}
	req.Context.DataSources = dataSources

	if err := node.IngestCatalog(ctx, req); err != nil {
		return "", err
	}
	return "ingest complete", nil
}

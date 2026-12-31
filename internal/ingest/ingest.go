// Package ingest builds the local search catalog: anfra-node reads the repo's
// context sources, and ingest gives it each data source's schema.
package ingest

import (
	"context"
	"log/slog"

	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/connector/connectors"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/logkit"
)

var eventSnapshotSkipped = logkit.DefineEvent("catalog.snapshot_skipped", "A data source's schema snapshot could not be read, so ingest continued without it.", "data_source", "error")

// Request is what an ingest builds the catalog from.
type Request struct {
	Context anfranode.CatalogContext
	// Source is the context source to ingest; every source when empty.
	Source string
	// DataSources are the data sources whose schemas the catalog holds.
	DataSources []DataSource
}

// DataSource is a data source whose schema the catalog holds, with what a
// Connector fetches it with.
type DataSource struct {
	Name         string
	DBType       string
	RunSQL       connector.RunSQL
	ReadSettings connector.ReadSettings
}

// Run builds the catalog through node, with the schema of each data source
// anfra has a Connector for. A data source whose schema cannot be read is left
// out, with a warning.
func Run(ctx context.Context, node *anfranode.Client, req Request) error {
	var dataSources []anfranode.CatalogDataSource
	for _, ds := range req.DataSources {
		c, ok, err := connectors.For(ctx, ds.DBType, ds.ReadSettings)
		if !ok {
			continue
		}

		var snapshot connector.SchemaSnapshot
		if err == nil {
			snapshot, err = connector.FetchSchema(ctx, c, ds.RunSQL)
		}
		if err != nil {
			slog.WarnContext(ctx, "Data source left out of the catalog", logkit.EventKey, eventSnapshotSkipped, "data_source", ds.Name, "error", err)
			continue
		}

		dataSources = append(dataSources, anfranode.CatalogDataSource{Name: ds.Name, DBType: ds.DBType, Snapshot: snapshot})
	}

	return node.IngestCatalog(ctx, anfranode.CatalogIngestRequest{Context: req.Context, Source: req.Source, DataSources: dataSources})
}

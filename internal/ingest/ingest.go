// Package ingest builds the local search catalog: anfra-node reads the repo's
// context sources, and ingest gives it each data source's schema snapshot.
package ingest

import (
	"context"
	"log/slog"

	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/connector/connectors"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/logkit"
)

var eventSnapshotSkipped = logkit.DefineEvent("catalog.snapshot_skipped", "A data source's schema snapshot could not be read, so ingest continued without it.", "data_source", "error")

// Request is what an ingest builds the catalog from.
type Request struct {
	Context anfranode.CatalogContext
	// Source is the context source to ingest; every source when empty.
	Source string
	// DataSources resolves the repo's data sources. When it fails, the catalog
	// is built without their schemas.
	DataSources func() (datasource.DataSources, error)
	// RunSQL runs SQL on dataSource, one of sources, to fetch its schema.
	RunSQL func(sources datasource.DataSources, dataSource string) connector.RunSQL
}

// Run builds the catalog through node, with the schema of each data source
// anfra has a Connector for. A data source whose schema cannot be read is left
// out, with a warning.
func Run(ctx context.Context, node *anfranode.Client, req Request) error {
	dataSources, err := catalogDataSources(ctx, req)
	if err != nil {
		return err
	}
	return node.IngestCatalog(ctx, anfranode.CatalogIngestRequest{Context: req.Context, Source: req.Source, DataSources: dataSources})
}

// catalogDataSources is each data source anfra has a Connector for, with its
// schema snapshot. One it cannot read is left out, with a warning.
func catalogDataSources(ctx context.Context, req Request) ([]anfranode.CatalogDataSource, error) {
	sources, err := req.DataSources()
	var dialects []datasource.Dialect
	if err == nil {
		dialects, err = sources.Dialects(ctx)
	}
	if err != nil {
		return nil, leaveOut(ctx, err, "Data sources left out of the catalog")
	}

	var dataSources []anfranode.CatalogDataSource
	for _, dataSource := range dialects {
		c, ok := connectors.For(dataSource.DBType)
		if !ok {
			continue
		}

		snapshot, err := connector.FetchSchema(ctx, c, req.RunSQL(sources, dataSource.Name))
		if err != nil {
			if err := leaveOut(ctx, err, "Data source left out of the catalog", "data_source", dataSource.Name); err != nil {
				return nil, err
			}
			continue
		}

		dataSources = append(dataSources, anfranode.CatalogDataSource{Name: dataSource.Name, DBType: dataSource.DBType, Snapshot: snapshot})
	}
	return dataSources, nil
}

// leaveOut stops ingest when ctx has ended. Otherwise it warns, with msg and
// attrs, that err left data sources out of the catalog, and ingest goes on.
func leaveOut(ctx context.Context, err error, msg string, attrs ...any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	slog.WarnContext(ctx, msg, append([]any{logkit.EventKey, eventSnapshotSkipped, "error", err.Error()}, attrs...)...)
	return nil
}

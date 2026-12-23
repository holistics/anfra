package ingest

import (
	"context"
	"log/slog"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/warehouse"
	"github.com/holistics/anfra/internal/warehouse/connectors"
	"github.com/holistics/anfra/shared/logkit"
)

var eventSnapshotSkipped = logkit.DefineEvent("catalog.snapshot_skipped", "A data source's schema snapshot could not be read, so ingest continued without it.", "data_source", "error")

func Run(ctx context.Context, cc command.CommandContext, source string) (string, error) {
	if err := command.RequireSidecars(cc, command.Sidecars{Node: true, CanalQuery: true}); err != nil {
		return "", err
	}

	dataSources, err := readSnapshots(ctx, cc)
	if err != nil {
		return "", err
	}

	err = cc.Clients.Node.IngestCatalog(ctx, anfranode.CatalogIngestRequest{
		Context:     anfranode.CatalogContextOf(cc.Repo, cc.Clients.CanalQuery.BaseURL()),
		Source:      source,
		DataSources: dataSources,
	})
	if err != nil {
		return "", err
	}
	return "ingest complete", nil
}

func readSnapshots(ctx context.Context, cc command.CommandContext) ([]anfranode.CatalogDataSource, error) {
	sources, err := cc.ResolveDataSources()
	var dialects []datasource.Dialect
	if err == nil {
		dialects, err = sources.Dialects(ctx)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slog.WarnContext(ctx, "Data sources left out of the catalog", logkit.EventKey, eventSnapshotSkipped, "error", err.Error())
		return nil, nil
	}

	var dataSources []anfranode.CatalogDataSource
	for _, dataSource := range dialects {
		connector, ok := connectors.For(cc, sources, dataSource)
		if !ok {
			continue
		}

		snapshot, err := warehouse.ReadSnapshot(ctx, connector)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			slog.WarnContext(ctx, "Data source left out of the catalog", logkit.EventKey, eventSnapshotSkipped,
				"data_source", dataSource.Name, "error", err.Error())
			continue
		}

		dataSources = append(dataSources, anfranode.CatalogDataSource{Name: dataSource.Name, DBType: dataSource.DBType, Snapshot: snapshot})
	}
	return dataSources, nil
}

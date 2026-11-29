package catalog

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/metadata"
	"github.com/holistics/anfra/internal/metadata/postgres"
	"github.com/holistics/anfra/internal/metadata/snowflake"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/logkit"
)

var eventMetadataSkipped = logkit.DefineEvent("catalog.metadata_skipped", "A data source's schema metadata could not be loaded, so ingestion continued without it.", "data_source", "error")

// schemaReaders read a data source's schema metadata through a query on it, by
// the data source's dbtype. A dbtype missing here adds no metadata to the catalog.
var schemaReaders = map[string]func(context.Context, func(context.Context, string) ([]metadata.Row, error)) (metadata.SchemaSnapshot, error){
	"postgresql": postgres.Read,
	"snowflake":  snowflake.Read,
}

// loadMetadata reads the schema metadata of the first data source of each
// dbtype that has a reader. A data source that can't be read is left out with
// a warning, so the others and the context sources are still ingested.
func loadMetadata(ctx context.Context, cc command.CommandContext) (anfranode.CatalogMetadata, error) {
	sources, err := cc.ResolveDataSources()
	if err != nil {
		return nil, err
	}

	dialects, err := sources.Dialects(ctx)
	if err != nil {
		return nil, err
	}

	var result anfranode.CatalogMetadata
	tried := map[string]bool{}
	for _, dialect := range dialects {
		read, ok := schemaReaders[dialect.DBType]
		// TODO: support more than the first source of a dbtype when the catalog can
		// bind a plugin to multiple sources. Keep the host's ordering here.
		if !ok || tried[dialect.DBType] {
			continue
		}
		tried[dialect.DBType] = true

		snapshot, err := read(ctx, func(ctx context.Context, sql string) ([]metadata.Row, error) {
			return readMetadataRows(ctx, cc, sources, dialect.Name, sql)
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}

			slog.WarnContext(ctx, "Data source left out of the catalog", logkit.EventKey, eventMetadataSkipped,
				"data_source", dialect.Name, "error", err.Error())
			continue
		}

		result = append(result, anfranode.SourceMetadata{SourceKey: dialect.Name, DBType: dialect.DBType, Snapshot: snapshot})
	}

	return result, nil
}

func readMetadataRows(ctx context.Context, cc command.CommandContext, sources datasource.DataSources, name, sql string) ([]metadata.Row, error) {
	q, err := query.InDataSourceUngoverned(ctx, cc.DataPerms, sources, name, sql)
	if err != nil {
		return nil, err
	}

	observer, id, started := cc.QueryObserver(), command.NewQueryID(), time.Now()
	observer.QueryCompiled(ctx, command.CompiledQuery{ID: id, DataSource: name, SQL: sql})

	var fields []string
	var rows []metadata.Row
	err = q.Stream(ctx, cc.Clients.CanalQuery.ForTenant(cc.TenantID), query.Bounded(query.NoLimit, cc.QueryLimits), canalquery.Handler{
		Header: func(header canalquery.Header) error {
			fields = header.Fields
			return nil
		},
		Row: func(row canalquery.Row) error {
			var cells []any
			if err := jsonkit.Unmarshal(row, &cells); err != nil {
				return err
			}
			if len(cells) != len(fields) {
				return fmt.Errorf("metadata row has %d cells for %d fields", len(cells), len(fields))
			}

			values := make(metadata.Row, len(fields))
			for i, field := range fields {
				values[field] = cells[i]
			}
			rows = append(rows, values)

			return nil
		},
		Progress: func(progress canalquery.Progress) error {
			if progress.Kind == "dw_query_id" {
				observer.QueryOnWarehouse(ctx, id, progress.DwQueryID)
			}

			return nil
		},
	})
	observer.QueryFinished(ctx, id, command.FinishedQuery{Rows: len(rows), Err: err, Timings: command.Timings{EndMs: time.Since(started).Milliseconds()}})

	return rows, err
}

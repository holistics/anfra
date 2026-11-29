package catalog

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/internal/warehouse"
	"github.com/holistics/anfra/internal/warehouse/postgres"
	"github.com/holistics/anfra/internal/warehouse/snowflake"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/logkit"
)

var eventSnapshotSkipped = logkit.DefineEvent("catalog.snapshot_skipped", "A data source's schema snapshot could not be read, so ingest continued without it.", "data_source", "error")

// schemaReaders read a data source's schema snapshot through a query on it, by
// the data source's dbtype. A data source of a dbtype missing here adds no
// tables to the catalog.
var schemaReaders = map[string]func(context.Context, func(context.Context, string) ([]warehouse.Row, error)) (warehouse.SchemaSnapshot, error){
	"postgresql": postgres.Read,
	"snowflake":  snowflake.Read,
}

// readSnapshots reads the schema snapshot of the first data source of each
// dbtype that has a reader. A data source that can't be read is left out with
// a warning, so the others and the context sources are still ingested.
func readSnapshots(ctx context.Context, cc command.CommandContext) ([]anfranode.CatalogDataSource, error) {
	sources, err := cc.ResolveDataSources()
	if err != nil {
		return nil, err
	}

	dialects, err := sources.Dialects(ctx)
	if err != nil {
		return nil, err
	}

	var result []anfranode.CatalogDataSource
	tried := map[string]bool{}
	for _, dataSource := range dialects {
		read, ok := schemaReaders[dataSource.DBType]
		// TODO: support more than the first source of a dbtype when the catalog can
		// bind a plugin to multiple sources. Keep the host's ordering here.
		if !ok || tried[dataSource.DBType] {
			continue
		}
		tried[dataSource.DBType] = true

		snapshot, err := read(ctx, func(ctx context.Context, sql string) ([]warehouse.Row, error) {
			return runSchemaQuery(ctx, cc, sources, dataSource.Name, sql)
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}

			slog.WarnContext(ctx, "Data source left out of the catalog", logkit.EventKey, eventSnapshotSkipped,
				"data_source", dataSource.Name, "error", err.Error())
			continue
		}

		result = append(result, anfranode.CatalogDataSource{Name: dataSource.Name, DBType: dataSource.DBType, Snapshot: snapshot})
	}

	return result, nil
}

// runSchemaQuery runs one schema query on dataSource and collects its rows.
func runSchemaQuery(ctx context.Context, cc command.CommandContext, sources datasource.DataSources, dataSource, sql string) ([]warehouse.Row, error) {
	q, err := query.InDataSourceUngoverned(ctx, cc.DataPerms, sources, dataSource, sql)
	if err != nil {
		return nil, err
	}

	observer, id, started := cc.QueryObserver(), command.NewQueryID(), time.Now()
	observer.QueryCompiled(ctx, command.CompiledQuery{ID: id, DataSource: dataSource, SQL: sql})

	var fields []string
	var rows []warehouse.Row
	err = q.Stream(ctx, cc.Clients.CanalQuery.ForTenant(cc.TenantID), query.Bounded(query.NoLimit, cc.QueryLimits), canalquery.Handler{
		Header: func(header canalquery.Header) error {
			fields = header.Fields
			return nil
		},
		Row: func(raw canalquery.Row) error {
			var cells []any
			if err := jsonkit.Unmarshal(raw, &cells); err != nil {
				return err
			}
			if len(cells) != len(fields) {
				return fmt.Errorf("schema query row has %d cells for %d fields", len(cells), len(fields))
			}

			row := make(warehouse.Row, len(fields))
			for i, field := range fields {
				row[field] = cells[i]
			}
			rows = append(rows, row)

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

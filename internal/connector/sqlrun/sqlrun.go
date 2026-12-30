// Package sqlrun runs SQL on a data source for an invocation: the
// connector.RunSQL a Connector fetches its schema's parts with.
package sqlrun

import (
	"context"
	"fmt"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/jsonkit"
)

// CreateRunner is the connector.RunSQL of the data source named dataSource, one of
// sources, for cc's invocation, through canal-query. The SQL runs as written,
// so it is refused for a governed invocation; its result is held to cc's
// QueryLimits.
func CreateRunner(cc command.CommandContext, sources datasource.DataSources, dataSource string) connector.RunSQL {
	return func(ctx context.Context, sql string) ([]connector.Row, error) {
		q, err := query.InDataSourceUngoverned(ctx, cc.DataPerms, sources, dataSource, sql)
		if err != nil {
			return nil, err
		}

		var fields []string
		var rows []connector.Row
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
					return fmt.Errorf("row has %d cells for %d fields", len(cells), len(fields))
				}

				row := make(connector.Row, len(fields))
				for i, field := range fields {
					row[field] = cells[i]
				}
				rows = append(rows, row)
				return nil
			},
		})
		if err != nil {
			return nil, err
		}
		return rows, nil
	}
}

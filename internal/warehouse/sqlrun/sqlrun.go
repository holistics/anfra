// Package sqlrun runs SQL on a data source's warehouse and reads the rows it
// answers: the Runner a connector runs its statements with, and the functions
// that read those rows into the warehouse package's types. A connector that
// reads its warehouse another way, such as over an HTTP API, doesn't use it.
package sqlrun

import (
	"context"
	"fmt"
	"time"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/jsonkit"
)

// Runner runs a statement, as written, on one data source, and answers its
// rows. Canal runs them through canal-query.
type Runner interface {
	Run(ctx context.Context, statement string) ([]Row, error)
}

// Canal is the Runner of the data source named dataSource, one of sources, for
// cc's invocation: each statement runs as written, so it is refused for a
// governed invocation, through canal-query for the invocation's tenant, within
// its QueryLimits, and told to its QueryObserver as SQL against the data
// source.
func Canal(cc command.CommandContext, sources datasource.DataSources, dataSource string) Runner {
	return canalRunner{
		perms: cc.DataPerms, sources: sources, dataSource: dataSource,
		canal: cc.Clients.CanalQuery, tenant: cc.TenantID, limits: cc.QueryLimits, observer: cc.QueryObserver(),
	}
}

type canalRunner struct {
	perms      dataperm.Set
	sources    datasource.DataSources
	dataSource string
	canal      *canalquery.Client
	tenant     string
	limits     query.Limits
	observer   command.QueryObserver
}

func (r canalRunner) Run(ctx context.Context, statement string) ([]Row, error) {
	q, err := query.InDataSourceUngoverned(ctx, r.perms, r.sources, r.dataSource, statement)
	if err != nil {
		return nil, err
	}

	id, started := command.NewQueryID(), time.Now()
	r.observer.QueryCompiled(ctx, command.CompiledQuery{ID: id, DataSource: r.dataSource, SQL: statement})

	var fields []string
	var rows []Row
	err = q.Stream(ctx, r.canal.ForTenant(r.tenant), query.Bounded(query.NoLimit, r.limits), canalquery.Handler{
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

			row := make(Row, len(fields))
			for i, field := range fields {
				row[field] = cells[i]
			}
			rows = append(rows, row)
			return nil
		},
		Progress: func(progress canalquery.Progress) error {
			if progress.Kind == "dw_query_id" {
				r.observer.QueryOnWarehouse(ctx, id, progress.DwQueryID)
			}
			return nil
		},
	})
	r.observer.QueryFinished(ctx, id, command.FinishedQuery{Rows: len(rows), Err: err, Timings: command.Timings{EndMs: time.Since(started).Milliseconds()}})

	return rows, err
}

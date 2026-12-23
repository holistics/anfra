// Package connectors gives a data source's warehouse.Connector, by its dbtype.
// It is the one place that knows every connector: supporting a warehouse is a
// package of its own under internal/warehouse/connectors, and a line here.
package connectors

import (
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/warehouse"
	"github.com/holistics/anfra/internal/warehouse/connectors/postgres"
	"github.com/holistics/anfra/internal/warehouse/connectors/snowflake"
	"github.com/holistics/anfra/internal/warehouse/sqlrun"
)

// For is the connector of dataSource, one of sources, reading its warehouse
// for cc's invocation; false when anfra has none for its dbtype.
func For(cc command.CommandContext, sources datasource.DataSources, dataSource datasource.Dialect) (warehouse.Connector, bool) {
	switch dataSource.DBType {
	case "postgresql":
		return postgres.New(sqlrun.Canal(cc, sources, dataSource.Name)), true
	case "snowflake":
		return snowflake.New(sqlrun.Canal(cc, sources, dataSource.Name)), true
	default:
		return nil, false
	}
}

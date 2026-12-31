// Package connectors gives a data source's connector.Connector, by its dbtype.
// It is the one place that knows every connector: supporting a dbtype is a
// package of its own under internal/connector, and a line here.
package connectors

import (
	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/connector/clickhouse"
	"github.com/holistics/anfra/internal/connector/databricks"
	"github.com/holistics/anfra/internal/connector/mysql"
	"github.com/holistics/anfra/internal/connector/postgres"
	"github.com/holistics/anfra/internal/connector/snowflake"
)

// For is the Connector of a data source of dbType; false when anfra has none
// for it.
func For(dbType string) (connector.Connector, bool) {
	switch dbType {
	case "postgresql":
		return postgres.Connector{}, true
	case "snowflake":
		return snowflake.Connector{}, true
	case "databricks":
		return databricks.Connector{}, true
	case "mysql":
		return mysql.Connector{}, true
	case "clickhouse":
		return clickhouse.Connector{}, true
	default:
		return nil, false
	}
}

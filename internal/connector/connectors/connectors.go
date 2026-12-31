// Package connectors gives a data source's connector.Connector, by its dbtype.
// It is the one place that knows every connector: supporting a dbtype is a
// package of its own under internal/connector, and a line here.
package connectors

import (
	"context"

	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/connector/athena"
	"github.com/holistics/anfra/internal/connector/bigquery"
	"github.com/holistics/anfra/internal/connector/clickhouse"
	"github.com/holistics/anfra/internal/connector/databricks"
	"github.com/holistics/anfra/internal/connector/mysql"
	"github.com/holistics/anfra/internal/connector/postgres"
	"github.com/holistics/anfra/internal/connector/redshift"
	"github.com/holistics/anfra/internal/connector/snowflake"
)

// For is the Connector of a data source of dbType; false when anfra has none
// for it. It reads the data source's settings only for a dbtype that needs
// them, and fails when they can't be read or aren't valid.
func For(ctx context.Context, dbType string, readSettings connector.ReadSettings) (connector.Connector, bool, error) {
	switch dbType {
	case "postgresql":
		return postgres.Connector{}, true, nil
	case "snowflake":
		return snowflake.Connector{}, true, nil
	case "redshift":
		return redshift.Connector{}, true, nil
	case "databricks":
		return databricks.Connector{}, true, nil
	case "mysql":
		return mysql.Connector{}, true, nil
	case "clickhouse":
		return clickhouse.Connector{}, true, nil
	case "aws_athena":
		return athena.Connector{}, true, nil
	case "bigquery":
		settings, err := readSettings(ctx)
		if err != nil {
			return nil, true, err
		}
		c, err := bigquery.New(settings)
		return c, true, err
	default:
		return nil, false, nil
	}
}

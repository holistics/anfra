// Package databases gives a data source's warehouse.Database, by its dbtype.
// It is the one place that knows every kind of database: supporting one is a
// package of its own under internal/warehouse, and a line here.
package databases

import (
	"github.com/holistics/anfra/internal/warehouse"
	"github.com/holistics/anfra/internal/warehouse/postgres"
	"github.com/holistics/anfra/internal/warehouse/snowflake"
)

// For is the Database of a data source of dbType; false when anfra has none
// for it.
func For(dbType string) (warehouse.Database, bool) {
	switch dbType {
	case "postgresql":
		return postgres.Database{}, true
	case "snowflake":
		return snowflake.Database{}, true
	default:
		return nil, false
	}
}

// Package connectortest runs a Connector's SQL in tests, on SQLite tables that
// stand for its database's own, such as its information schema.
package connectortest

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/holistics/anfra/internal/connector"
	_ "modernc.org/sqlite" // The driver of the database RunSQLOnSQLite opens.
)

// RunSQLOnSQLite is a connector.RunSQL on a new in-memory SQLite database that
// setup, a SQL script, has filled. It answers integers as text, because SQLite
// keeps an integer that a statement casts to a type it doesn't know, such as
// Databricks' STRING.
func RunSQLOnSQLite(t *testing.T, setup string) connector.RunSQL {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1) // Each connection has an in-memory database of its own.
	if _, err := db.ExecContext(t.Context(), setup); err != nil {
		t.Fatal(err)
	}

	return func(ctx context.Context, statement string) ([]connector.Row, error) {
		rows, err := db.QueryContext(ctx, statement)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()
		fields, err := rows.Columns()
		if err != nil {
			return nil, err
		}

		var out []connector.Row
		for rows.Next() {
			cells := make([]any, len(fields))
			targets := make([]any, len(fields))
			for i := range cells {
				targets[i] = &cells[i]
			}
			if err := rows.Scan(targets...); err != nil {
				return nil, err
			}
			row := connector.Row{}
			for i, field := range fields {
				if n, ok := cells[i].(int64); ok {
					cells[i] = fmt.Sprint(n)
				}
				row[field] = cells[i]
			}
			out = append(out, row)
		}
		return out, rows.Err()
	}
}

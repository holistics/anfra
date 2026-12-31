package connector

import "context"

// FetchSchema combines what c fetches into one snapshot.
func FetchSchema(ctx context.Context, c Connector, run RunSQL) (SchemaSnapshot, error) {
	tables, err := c.FetchTables(ctx, run)
	if err != nil {
		return SchemaSnapshot{}, err
	}
	columns, err := c.FetchColumns(ctx, run)
	if err != nil {
		return SchemaSnapshot{}, err
	}
	primaryKeys, err := c.FetchPrimaryKeys(ctx, run)
	if err != nil {
		return SchemaSnapshot{}, err
	}
	foreignKeys, err := c.FetchForeignKeys(ctx, run)
	if err != nil {
		return SchemaSnapshot{}, err
	}

	snapshot := SchemaSnapshot{Tables: tables.Items}
	for _, list := range [][]string{tables.Warnings, columns.Warnings, primaryKeys.Warnings, foreignKeys.Warnings} {
		snapshot.Warnings = append(snapshot.Warnings, list...)
	}

	byName := make(map[FQName]*Table, len(snapshot.Tables))
	for i := range snapshot.Tables {
		byName[snapshot.Tables[i].FQName] = &snapshot.Tables[i]
	}

	for _, column := range columns.Items {
		if table := byName[column.Table]; table != nil {
			table.Columns = append(table.Columns, column.Column)
		}
	}
	for _, key := range append(primaryKeys.Items, foreignKeys.Items...) {
		if table := byName[key.Table]; table != nil {
			table.Constraints = append(table.Constraints, key.Constraint)
		}
	}

	return snapshot, nil
}

package app

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/command"
	querycmd "github.com/holistics/anfra/internal/command/query"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/docs"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/exports"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfracanal"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/internal/sidecar/sidecartest"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// Every command, in every mode, against real sidecars: what it answers, and
// with which status, or how it fails. The answer's type is the compiler's to
// hold; this holds the behaviour. Every command is covered, and every command
// that can answer invalid does so in some case.
//
// It needs the sidecars' binaries and the dev warehouse:
//
//	docker compose -f docker-compose.dev.yml up -d postgres
//	ANFRA_NODE_BIN=… ANFRA_CANAL_BIN=… go test ./internal/app -run TestCommandsAgainstRealSidecars
//
// or make ci-sidecars, against the sidecars manifest.yml pins.
//
// Without the binaries it is skipped.
func TestCommandsAgainstRealSidecars(t *testing.T) {
	sidecartest.NeedNode(t)
	sidecartest.NeedCanal(t, anfracanal.Query)
	t.Setenv("HOME", t.TempDir()) // the repo's state, the catalog among it, goes under HOME
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	fixture, err := filepath.Abs("testdata/repo")
	if err != nil {
		t.Fatal(err)
	}
	valid := repo.Resolve(fixture).Repo()
	broken := repo.Resolve(brokenCopy(t, fixture)).Repo()
	clients := startSidecars(ctx, t, valid)
	useTestDocs(t)

	const ok, invalid = StatusOK, StatusInvalid
	q := func(text string) map[string]any { return map[string]any{"dataset": "ecommerce", "query": text} }
	cases := []struct {
		name    string
		repo    repo.Repo
		clients command.Clients
		req     Request
		status  Status         // the answer's, when it answers
		fails   apperr.AnyCode // the code it fails with, when it fails
	}{
		{"version", valid, clients, Request{Command: "version"}, ok, nil},
		{"status, healthy", valid, clients, Request{Command: "status"}, ok, nil},
		{"status, not running", valid, command.Clients{}, Request{Command: "status"}, invalid, nil},
		{"query", valid, clients, Request{Command: "query", Args: q("products | select(products.id, products.name)")}, ok, nil},
		{"query, invalid", valid, clients, Request{Command: "query", Args: q("nosuch | select(x.y)")}, "", query.QueryInvalid},
		{"query compile", valid, clients, Request{Command: "query.compile", Args: q("products | select(products.id)")}, ok, nil},
		{"query compile, invalid", valid, clients, Request{Command: "query.compile", Args: q("nosuch | select(x.y)")}, "", query.QueryInvalid},
		{"query validate, valid", valid, clients, Request{Command: "query.validate", Args: q("products | select(products.id)")}, ok, nil},
		{"query validate, invalid", valid, clients, Request{Command: "query.validate", Args: q("nosuch | select(x.y)")}, invalid, nil},
		{"query, a dataset that is not there", valid, clients, Request{Command: "query", Args: map[string]any{"dataset": "nosuch", "query": "products | select(products.id)"}}, "", apperr.ValidationFailed},
		{"query compile, a dataset that is not there", valid, clients, Request{Command: "query.compile", Args: map[string]any{"dataset": "nosuch", "query": "products | select(products.id)"}}, "", apperr.ValidationFailed},
		{"query validate, a dataset that is not there", valid, clients, Request{Command: "query.validate", Args: map[string]any{"dataset": "nosuch", "query": "products | select(products.id)"}}, "", apperr.ValidationFailed},
		{"query, SQL", valid, clients, Request{Command: "query", Args: map[string]any{"lang": "sql", "data_source": "demo", "query": "select id, name from products order by id"}}, ok, nil},
		{"query, SQL the database refuses", valid, clients, Request{Command: "query", Args: map[string]any{"lang": "sql", "data_source": "demo", "query": "select nosuch from products"}}, "", errcode.QueryFailed},
		{"query, SQL on a data source it cannot reach", valid, clients, Request{Command: "query", Args: map[string]any{"lang": "sql", "data_source": "unreachable", "query": "select 1"}}, "", errcode.QueryFailed},
		{"query compile, SQL", valid, clients, Request{Command: "query.compile", Args: map[string]any{"lang": "sql", "data_source": "demo", "query": "select 1"}}, ok, nil},
		{"query export", valid, clients, Request{Command: "query.export", Args: q("products | select(products.id, products.name)")}, ok, nil},
		{"query export, invalid", valid, clients, Request{Command: "query.export", Args: q("nosuch | select(x.y)")}, "", query.QueryInvalid},
		{"query export, SQL", valid, clients, Request{Command: "query.export", Args: map[string]any{"lang": "sql", "data_source": "demo", "query": "select id, name from products order by id"}}, ok, nil},
		{"query, shaped", valid, clients, Request{Command: "query", Args: shaped(nil)}, ok, nil},
		{"query compile, shaped", valid, clients, Request{Command: "query.compile", Args: shaped(nil)}, ok, nil},
		{"query, in UTC", valid, clients, Request{Command: "query", Args: shaped(map[string]any{"timezone": "UTC"})}, ok, nil},
		{"query, a Query Input entry anfra-node refuses", valid, clients, Request{Command: "query", Args: shaped(map[string]any{
			"input": map[string]any{"filters": []any{map[string]any{"field": "products.nope", "operator": "is", "values": []any{"x"}}}}})}, "", apperr.ValidationFailed},
		{"query, a pivot paged", valid, clients, Request{Command: "query", Args: map[string]any{"dataset": "ecommerce", "page_size": 2,
			"query": "explore { dimensions { rows { name: products.name } columns { id: products.id } } measures { n: count(products.id) } }"}}, ok, nil},
		{"cache status, a server with no query cache", valid, clients, Request{Command: "cache.status"}, ok, nil},
		{"cache clean, a server with no query cache", valid, clients, Request{Command: "cache.clean"}, "", errcode.CacheDisabled},
		{"ingest", valid, clients, Request{Command: "ingest"}, ok, nil},
		{"search, after ingest", valid, clients, Request{Command: "search", Args: map[string]any{"query": []any{"products"}}}, ok, nil},
		{"lineage, after ingest", valid, clients, Request{Command: "lineage", Args: map[string]any{"targets": []any{map[string]any{"parent": "products", "child": "name"}}}}, ok, nil},
		{"show, the repo", valid, clients, Request{Command: "show"}, ok, nil},
		{"show, a dataset", valid, clients, Request{Command: "show", Args: map[string]any{"fqn": "ecommerce"}}, ok, nil},
		{"show, a dataset that is not there", valid, clients, Request{Command: "show", Args: map[string]any{"fqn": "nosuch"}}, "", apperr.ValidationFailed},
		{"validate, valid", valid, clients, Request{Command: "validate"}, ok, nil},
		{"validate, invalid", broken, clients, Request{Command: "validate"}, invalid, nil},
		{"task start, observability off", valid, clients, Request{Command: "experimental.observability.task.start", Args: map[string]any{"goal": "how many products are there?"}}, ok, nil},
		{"task note, observability off", valid, clients, Request{Command: "experimental.observability.task.note", Args: map[string]any{"kind": "finding", "text": "ids are unique"}}, ok, nil},
		{"docs outline", valid, clients, Request{Command: "docs.outline"}, ok, nil},
		{"docs outline, an id that is not there", valid, clients, Request{Command: "docs.outline", Args: map[string]any{"ids": []any{"amql:/nosuch"}}}, invalid, nil},
		{"docs search", valid, clients, Request{Command: "docs.search", Args: map[string]any{"queries": []any{"revenue"}}}, ok, nil},
		{"docs read", valid, clients, Request{Command: "docs.read", Args: map[string]any{"ids": []any{"amql:/aql/rank"}}}, ok, nil},
		{"docs read, an id that is not there", valid, clients, Request{Command: "docs.read", Args: map[string]any{"ids": []any{"amql:/nosuch"}}}, invalid, nil},
	}

	t.Setenv("TMPDIR", t.TempDir())
	files := exports.New(time.Hour)
	defer files.Close()
	store := exports.Store{Files: files}

	// An export's file holds the whole result, under a header of the columns'
	// labels, and its link says how many rows.
	t.Run("query export, its file", func(t *testing.T) {
		cc := command.CommandContext{Clients: clients, TenantID: "local", Repo: valid, AllowLocalRepo: true, DataPerms: dataperm.Ungoverned(), Exports: store}
		res, err := Dispatch(ctx, cc, Request{Command: "query.export", Args: map[string]any{"dataset": "ecommerce",
			"query": "explore { dimensions { name: products.name } }", "format_options": map[string]any{"header": "names"}}})
		if err != nil {
			t.Fatal(err)
		}
		link := res.Data.(querycmd.QueryExportResult).ExportLink
		u, err := url.Parse(link.URL)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(u.Path)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if lines[0] != "name" || len(lines)-1 != link.RowCount || link.RowCount == 0 || link.Filename != "ecommerce.csv" {
			t.Errorf("link %+v, file:\n%s", link, b)
		}

		// A page exported: its rows, not the one past them that says there are more.
		res, err = Dispatch(ctx, cc, Request{Command: "query.export", Args: map[string]any{"dataset": "ecommerce", "input": map[string]any{"pagination": map[string]any{"page": 1, "pageSize": 2}},
			"query": "explore { dimensions { name: products.name } }"}})
		if err != nil {
			t.Fatal(err)
		}
		if n := res.Data.(querycmd.QueryExportResult).RowCount; n != 2 {
			t.Errorf("an exported page of 2: %d rows", n)
		}
	})

	// anfra-node's refusal of what the caller gave lands on the arg at fault, and
	// a query that does not compile carries its diagnostics, without a second
	// round trip to find them.
	t.Run("query, refusals, on the arg at fault", func(t *testing.T) {
		cc := command.CommandContext{Clients: clients, TenantID: "local", Repo: valid, AllowLocalRepo: true, DataPerms: dataperm.Ungoverned()}
		for _, tc := range []struct {
			args  map[string]any
			field string
		}{
			{map[string]any{"dataset": "nosuch", "query": "products | select(products.id)"}, "dataset"},
			{shaped(map[string]any{"input": map[string]any{"filters": []any{map[string]any{"field": "products.nope", "operator": "is", "values": []any{"x"}}}}}), "input.filters[0].field"},
		} {
			_, err := Dispatch(ctx, cc, Request{Command: "query", Args: tc.args})
			v, _ := apperr.DetailsOf(err, apperr.ValidationFailed)
			if len(v.Violations) != 1 || v.Violations[0].Field != tc.field || strings.HasPrefix(v.Violations[0].Message, tc.field) {
				t.Errorf("%v: got %v, want one violation on %s, its message not prefixed with it", tc.args, err, tc.field)
			}
		}
		_, err := Dispatch(ctx, cc, Request{Command: "query", Args: q("nosuch | select(x.y)")})
		if d, _ := apperr.DetailsOf(err, query.QueryInvalid); d.Valid || len(d.Diagnostics) == 0 {
			t.Errorf("an invalid query: got %v, want its diagnostics", err)
		}
	})

	// A governed caller's query may call no SQL passthrough function of its own
	// (its SQL is refused too: args_test.go); an ungoverned caller's may.
	t.Run("query, governed, no SQL of its own", func(t *testing.T) {
		governed := command.CommandContext{Clients: clients, TenantID: "local", Repo: valid, AllowLocalRepo: true, DataPerms: dataperm.Governed(nil)}
		ungoverned := governed
		ungoverned.DataPerms = dataperm.Ungoverned()
		passthrough := q("products | select(products.id, upper_name: sql_text('UPPER', products.name))")

		if _, err := Dispatch(ctx, ungoverned, Request{Command: "query", Args: passthrough}); err != nil {
			t.Errorf("ungoverned, a passthrough function: %v, want it to run", err)
		}
		_, err := Dispatch(ctx, governed, Request{Command: "query", Args: passthrough})
		if d, _ := apperr.DetailsOf(err, query.QueryInvalid); d.Valid || len(d.Diagnostics) == 0 || !strings.Contains(d.Diagnostics[0].Message, "sql_text") {
			t.Errorf("governed, a passthrough function: got %v, want its diagnostic naming sql_text", err)
		}
		res, err := Dispatch(ctx, governed, Request{Command: "query.validate", Args: passthrough})
		if err != nil || res.Status != StatusInvalid {
			t.Errorf("governed, validating a passthrough function: %v, %v; want it invalid", res.Status, err)
		}
		if _, err := Dispatch(ctx, governed, Request{Command: "query", Args: q("products | select(products.id)")}); err != nil {
			t.Errorf("governed, AQL: %v, want it to run", err)
		}
	})

	// A shaped run answers what ran and what each column is, and only its page.
	t.Run("query, shaped, its answer", func(t *testing.T) {
		cc := command.CommandContext{Clients: clients, TenantID: "local", Repo: valid, AllowLocalRepo: true, DataPerms: dataperm.Ungoverned()}
		res, err := Dispatch(ctx, cc, Request{Command: "query", Args: shaped(nil)})
		if err != nil {
			t.Fatal(err)
		}
		r := res.Data.(querycmd.QueryResult)
		if !strings.Contains(r.AQL, "Widget") || len(r.Result.Records) != 1 {
			t.Errorf("the input was not applied: aql %q, %d rows", r.AQL, len(r.Result.Records))
		}
		want := []querycmd.QueryResultColumn{
			{Name: "name", FieldName: "name", ModelID: "products", Label: r.Columns[0].Label, SemanticType: "text",
				ArrowType: r.Columns[0].ArrowType, DBType: r.Columns[0].DBType},
			{Name: "n", FieldName: "id", ModelID: "products", Label: r.Columns[1].Label, IsMeasure: true, Aggregation: "count",
				Models: []string{"products"}, Expression: "count(products.id)",
				SemanticType: "number", ArrowType: r.Columns[1].ArrowType, DBType: r.Columns[1].DBType},
		}
		if !reflect.DeepEqual(r.Columns, want) {
			t.Errorf("columns =\n  %+v\nwant\n  %+v", r.Columns, want)
		}
		if r.Columns[0].ArrowType.Name() != "utf8" || r.Columns[1].ArrowType.Name() != "int" || r.Columns[1].DBType != "INT8" && r.Columns[1].DBType != "int8" {
			t.Errorf("types: %s %s %q", r.Columns[0].ArrowType, r.Columns[1].ArrowType, r.Columns[1].DBType)
		}

		// anfra-node's refusals land on the arg at fault.
		for path, args := range map[string]map[string]any{
			"input.filters[0].field": shaped(map[string]any{"input": map[string]any{
				"filters": []any{map[string]any{"field": "products.nope", "operator": "is", "values": []any{"x"}}}}}),
		} {
			_, err := Dispatch(ctx, cc, Request{Command: "query", Args: args})
			if d, _ := apperr.DetailsOf(err, apperr.ValidationFailed); len(d.Violations) != 1 || d.Violations[0].Field != path {
				t.Errorf("got %v, %+v; want a violation on %s", err, d.Violations, path)
			}
		}

		res, err = Dispatch(ctx, cc, Request{Command: "query", Args: map[string]any{"dataset": "ecommerce", "page": 2, "page_size": 2,
			"query": "explore { dimensions { name: products.name } }"}})
		if err != nil {
			t.Fatal(err)
		}
		if r := res.Data.(querycmd.QueryResult); len(r.Result.Records) != 1 || r.HasMore {
			t.Errorf("page 2 of 3 rows by 2: %d rows, more %v; want 1, and none", len(r.Result.Records), r.HasMore)
		}
		res, err = Dispatch(ctx, cc, Request{Command: "query", Args: map[string]any{"dataset": "ecommerce", "input": map[string]any{"pagination": map[string]any{"page": 1, "pageSize": 3}},
			"query": "explore { dimensions { name: products.name } }"}})
		if err != nil {
			t.Fatal(err)
		}
		if r := res.Data.(querycmd.QueryResult); len(r.Result.Records) != 3 || r.HasMore {
			t.Errorf("page 1 of 3 rows by 3: %d rows, more %v; want 3, and none past them", len(r.Result.Records), r.HasMore)
		}

		// A pivot's page: its grid's rows, every row of them, its counts taken
		// out of the rows and answered as numbers.
		res, err = Dispatch(ctx, cc, Request{Command: "query", Args: map[string]any{"dataset": "ecommerce", "input": map[string]any{"pagination": map[string]any{"page": 1, "pageSize": 2}},
			"query": "explore { dimensions { rows { name: products.name } columns { id: products.id } } measures { n: count(products.id) } }"}})
		if err != nil {
			t.Fatal(err)
		}
		pivot := res.Data.(querycmd.QueryResult)
		if pivot.Pivot == nil || pivot.Pivot.Rows != 3 || pivot.Pivot.Columns != 3 || !pivot.HasMore || slices.Contains(pivot.Result.Fields, "__pivot_row_count__") || len(pivot.Columns) != len(pivot.Result.Fields) {
			t.Errorf("a pivot's page 1 of 3 grid rows by 2: %+v, more %v, fields %v", pivot.Pivot, pivot.HasMore, pivot.Result.Fields)
		}
		if len(pivot.Result.Records) <= 2 {
			t.Errorf("a pivot's page: %d rows, want its header rows and its 2 grid rows' cells", len(pivot.Result.Records))
		}
	})

	// What checking a Data App's cross-filters relies on: a column that truncates a date says so.
	// Without it, the column would pass for one that shows each date itself.
	t.Run("query, a column by month", func(t *testing.T) {
		cc := command.CommandContext{Clients: clients, TenantID: "local", Repo: repo.Resolve(datedCopy(t, fixture)).Repo(), AllowLocalRepo: true, DataPerms: dataperm.Ungoverned()}
		res, err := Dispatch(ctx, cc, Request{Command: "query", Args: map[string]any{"dataset": "ecommerce",
			"query": "explore { dimensions { day: products.made_at, month: products.made_at | month() } }"}})
		if err != nil {
			t.Fatal(err)
		}
		columns := res.Data.(querycmd.QueryResult).Columns
		if len(columns) != 2 {
			t.Fatalf("columns: %+v", columns)
		}
		if day := columns[0]; day.FieldName != "made_at" || day.Transform != nil {
			t.Errorf("day: field %q, transform %+v; want made_at, and none", day.FieldName, day.Transform)
		}
		want := &anfranode.ColumnTransform{Kind: "date_trunc", Grain: "month"}
		if month := columns[1]; month.FieldName != "made_at" || !reflect.DeepEqual(month.Transform, want) {
			t.Errorf("month: field %q, transform %+v; want made_at, %+v", month.FieldName, month.Transform, want)
		}
	})

	// An or filter keeps the rows one of its groups matches whole. Filters on each field apart
	// would keep all three products.
	t.Run("query, an or filter", func(t *testing.T) {
		cc := command.CommandContext{Clients: clients, TenantID: "local", Repo: valid, AllowLocalRepo: true, DataPerms: dataperm.Ungoverned()}
		group := func(id, name string) map[string]any {
			return map[string]any{"filters": []any{
				map[string]any{"field": "products.id", "operator": "is", "values": []any{id}},
				map[string]any{"field": "products.name", "operator": "is", "values": []any{name}},
			}}
		}
		res, err := Dispatch(ctx, cc, Request{Command: "query", Args: map[string]any{"dataset": "ecommerce",
			"query": "explore { dimensions { name: products.name } }",
			"input": map[string]any{"filters": []any{map[string]any{"or": []any{group("1", "Gadget"), group("2", "Widget"), group("3", "Gizmo")}}}}}})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := jsonkit.Marshal(res.Data.(querycmd.QueryResult).Result.Records)
		if want := `[["Gizmo"]]`; string(b) != want {
			t.Errorf("records = %s, want %s", b, want)
		}
	})

	// Every number is a string, with every digit, under columns that say what
	// it is; and a number filter value is a string, kept as it is.
	t.Run("query, numbers", func(t *testing.T) {
		cc := command.CommandContext{Clients: clients, TenantID: "local", Repo: valid, AllowLocalRepo: true, DataPerms: dataperm.Ungoverned()}
		res, err := Dispatch(ctx, cc, Request{Command: "query", Args: map[string]any{"lang": "sql", "data_source": "demo",
			"query": "select 9007199254740993::int8 as big, 12345678901234567890.123456789::numeric(38, 9) as amt, " +
				"1234567.5::float8 as f, 'Infinity'::float8 as inf, 1e-7::float8 as tiny"}})
		if err != nil {
			t.Fatal(err)
		}
		r := res.Data.(querycmd.QueryResult)
		b, _ := jsonkit.Marshal(r.Result.Records)
		if want := `[["9007199254740993","12345678901234567890.123456789","1234567.5","Infinity","1e-7"]]`; string(b) != want {
			t.Errorf("records = %s, want %s", b, want)
		}
		// A SQL query's columns have no semantic type: nothing but AQL says what a
		// column means.
		var types []string
		for _, c := range r.Columns {
			types = append(types, string(c.SemanticType)+"|"+c.ArrowType.Name()+"|"+strings.ToLower(c.DBType))
		}
		if got, want := strings.Join(types, ", "), "|int|int8, |decimal|numeric, |floating_point|float8, "+
			"|floating_point|float8, |floating_point|float8"; got != want {
			t.Errorf("types = %s, want %s", got, want)
		}

		filter := func(value any) map[string]any {
			return map[string]any{"dataset": "ecommerce", "query": "explore { dimensions { id: products.id } }",
				"input": map[string]any{"filters": []any{map[string]any{"field": "products.id", "operator": "is", "values": []any{value}}}}}
		}
		if res, err := Dispatch(ctx, cc, Request{Command: "query", Args: filter("1")}); err != nil || len(res.Data.(querycmd.QueryResult).Result.Records) != 1 {
			t.Errorf("a number as a string: %v", err)
		}
		_, err = Dispatch(ctx, cc, Request{Command: "query", Args: filter(1)})
		if d, _ := apperr.DetailsOf(err, apperr.ValidationFailed); len(d.Violations) != 1 || d.Violations[0].Field != "input.filters[0].values[0]" {
			t.Errorf("a JSON number: %v, %+v; want a violation on the value", err, d.Violations)
		}
	})

	// show answers the repo with every dataset in full, and a dataset in full; a broken file comes
	// with it, and does not stop what compiles from being shown.
	t.Run("show, its answers", func(t *testing.T) {
		cc := command.CommandContext{Clients: clients, TenantID: "local", Repo: valid, AllowLocalRepo: true, DataPerms: dataperm.Ungoverned()}
		res, err := Dispatch(ctx, cc, Request{Command: "show"})
		if err != nil {
			t.Fatal(err)
		}
		r := res.Data.(anfranode.ShowResult)
		if r.Object.Repo == nil || len(r.Object.Repo.Datasets) != 1 || r.Object.Repo.Datasets[0].Fqn != "ecommerce" || len(r.Object.Repo.Datasets[0].Models) != 1 {
			t.Errorf("the repo: %+v", r.Object)
		}
		res, err = Dispatch(ctx, cc, Request{Command: "show", Args: map[string]any{"fqn": "ecommerce"}})
		if err != nil {
			t.Fatal(err)
		}
		d := res.Data.(anfranode.ShowResult).Object.Dataset
		if d == nil || len(d.Models) != 1 || d.Models[0].Fqn != "products" || len(d.Models[0].Fields) != 2 {
			t.Fatalf("the dataset: %+v", d)
		}
		if f := d.Models[0].Fields[0]; f.Fqn != "products.id" || f.Role != "dimension" || f.Type != "number" || f.Label != "ID" {
			t.Errorf("products.id: %+v", f)
		}

		cc.Repo = broken
		res, err = Dispatch(ctx, cc, Request{Command: "show"})
		if err != nil {
			t.Fatal(err)
		}
		r = res.Data.(anfranode.ShowResult)
		if len(r.Object.Repo.Datasets) != 1 || len(r.Diagnostics) == 0 || r.Diagnostics[0].FilePath != "broken.model.aml" {
			t.Errorf("a broken repo: %+v, %+v", r.Object.Repo, r.Diagnostics)
		}
	})

	ran := map[string]bool{}
	answered := map[string]map[Status]bool{}
	for _, tc := range cases {
		ran[tc.req.Command] = true
		t.Run(tc.name, func(t *testing.T) {
			res, err := Dispatch(ctx, command.CommandContext{Clients: tc.clients, TenantID: "local", Repo: tc.repo, AllowLocalRepo: true, DataPerms: dataperm.Ungoverned(), Exports: store}, tc.req)
			if tc.fails != nil {
				if !errors.Is(err, tc.fails) {
					t.Fatalf("got %v, want %s", err, tc.fails.Code().Qualified())
				}
				if diags, ok := apperr.DetailsOf(err, query.QueryInvalid); ok && len(diags.Diagnostics) == 0 {
					t.Error("query_invalid carries no diagnostics")
				}
				return
			}
			if err != nil {
				t.Fatalf("dispatch: %v", err)
			}
			if res.Status != tc.status {
				t.Errorf("status %s, want %s", res.Status, tc.status)
			}
			if answered[tc.req.Command] == nil {
				answered[tc.req.Command] = map[Status]bool{}
			}
			answered[tc.req.Command][res.Status] = true
		})
	}
	for _, c := range Commands {
		if !ran[c.Name()] {
			t.Errorf("no case runs %s", c.Name())
		}
		if c.CanBeInvalid() && !answered[c.Name()][StatusInvalid] {
			t.Errorf("%s can answer invalid, but no case does", c.Name())
		}
	}
}

// useTestDocs has the docs commands read docs of one page, since the job that
// runs these tests has no docs built. It works only before the first docs
// command of the process, which loads the docs for good.
func useTestDocs(t *testing.T) {
	t.Helper()
	text := "Rank products by revenue.\n"
	var asset bytes.Buffer
	if err := docs.WriteAsset(&asset, docs.Corpus{Pages: []docs.Page{
		{ID: "amql:/aql/rank", Title: "Ranking", Description: "Rank items in AQL.", Text: text, Chunks: docs.Chunks(text)},
	}}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "docs.gob.gz")
	if err := os.WriteFile(file, asset.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANFRA_DOCS_ASSET", file)
}

// shaped is a query on the fixture with everything that shapes a run, with
// over's args over it.
func shaped(over map[string]any) map[string]any {
	args := map[string]any{
		"dataset":   "ecommerce",
		"query":     "explore { dimensions { name: products.name } measures { n: count(products.id) } }",
		"page_size": 10,
		"timezone":  "Asia/Ho_Chi_Minh",
		"input": map[string]any{
			"filters": []any{map[string]any{"field": "products.name", "operator": "is", "values": []any{"Widget"}}},
			"sorts":   []any{map[string]any{"field": "name", "direction": "desc"}},
		},
	}
	for k, v := range over {
		args[k] = v
	}
	return args
}

// startSidecars spawns anfra-node and canal-query from their binaries, as the
// one-shot CLI does, for the whole test.
func startSidecars(ctx context.Context, t *testing.T, r repo.Repo) command.Clients {
	t.Helper()
	clients, stop := startSidecarsUntil(ctx, t, r, nil)
	t.Cleanup(stop)
	return clients
}

// startSidecarsUntil is startSidecars, stopping them when stop is called, for
// a test that needs them stopped before it ends. traceEnv is their tracing
// variables (sidecar.Config.TraceEnv).
func startSidecarsUntil(ctx context.Context, t *testing.T, r repo.Repo, traceEnv map[string][]string) (_ command.Clients, stop func()) {
	t.Helper()
	local, ok := r.Local()
	if !ok {
		t.Fatalf("startSidecars spawns sidecars for a local repo, not %s", r)
	}
	cfg := sidecar.Config{RepoID: local.ID, TraceEnv: traceEnv}
	node := anfranode.New(cfg, anfranode.Config{CompileCachePath: filepath.Join(local.CacheDir(), "compile-cache")})
	if err := node.Start(ctx); err != nil {
		t.Fatalf("start anfra-node: %v", err)
	}
	canal := canalquery.New(cfg, canalquery.Config{})
	if err := canal.Start(ctx); err != nil {
		node.Close(context.WithoutCancel(ctx))
		t.Fatalf("start canal-query: %v", err)
	}
	var once sync.Once
	stop = func() {
		once.Do(func() {
			node.Close(context.WithoutCancel(ctx))
			canal.Close(context.WithoutCancel(ctx))
		})
	}
	t.Cleanup(stop)
	return command.Clients{Node: node.Client(), CanalQuery: canal.Client()}, stop
}

// brokenCopy is the fixture plus a model that does not parse.
func brokenCopy(t *testing.T, fixture string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "broken")
	if err := os.CopyFS(dir, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.model.aml"), []byte("Model broken { type: \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// datedCopy is the fixture with a date on each product, which the warehouse's table has none of.
func datedCopy(t *testing.T, fixture string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "dated")
	if err := os.CopyFS(dir, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "products.model.aml")
	model, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	dated := strings.Replace(string(model), "  table_name:", `  dimension made_at {
    label: 'Made at'
    type: 'datetime'
    definition: @sql timestamp '2026-01-15 10:00:00' + {{ #SOURCE.id }} * interval '1 day';;
  }

  table_name:`, 1)
	if err := os.WriteFile(file, []byte(dated), 0o600); err != nil { //nolint:gosec // G703: a copy under the test's TempDir
		t.Fatal(err)
	}
	return dir
}

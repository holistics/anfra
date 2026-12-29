package query

import (
	"context"
	"encoding/csv"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/query"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// Export runs a query and answers its whole result as a file: a link to
// download it. See docs/designs/exports.md.
var Export = command.Define(command.Def[QueryExportRequestParams, QueryExportResult]{
	Name:  "query.export",
	Short: "Export a query's whole result as a file to download",
	Long:  "Export a query's whole result as a file, and return a link to download it once the file is ready.",
	// It changes something (a file, a link), but only adds it.
	NonDestructive: true,
	Timeout:        30 * time.Minute,
	Needs: func(in QueryExportRequestParams) command.Sidecars {
		return command.Sidecars{Node: in.Lang != "sql", CanalQuery: true}
	},
	Check: QueryExportRequestParams.check,
	CheckCallOrigin: command.CallOriginChecks[QueryExportRequestParams]{
		DataApp: func(ctx context.Context, cc command.CommandContext, app *command.CallingApp, in QueryExportRequestParams) error {
			return in.runInput().checkDataApp(ctx, cc, app, true)
		},
	},
	Errors: append([]apperr.AnyCode{query.QueryInvalid, errcode.QueryFailed, errcode.DataPermsUnenforceable, errcode.ExportsUnavailable, errcode.RepoSettingsInvalid}, appErrors...),
	Run:    runExport,
})

// QueryExportRequestParams is what query.export takes: a query and its input,
// as query takes them (a page among it, which exports that page); and the
// file's format.
type QueryExportRequestParams struct {
	QueryDefinition
	Input            QueryInput                `json:"input,omitempty" doc:"the query's input, for AQL only: the Query Input (filters, conditions, sorts and date drills applied to the AQL before it compiles), a page of rows, the time zone, and the seeds. With input.pagination, the file holds that page; without, every row."`
	Timezone         string                    `json:"timezone,omitempty" deprecated:"true" doc:"deprecated: use input.timezone. Ignored when input.timezone is set."`
	Format           string                    `json:"format,omitempty" enum:"csv" default:"csv" doc:"the file's format"`
	FormatOptions    ExportFormatOptions       `json:"format_options,omitempty" doc:"the format's options"`
	Filename         string                    `json:"filename,omitempty" doc:"the file's name, as a download saves it, with the format's extension added when it has none; when unset or blank, the dataset's or data source's name"`
	CallOrigin       *command.CallOrigin       `json:"call_origin,omitempty" doc:"where the call started, such as the Data App and which of its queries it's for, as the caller says it. A call from a Data App is refused when it queries a dataset the Data App doesn't list, or is in SQL. A call from an app that the Data App declares is also refused when it isn't one of the declared queries, as the app's controls can change it. anfra logs it with the request."`
	ParentCallOrigin *command.ParentCallOrigin `json:"parent_call_origin,omitempty" doc:"where the call was opened from, when it isn't one of the Data App's own queries, such as one for the rows behind a chart's point. Use it instead of call_origin. The query isn't held to the queries the Data App declares, but is refused when its declaration doesn't allow such queries, when it queries a dataset the Data App doesn't list, or is in SQL. It never gives access: the caller needs the same access as without it. anfra logs it with the request."`
	Cache            CacheOptions              `json:"cache,omitempty" doc:"how to use the query cache for this export, as query does: the file is written from a cached result of the same query, or the query runs and its whole result is cached. An export uses it when it sets cache.duration, or when the repo sets a default (query.default.cache.duration). Otherwise it runs on the warehouse, uncached."`
}

// QueryExportResult is query.export's answer: its file's link, and what the
// query cache did for its query, as a query's answer says it.
type QueryExportResult struct {
	command.ExportLink
	Cache CacheResult `json:"cache,omitzero" doc:"what the query cache did for the export's query: whether the file was written from a cached result, and when its rows were read from the warehouse. Absent when the export doesn't use the cache: it sets no cache.duration and the repo no default, or 0s."`
}

func (QueryExportRequestParams) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[QueryExportRequestParams](s)
}

// ExportFormatOptions are a format's options. Each applies to the formats it names;
// given to another, it is refused (check).
type ExportFormatOptions struct {
	Header string `json:"header,omitempty" enum:"labels,names,none" doc:"csv: the header row, the columns' labels by default. \"names\" writes their names instead, which stay stable for programs, and \"none\" leaves the header row out."`
	BOM    bool   `json:"bom,omitempty" doc:"csv: start the file with a UTF-8 byte-order mark, which Excel needs to read non-ASCII text; set it for a file a person will open"`
}

// check refuses what query refuses of the same query, a file name that cannot
// be one, and an option that does not belong to the format. CSV is the only
// format yet, so every option does.
func (in QueryExportRequestParams) check() error {
	if err := in.runInput().check(); err != nil {
		return err
	}
	if name := strings.TrimSpace(in.Filename); name != "" {
		if msg := badFilename(name); msg != "" {
			return command.InvalidArg("filename", "invalid", msg)
		}
	}
	return nil
}

// filename is the file's name: the one asked for, its surrounding spaces
// dropped (check refused a bad one), or, when none is or it is blank, one made
// from what it exports; with the format's extension.
func (in QueryExportRequestParams) filename(exported, ext string) string {
	name := strings.TrimSpace(in.Filename)
	if name == "" {
		name = safeFilename(exported)
	}
	if !strings.EqualFold(filepath.Ext(name), "."+ext) {
		name += "." + ext
	}
	return name
}

// runInput is the export's query as query takes it: no page.
func (in QueryExportRequestParams) runInput() QueryRequestParams {
	return QueryRequestParams{QueryDefinition: in.QueryDefinition, Input: in.Input, Timezone: in.Timezone, CallOrigin: in.CallOrigin, ParentCallOrigin: in.ParentCallOrigin, Cache: in.Cache}.normalize()
}

func (in QueryExportRequestParams) options() ExportFormatOptions { return in.FormatOptions }

// RequestLogAttrs are what the request's log record says of where the call
// started (apikit.RequestLogged).
func (in QueryExportRequestParams) RequestLogAttrs() []slog.Attr {
	return append(in.CallOrigin.LogAttrs(), in.ParentCallOrigin.LogAttrs()...)
}

// streamFunc runs the query, handing its result to h as it arrives: its header,
// then each row.
type streamFunc func(h canalquery.Handler) error

// runExport decides what runs before any file exists, so a query that is
// refused, or does not compile, fails as it would in query; then writes the
// rows as they arrive, through the query cache as query runs them: from a
// cached result of the same query, or from the warehouse, caching it.
func runExport(ctx context.Context, cc command.CommandContext, in QueryExportRequestParams) (_ QueryExportResult, err error) {
	var (
		name      string
		described []anfranode.ExploreColumn
		st        statement
		bounds    = query.Unbounded
		// a page asked for, read as it was compiled; SQL's isn't compiled
		p = newPageReading(in.Input.Pagination, nil)
	)
	// Told to the invocation's query observer as a query run is (execute); its
	// timings kept by a tracker that streams nothing.
	t := newTracker(quiet)
	o := observe(cc, t)
	defer func() { o.finished(ctx, err) }()
	settled, err := in.runInput().withRepoDefaults(cc)
	if err != nil {
		return QueryExportResult{}, err
	}
	in.Input, in.Timezone = settled.Input, ""
	if in.Lang == "sql" {
		sql, err := in.ungoverned(ctx, cc)
		if err != nil {
			return QueryExportResult{}, err
		}
		if err := command.RequireSidecars(cc, command.Sidecars{CanalQuery: true}); err != nil {
			return QueryExportResult{}, err
		}
		if err := command.RequireExports(cc); err != nil {
			return QueryExportResult{}, err
		}
		name = in.DataSource
		o.compiled(ctx, command.CompiledQuery{DataSource: in.DataSource, DataSourceType: sql.DBType(), SQL: in.Query})
		st = statement{query: sql.DataSourceQuery}
	} else {
		aql, limit, err := in.aql()
		if err != nil {
			return QueryExportResult{}, err
		}
		if err := command.RequireSidecars(cc, command.Sidecars{Node: true, CanalQuery: true}); err != nil {
			return QueryExportResult{}, err
		}
		if err := command.RequireExports(cc); err != nil {
			return QueryExportResult{}, err
		}
		src, err := sourceOf(cc)
		if err != nil {
			return QueryExportResult{}, err
		}
		_ = t.begin("compiling_query", 0)
		compiled, err := compileAQL(ctx, cc, src, in.Dataset, aql, in.runInput().run())
		if err != nil {
			return QueryExportResult{}, err
		}
		name, described = in.Dataset, compiled.Columns
		p = newPageReading(in.Input.Pagination, &compiled)
		o.compiled(ctx, command.CompiledQuery{DataSource: compiled.DataSource.Name, DataSourceType: compiled.DataSource.DBType,
			Dataset: in.Dataset, AQL: compiled.AQL, SQL: compiled.SQL})
		dq, err := query.InDataSource(ctx, src.DataSources, compiled)
		if err != nil {
			return QueryExportResult{}, asQueryFailed(err)
		}
		st = statement{query: dq, aql: compiled.AQL, compilerKey: compiled.CacheKey, dataset: in.Dataset}
		bounds = query.ResultBounds{Truncate: limit}
	}
	var cache CacheResult
	link, err := writeCSV(ctx, cc.Exports, in.filename(name, "csv"), in.options(), described, func(h canalquery.Handler) error {
		var err error
		cache, err = st.runCached(ctx, queryRun{cc: cc, in: in.runInput()}, t, cc.Clients.CanalQuery, bounds, p.handler(o.handler(ctx, h)))
		return err
	})
	if err != nil {
		return QueryExportResult{}, err
	}
	return QueryExportResult{ExportLink: link, Cache: cache}, nil
}

// writeCSV writes the query's result as a CSV file in store, and answers its
// link: its header row (unless none is asked for) as soon as the result's
// header arrives, then each row as it arrives, so no row is held.
func writeCSV(ctx context.Context, store command.ExportStore, filename string, opts ExportFormatOptions,
	described []anfranode.ExploreColumn, run streamFunc) (command.ExportLink, error) {
	header := opts.Header
	if header == "" {
		header = "labels"
	}
	contentType := "text/csv; charset=utf-8; header=present"
	if header == "none" {
		contentType = "text/csv; charset=utf-8; header=absent"
	}
	file, err := store.Create(ctx, filename, contentType)
	if err != nil {
		return command.ExportLink{}, fmt.Errorf("create the export's file: %w", err)
	}
	finished := false
	defer func() {
		if !finished {
			_ = file.Abort(context.WithoutCancel(ctx))
		}
	}()

	w := csv.NewWriter(file)
	count := 0
	err = run(canalquery.Handler{
		Header: func(h canalquery.Header) error {
			if err := writeBOM(file, opts.BOM); err != nil { // before the writer has buffered anything
				return err
			}
			if header == "none" {
				return nil
			}
			return w.Write(headerRow(h, described, header))
		},
		Row: func(row canalquery.Row) error {
			cells, err := csvCells(row)
			if err != nil {
				return err
			}
			count++
			return w.Write(cells)
		},
	})
	if err != nil {
		return command.ExportLink{}, asQueryFailed(err)
	}
	if w.Flush(); w.Error() != nil {
		return command.ExportLink{}, fmt.Errorf("write the export's rows: %w", w.Error())
	}

	url, expiresAt, err := file.Done(ctx)
	finished = true
	if err != nil {
		return command.ExportLink{}, fmt.Errorf("finish the export's file: %w", err)
	}
	return command.ExportLink{URL: url, Filename: filename, Format: "csv", RowCount: count, ExpiresAt: expiresAt}, nil
}

func writeBOM(w io.Writer, bom bool) error {
	if !bom {
		return nil
	}
	if _, err := io.WriteString(w, "\xEF\xBB\xBF"); err != nil {
		return fmt.Errorf("write the export's byte-order mark: %w", err)
	}
	return nil
}

// csvCells is a row's cells as CSV writes them: a string as itself, null as an
// empty cell, a number or a boolean as written, with every digit, and an object
// or a list as its JSON.
func csvCells(row canalquery.Row) ([]string, error) {
	var values []jsontext.Value
	if err := jsonkit.Unmarshal(row, &values); err != nil {
		return nil, fmt.Errorf("read a row: %w", err)
	}
	cells := make([]string, len(values))
	for i, v := range values {
		switch v.Kind() {
		case 'n':
		case '"':
			if err := jsonkit.Unmarshal(v, &cells[i]); err != nil {
				return nil, fmt.Errorf("read a cell: %w", err)
			}
		default:
			cells[i] = string(v)
		}
	}
	return cells, nil
}

// headerRow is the header for the result's fields: each column's label, or its
// name.
func headerRow(h canalquery.Header, described []anfranode.ExploreColumn, header string) []string {
	cols := describeColumns(h, described)
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.Name
		if header == "labels" && c.Label != "" {
			out[i] = c.Label
		}
	}
	return out
}

// badFilename says why name cannot be a file's name, or "" when it can. The
// name is never a path on disk: the store keeps it beside the link, and a
// download's header carries it encoded, so it need only be one name, not a
// path, and no longer than a file system allows. What a system forbids in a
// name (a colon on Windows, say) is the browser's to replace where the file
// lands. Any script is welcome.
func badFilename(name string) string {
	switch {
	case strings.Trim(name, ". ") == "":
		return "a file name needs more than dots"
	case strings.ContainsAny(name, `/\`):
		return "a file name is one name, not a path: it cannot hold / or \\"
	case strings.ContainsFunc(name, unicode.IsControl):
		return "a file name cannot hold control characters"
	case len(name) > 255:
		return "a file name is at most 255 bytes"
	}
	return ""
}

// safeFilename makes a file name of what is exported: what badFilename refuses
// replaced, dots and spaces trimmed from its ends, and "export" when nothing
// is left.
func safeFilename(name string) string {
	safe := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, name)
	safe = strings.Trim(safe, ". ")
	if strings.Trim(safe, "_") == "" || badFilename(safe) != "" {
		return "export"
	}
	return safe
}

// quiet is a sink that streams nothing: an export's tracker keeps its timings
// for its query observer, and tells no one its phases.
var quiet = sink{
	status:    func(string) error { return nil },
	warehouse: func(string) error { return nil },
	scanned:   func(int64) {},
}

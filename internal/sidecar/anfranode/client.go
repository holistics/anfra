package anfranode

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/repofiles"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// Client talks to an anfra-node over JSON-RPC. It is address-based and
// owns no process, so it works against a host-spawned sidecar (Unix socket) or
// an external one reachable over TCP (docker-compose / k8s).
type Client struct {
	baseURL string
	// socketPath is the Unix socket of an anfra-node that anfra spawned, ""
	// for one at a URL.
	socketPath string
	http       *http.Client
}

// NewClientUnix dials a host-spawned sidecar over its Unix socket.
func NewClientUnix(socketPath string) *Client {
	c := &Client{baseURL: "http://unix", socketPath: socketPath}
	return c.WithTransport(&http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		},
	})
}

// WithTransport is the client sending its requests over transport, such as one
// whose requests wait for an anfra-node that is being restarted. Its HTTP client
// is a new one, so anything that wraps the HTTP client has to come after.
func (c *Client) WithTransport(transport http.RoundTripper) *Client {
	t := *c
	t.http = &http.Client{Transport: transport}
	return &t
}

// NewClientHTTP connects to an anfra-node reachable over TCP, e.g. a
// docker-compose / k8s service. No process is owned.
func NewClientHTTP(baseURL string) *Client {
	baseURL = strings.TrimRight(baseURL, "/")
	return &Client{baseURL: baseURL, http: &http.Client{}}
}

// RepoRef names a request's repo to anfra-node: its compile-cache identity, and
// exactly one of where its files are, a directory (RepoPath) or a revision a host
// keeps (Revision, "<repo>@<sha>"). With a directory go the AML files to read in
// it (Files): which files a repo has is anfra's to say (internal/repofiles), and
// anfra-node never lists the directory itself. RefTo builds it from a repo; every
// repo-scoped call checks it before it leaves the process, so a caller that
// sends neither or both fails here, with a stack that names it, rather than with
// an error off the wire.
//
// anfra-node holds no repo identity of its own (one process can serve many
// repos), so RepoID is required. It is the repo's stable identity, never the
// revision: anfra-node's compile cache is an incremental seed keyed by it, made
// exactly the requested files on every request, so a stable key keeps commits
// incremental and the content keeps it correct.
type RepoRef struct {
	RepoID   string `json:"repoId"`
	RepoPath string `json:"repoPath,omitempty"`
	// Files are the paths of the AML files in RepoPath, relative to it and
	// slash-separated: empty for a repo without any, nil only with a Revision.
	Files    []string `json:"files,omitzero"`
	Revision string   `json:"revision,omitempty"`
}

// RefTo is r as anfra-node names it, with a local repo's files as they are now.
// It fails when they can't be listed, such as when the repo's ignore setting
// can't be read.
func RefTo(r repo.Repo) (RepoRef, error) {
	ref := RepoRef{RepoID: r.ID()}
	if local, ok := r.Local(); ok {
		files, err := repofiles.AML(local.Dir)
		if err != nil {
			return RepoRef{}, err
		}
		ref.RepoPath, ref.Files = local.Dir, files
	}
	if rev, ok := r.Revision(); ok {
		ref.Revision = rev
	}
	return ref, nil
}

func (r RepoRef) check() error {
	switch {
	case r.RepoID == "":
		return errors.New("anfra-node: RepoID is required on repo-scoped requests; " +
			"anfra-node keeps no repo identity of its own, so the caller names the repo " +
			"(tenant-qualified where the deployment is shared)")
	case (r.RepoPath == "") == (r.Revision == ""):
		return errors.New("anfra-node: a repo-scoped request names exactly one of RepoPath and Revision; build it with RefTo")
	case (r.RepoPath == "") != (r.Files == nil):
		return errors.New("anfra-node: a repo-scoped request names the Files in its RepoPath, and none with a Revision; build it with RefTo")
	}
	return nil
}

// readyWait is how long WaitReady waits for anfra-node; a variable so that a
// test can wait less.
var readyWait = 10 * time.Second

// WaitReady polls /health until the sidecar answers or the deadline passes.
//
// At the deadline, a sidecar that anfra spawned didn't start, and its own
// output says why. One at a URL didn't respond, so the last check's failure
// is kept to say why.
func (c *Client) WaitReady(ctx context.Context) error {
	wait := readyWait
	// Ends a health check that never answers, too.
	checkCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	last := errors.New("the health check got no answer")
	for {
		req, _ := http.NewRequestWithContext(checkCtx, http.MethodGet, c.baseURL+"/health", nil)
		resp, err := c.http.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			err = fmt.Errorf("health check returned %s", resp.Status)
		}
		if checkCtx.Err() == nil { // else it failed only because the wait ended
			last = err
		}
		select {
		case <-checkCtx.Done():
		case <-time.After(20 * time.Millisecond):
			continue
		}
		if ctx.Err() != nil { // the caller is done, before the deadline
			return fmt.Errorf("anfra-node not ready: %w", ctx.Err())
		}
		if c.socketPath == "" {
			return fmt.Errorf("anfra-node at %s didn't respond within %s: %v", c.baseURL, wait, last)
		}
		return fmt.Errorf("anfra-node didn't start within %s", wait)
	}
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResponse struct {
	Result jsontext.Value `json:"result"`
	Error  *struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Data    jsontext.Value `json:"data"`
	} `json:"error"`
}

// RPCInvalidParams is the JSON-RPC code anfra-node answers a public error with:
// a refusal it classified, with data {code, path?, details?}. Anything else it
// answers is its own failure, -32603 with no data. See anfra-node's
// docs/designs/errors.md.
const RPCInvalidParams = -32602

// The codes of anfra-node's public errors (their data.code).
const (
	// InvalidInput: a param is missing, malformed, or names something that
	// cannot be used (a dataset that is not there, does not compile, or is on a
	// data source the request lacks). Its path names the param.
	InvalidInput = "invalid_input"
	// QueryInvalid: the query does not compile against the dataset. Its details
	// are QueryDiagnostics.
	QueryInvalid = "query_invalid"
)

// QueryDiagnostics is the details of a QueryInvalid error: the query's own
// errors, as aql.validate answers them.
type QueryDiagnostics struct {
	Diagnostics []AQLDiagnostic `json:"diagnostics"`
}

// RPCError is an error anfra-node answered a call with. Data is the error's
// JSON-RPC data, when it carries one: a public error's {code, path?, details?}.
type RPCError struct {
	Method  string
	Code    int
	Message string
	Data    jsontext.Value
}

// When the error is public, meaning anfra-node refused the request and wrote
// the message for users to read (see IsPublic), Error returns just the
// message. Any other error also names the method and the JSON-RPC code, to
// help with debugging.
func (e *RPCError) Error() string {
	if _, ok := e.public(); ok {
		return e.Message
	}
	return fmt.Sprintf("rpc %s error %d: %s", e.Method, e.Code, e.Message)
}

// publicData is a public error's data: which kind, the param refused, and the
// facts for the kind.
type publicData struct {
	Code    string         `json:"code"`
	Path    *string        `json:"path"`
	Details jsontext.Value `json:"details"`
}

func (e *RPCError) public() (publicData, bool) {
	var d publicData
	if e.Code != RPCInvalidParams || jsonkit.Unmarshal(e.Data, &d) != nil || d.Code == "" {
		return publicData{}, false
	}
	return d, true
}

// Path is the param a public error refuses, from the params' root: "fqn",
// "datasetFqn", a Query Input entry's "input.filters[2].operator", "input" for
// the Query Input as a whole. ok is false when the error is not public, or
// refuses no single param.
func (e *RPCError) Path() (path string, ok bool) {
	d, ok := e.public()
	if !ok || d.Path == nil {
		return "", false
	}
	return *d.Path, true
}

// IsPublic reports whether err is, or wraps, a public error of anfra-node's: a
// refusal it classified, rather than its own failure.
func IsPublic(err error) bool {
	e, ok := errors.AsType[*RPCError](err)
	if !ok {
		return false
	}
	_, ok = e.public()
	return ok
}

// DetailsOf is the details of err when it is, or wraps, anfra-node's public
// error with code, decoded as T.
func DetailsOf[T any](err error, code string) (T, bool) {
	var details T
	e, ok := errors.AsType[*RPCError](err)
	if !ok {
		return details, false
	}
	d, ok := e.public()
	if !ok || d.Code != code || jsonkit.Unmarshal(d.Details, &details) != nil {
		return details, false
	}
	return details, true
}

// ArgMap names the arg of a command each of anfra-node's params is, for the
// params its caller gave: {"datasetFqn": "dataset"}. A param not in it is one
// the engine built itself, so anfra-node refusing it is the engine's bug.
type ArgMap map[string]string

// Violation is err, when it is, or wraps, anfra-node's public error refusing a
// param in args, as the violation of that arg. A param maps by prefix, so with
// {"input": "input"}, "input.filters[2].operator" is the arg
// "input.filters[2].operator".
func Violation(err error, args ArgMap) (apperr.Violation, bool) {
	e, ok := errors.AsType[*RPCError](err)
	if !ok {
		return apperr.Violation{}, false
	}
	path, ok := e.Path()
	if !ok {
		return apperr.Violation{}, false
	}
	for param, arg := range args {
		rest, found := strings.CutPrefix(path, param)
		if found && (rest == "" || rest[0] == '.' || rest[0] == '[') {
			return apperr.Violation{Field: arg + rest, Code: "invalid", Message: e.Message}, true
		}
	}
	return apperr.Violation{}, false
}

// timeoutHeader is how long anfra-node lets a request run on its worker, in
// milliseconds. Without it, anfra-node stops the request after its own default,
// 2 minutes, which is less than some commands may take.
const timeoutHeader = "anfra-timeout-ms"

// timeoutMargin is how much longer than the caller's deadline anfra-node may run
// a request. The caller gives up at its deadline, which stops the request, and
// says so in its own words: anfra-node's timeout must not come first.
const timeoutMargin = 5 * time.Second

// maxTimeout is the longest timeout anfra-node takes.
const maxTimeout = math.MaxInt32 * time.Millisecond

// setTimeoutHeader lets the request run until its context's deadline, and leaves
// anfra-node its default when there is none.
func setTimeoutHeader(req *http.Request) {
	deadline, ok := req.Context().Deadline()
	if !ok {
		return
	}
	// Capped before the margin is added: a deadline as far as a duration goes
	// would otherwise overflow.
	timeout := min(max(time.Until(deadline), 0), maxTimeout-timeoutMargin) + timeoutMargin
	req.Header.Set(timeoutHeader, strconv.FormatInt(timeout.Milliseconds(), 10))
}

// Call invokes a JSON-RPC method and unmarshals the result into out (if non-nil).
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	body, err := jsonkit.Marshal(rpcRequest{JSONRPC: "2.0", ID: 1, Method: method, Params: params})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/rpc", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("content-type", "application/json")
	setTimeoutHeader(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return sidecar.Unreachable(ctx, Name, fmt.Errorf("rpc %s: %w", method, err))
	}
	defer resp.Body.Close()

	var rpcResp rpcResponse
	if err := jsonkit.UnmarshalRead(resp.Body, &rpcResp); err != nil {
		err = fmt.Errorf("decode %s response: %w", method, err)
		if exited, ok := sidecar.Exited(ctx, Name, err); ok {
			return exited
		}
		return err
	}
	if rpcResp.Error != nil {
		// Left as anfra-node answered it: what a public error means is the
		// command's to say (Violation, DetailsOf); anything else is unclassified.
		return &RPCError{Method: method, Code: rpcResp.Error.Code, Message: rpcResp.Error.Message, Data: rpcResp.Error.Data}
	}
	if out != nil && rpcResp.Result != nil {
		return jsonkit.Unmarshal(rpcResp.Result, out)
	}
	return nil
}

// Ping is the liveness check. It doesn't wait for an anfra-node that is being
// restarted.
func (c *Client) Ping(ctx context.Context) (map[string]any, error) {
	var res map[string]any
	err := c.Call(sidecar.WithoutWait(ctx), "ping", nil, &res)
	return res, err
}

// Info is what anfra-node reports about itself: its process and, when it runs
// requests in worker processes, its pool of them.
type Info struct {
	PID int `json:"pid"`
	// Pool is absent when anfra-node runs every request in its main process
	// (ANFRA_WORKERS=0), and from a release from before the pool.
	Pool *PoolInfo `json:"pool,omitempty"`
}

// PoolInfo is anfra-node's pool of worker processes at one moment.
type PoolInfo struct {
	// Status is "ready", or "stopping" while the pool shuts down.
	Status string `json:"status"`
	// MaxWorkers is the most worker processes the pool runs. It starts one,
	// and more as requests wait.
	MaxWorkers int `json:"maxWorkers"`
	// Workers is the worker processes running, and Busy how many of them run
	// a request.
	Workers int `json:"workers"`
	Busy    int `json:"busy"`
	// Queued is the requests waiting for a free worker.
	Queued int `json:"queued"`
}

// Info asks anfra-node about itself. Its main process answers, so it answers
// while every worker is busy. As Ping, it doesn't wait for a restart.
func (c *Client) Info(ctx context.Context) (Info, error) {
	var res Info
	err := c.Call(sidecar.WithoutWait(ctx), "info", nil, &res)
	return res, err
}

// CompileDataSource is the name->dialect entry the sidecar needs to compile SQL.
// Connection/credentials are NOT part of this — they stay host-side.
type CompileDataSource struct {
	Name   string `json:"name"`
	DBType string `json:"dbtype"`
}

// CompileDataSources is the repo's data sources as the sidecar takes them: a
// name and a dialect each, without their connections.
func CompileDataSources(dialects []datasource.Dialect) map[string]CompileDataSource {
	out := make(map[string]CompileDataSource, len(dialects))
	for _, d := range dialects {
		out[d.Name] = CompileDataSource{Name: d.Name, DBType: d.DBType}
	}
	return out
}

// CompileToSQLRequest / Result mirror the sidecar's aql.compile_to_sql method.
type CompileToSQLRequest struct {
	RepoRef
	DatasetFqn  string                       `json:"datasetFqn"`
	AQL         string                       `json:"aql"`
	DataSources map[string]CompileDataSource `json:"dataSources"`
	// Input is the query's Query Input, applied by rewriting the AQL before it
	// compiles. Nil: none.
	Input *QueryTransforms `json:"input,omitempty"`
	// Pagination asks for one page of rows: of the result's, or of a pivot's
	// grid, and of its columns too. The result says how to read the page
	// (CompileToSQLResult.RowPage, PivotPage). Nil: every row.
	Pagination *Pagination `json:"pagination,omitempty"`
	// Seeds are the values the query compiles with that anfra-node would
	// otherwise generate for the request. Nil: all generated.
	Seeds   *Seeds          `json:"seeds,omitempty"`
	Options *CompileOptions `json:"options,omitempty"`
}

// Seeds are values generated for each request when unset, and returned with
// the result, so the query sent again with them compiles to the same SQL and
// cache key. ReferenceTime is the time relative dates are counted from, as an
// ISO 8601 date-time.
type Seeds struct {
	ReferenceTime string `json:"referenceTime,omitempty"`
}

// QueryTransforms is a query's Query Input: the structured transforms it
// carries on one run (a Data App's control filters, cross-filter conditions,
// sorts and date drills), applied by anfra-node rewriting its AQL before it
// compiles. The core API passes it through in these names, amql's and the Anfra
// SDK's: anfra-node checks the values (an operator, a grain).
type QueryTransforms struct {
	Filters    []QueryFilter    `json:"filters,omitempty" doc:"conditions on fields, and groups of them in an or, ANDed with the query's own filters"`
	Conditions []QueryCondition `json:"conditions,omitempty" doc:"AQL conditions ANDed with the query's own filters"`
	Sorts      []QuerySort      `json:"sorts,omitempty" doc:"sorts by result column, replacing the query's own"`
	DateDrills []QueryDateDrill `json:"dateDrills,omitempty" doc:"grain changes on date fields. The fields keep their column names."`
}

// IsZero reports transforms that change nothing: none of each.
func (t QueryTransforms) IsZero() bool {
	return len(t.Filters) == 0 && len(t.Conditions) == 0 && len(t.Sorts) == 0 && len(t.DateDrills) == 0
}

type QueryCondition struct {
	Expr string `json:"expr" doc:"an AQL condition"`
}

type QuerySort struct {
	Field     string `json:"field" doc:"a result column's name"`
	Direction string `json:"direction" enum:"asc,desc" doc:"the direction"`
}

type QueryDateDrill struct {
	Field string `json:"field" doc:"model.field: a date field"`
	Grain string `json:"grain" doc:"the grain, such as month"`
}

// Pagination is one 1-based page of rows; for a pivot, of its grid's rows,
// and of its columns too with Columns (every column without).
type Pagination struct {
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
	Columns  *Page `json:"columns,omitempty"`
}

// Page is one 1-based page.
type Page struct {
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
}

// RowPage is how to read a page of a query that isn't a pivot: its SQL answers
// up to Rows+1 rows. Keep the first Rows; one more says there is a next page.
type RowPage struct {
	Rows int `json:"rows"`
}

// PivotPage is how to read a page of a pivot: keep every row, since a page of
// its grid's rows has any number of them (a row a cell, the header rows, the
// totals, placeholders). Every row has the grid's counts, in these two
// columns: its rows, the grand total not counted, and its columns, the total
// column not counted.
type PivotPage struct {
	RowCountColumn    string `json:"rowCountColumn"`
	ColumnCountColumn string `json:"columnCountColumn"`
}

// WeekStartDays are the days anfra-node takes as a week's start
// (CompileOptions.WeekStartDay), Monday first.
var WeekStartDays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// CompileOptions are the compile options anfra sets. TimezoneRegion is an IANA
// zone, for relative dates and date truncation. UseV2Compiler picks the AQL v2
// pipeline for compiling and type-checking; anfra-node defaults it to true, so
// it is always sent.
type CompileOptions struct {
	TimezoneRegion string `json:"timezoneRegion,omitempty"`
	// WeekStartDay is the day weeks start on, one of WeekStartDays. Unset,
	// anfra-node uses each database's own week for grouping by week, but
	// Monday for relative dates, so anfra always sets it.
	WeekStartDay  string `json:"weekStartDay,omitempty"`
	UseV2Compiler bool   `json:"useV2Compiler"`
	// AllowAdhocSqlPassthroughFunctions lets the query itself call a SQL
	// passthrough function (sql_text, agg_number, ...); false refuses each call
	// as an invalid query. Those inside the dataset's metrics and its models'
	// fields run either way. anfra-node defaults it to true, so it is always
	// sent, and false, the zero value, is the safe one.
	AllowAdhocSqlPassthroughFunctions bool `json:"allowAdhocSqlPassthroughFunctions"`
}

type CompileToSQLResult struct {
	SQL string `json:"sql"`
	// AQL is the query that compiled: the AQL with its Query Input applied.
	AQL        string            `json:"aql"`
	DataSource CompileDataSource `json:"dataSource"` // the data source the SQL targets (for execution routing)
	// Columns describes each output column of an explore query; absent for other
	// query shapes.
	Columns []ExploreColumn `json:"columns,omitempty"`
	// CacheKey identifies the query as it runs: two with the same key return
	// the same rows, in the same order, from the same data source. Empty from
	// an anfra-node that doesn't compute one.
	CacheKey string `json:"cacheKey,omitempty"`
	// Seeds are the seeds the query compiled with, every one filled in. Nil
	// from an anfra-node that doesn't return them.
	Seeds *Seeds `json:"seeds,omitempty"`
	// RowPage is set for a page of a query that isn't a pivot, PivotPage for
	// a page of a pivot: how to read its rows. Neither from an anfra-node that
	// compiles a page as LIMIT/OFFSET of pageSize rows.
	RowPage   *RowPage   `json:"rowPage,omitempty"`
	PivotPage *PivotPage `json:"pivotPage,omitempty"`
	// Compiler is what compiled the query. Empty from an anfra-node that doesn't
	// say.
	Compiler Compiler `json:"compiler,omitzero"`
}

// Compiler is the build of anfra-node that compiled a query. Its versions are
// empty when that isn't known.
type Compiler struct {
	Versions CompilerVersions `json:"versions"`
}

// CompilerVersions are the versions of a build of anfra-node, and of the packages
// in it that decide what a query compiles to. Each is dev when run from source.
type CompilerVersions struct {
	// AnfraNode is the build's own version, such as 0.26.0. It changes with every
	// release, so it covers the others. They don't cover anfra-node's own code.
	AnfraNode string `json:"anfraNode"`
	AML       string `json:"aml"`    // the AML parser and compiler
	AMLStd    string `json:"amlStd"` // AML's standard library
	AMQL      string `json:"amql"`   // the AQL compiler
}

// ExploreColumn is one column of a query's answer: the key its values come back
// under, and the dataset field it draws, in the names AQL uses in the dataset.
// anfra-node describes an explore query's; the core API passes them through in
// these names, amql's and the Anfra SDK's.
type ExploreColumn struct {
	Name        string   `json:"name" doc:"the column's key, as in fields"`
	FieldName   string   `json:"fieldName" doc:"the field it draws, or for an adhoc column, its name"`
	ModelID     string   `json:"modelId,omitempty" doc:"the model of fieldName, as the dataset names it. Absent for a dataset metric or an adhoc column."`
	Label       string   `json:"label"`
	Adhoc       bool     `json:"adhoc" doc:"a query-local expression, not a field the dataset defines"`
	IsMeasure   bool     `json:"isMeasure"`
	Aggregation string   `json:"aggregation,omitempty" doc:"an aggregated field's aggregation, such as sum or count distinct"`
	Models      []string `json:"models,omitempty" doc:"the models a measure aggregates. Absent for a dimension."`
	Expression  string   `json:"expression,omitempty" doc:"a measure's AQL, as the query wrote it. Absent for a dimension."`
	// Type is the AMQL type the type checker gives the column's expression
	// (number, text, date, ...), not the type its field declares: a count of a
	// text field is a number. Absent from an anfra-node before 0.4.0.
	Type      string           `json:"type,omitempty"`
	Transform *ColumnTransform `json:"transform,omitempty" doc:"the function of its field a dimension shows. Absent when it shows the field itself."`
}

// ColumnTransform is the function of its field a column shows, when it doesn't
// show the field itself. Kind says which function, so a reader can refuse a
// kind it doesn't know rather than take the column for its field.
type ColumnTransform struct {
	Kind  string `json:"kind" enum:"date_trunc" doc:"which function. \"date_trunc\": the field truncated to a date grain, as date_trunc(field, 'month') or field | month() writes it. Refuse a kind you don't know."`
	Grain string `json:"grain,omitempty" doc:"for date_trunc, the grain, such as month, from the grains a date drill takes"`
}

// CompileToSQL compiles an AQL query against a dataset into dialect SQL.
func (c *Client) CompileToSQL(ctx context.Context, req CompileToSQLRequest) (CompileToSQLResult, error) {
	var res CompileToSQLResult
	if err := req.RepoRef.check(); err != nil {
		return res, err
	}
	err := c.Call(ctx, "aql.compile_to_sql", req, &res)
	return res, err
}

// ValidateAMLRequest mirrors the sidecar's aml.validate params. Paths are
// file/dir/glob selectors relative to the repo; empty validates the whole repo.
// No data sources are involved — this type-checks AML.
type ValidateAMLRequest struct {
	RepoRef
	Paths   []string            `json:"paths,omitempty"`
	Options *ValidateAMLOptions `json:"options,omitempty"`
}

// ValidateAMLOptions are the aml.validate options anfra sets. UseV2Compiler
// type-checks the repo's AQL with the AQL v2 compiler; anfra-node defaults it to
// false, and one that predates it ignores it.
type ValidateAMLOptions struct {
	UseV2Compiler bool `json:"useV2Compiler"`
}

// CompileError is an AML file that failed to compile (interpret). Row/Col are
// 1-based when a location is known.
type CompileError struct {
	FilePath string `json:"filePath,omitempty"`
	Message  string `json:"message"`
	Row      *int   `json:"row,omitempty"`
	Col      *int   `json:"col,omitempty"`
}

// ReportTraceLoc / ReportTrace locate a validator finding within the AML source.
type ReportTraceLoc struct {
	FilePath string `json:"filePath"`
	Line     *int   `json:"line,omitempty"`
	Column   *int   `json:"column,omitempty"`
}

type ReportTrace struct {
	Kind string          `json:"kind"`
	Name string          `json:"name"`
	Loc  *ReportTraceLoc `json:"loc,omitempty"`
}

// ValidationReport is one finding from the validator suite. Severity is
// "error", "warning", or "info".
type ValidationReport struct {
	Validator string        `json:"validator"`
	FilePath  string        `json:"filePath"`
	Type      string        `json:"type"`
	Fqn       string        `json:"fqn"`
	Severity  string        `json:"severity"`
	Message   string        `json:"message"`
	Code      any           `json:"code,omitzero"`
	Trace     []ReportTrace `json:"trace,omitempty"`
}

// ValidateAMLResult mirrors the sidecar's aml.validate result: files that failed
// to compile, plus the validator suite's findings. UnmatchedPaths are the
// request's Paths that selected no AML file (anfra-node 0.12.0 on; nil before).
type ValidateAMLResult struct {
	CompileErrors  []CompileError     `json:"compileErrors"`
	Reports        []ValidationReport `json:"reports"`
	UnmatchedPaths []string           `json:"unmatchedPaths"`
}

// ValidateAML validates an AML repo (compile + validator suite) for the selected
// paths and returns the findings.
func (c *Client) ValidateAML(ctx context.Context, req ValidateAMLRequest) (ValidateAMLResult, error) {
	var res ValidateAMLResult
	if err := req.RepoRef.check(); err != nil {
		return res, err
	}
	err := c.Call(ctx, "aml.validate", req, &res)
	return res, err
}

// AQLDiagnostic is one AQL type-check finding. Severity is "error" or "warning";
// Line/Column are 1-based positions when known.
type AQLDiagnostic struct {
	Message  string `json:"message"`
	Severity string `json:"severity"`
	Line     *int   `json:"line,omitempty"`
	Column   *int   `json:"column,omitempty"`
}

type ValidateAQLResult struct {
	Diagnostics []AQLDiagnostic `json:"diagnostics"`
}

// ValidateAQL type-checks a single AQL query against a dataset (same inputs as
// CompileToSQL) and returns its diagnostics instead of throwing on the first error.
func (c *Client) ValidateAQL(ctx context.Context, req CompileToSQLRequest) (ValidateAQLResult, error) {
	var res ValidateAQLResult
	if err := req.RepoRef.check(); err != nil {
		return res, err
	}
	err := c.Call(ctx, "aql.validate", req, &res)
	return res, err
}

// CatalogIngestRequest mirrors anfra-node's catalog.ingest params: the
// catalog's context, optionally the one context source to ingest, and the
// data sources whose warehouses the catalog holds. anfra-node owns source
// parsing and ingestion internals.
type CatalogIngestRequest struct {
	Context     CatalogContext      `json:"context"`
	Source      string              `json:"source,omitempty"`
	DataSources []CatalogDataSource `json:"dataSources,omitempty"`
}

// CatalogContext is the repo a catalog call is about, as anfra-node needs it:
// the repo, named as every repo-scoped call names it (a directory, or a revision
// a host keeps), and the canal-query to reach its context sources through.
// anfra-node reads the context sources from the repo itself
// (.anfra/context_sources.yml), as it reads its AML, so a managed repo, which has
// no directory, needs no path either. catalog.ingest, catalog.search and
// catalog.lineage all take it, so search and lineage can ingest on their own and
// need no catalog.ingest first.
type CatalogContext struct {
	RepoRef
	CanalQueryBaseURL string `json:"canalQueryBaseUrl"`
}

// CatalogDataSource is a data source the catalog is built from: its name,
// dbtype and schema snapshot, without its connection.
type CatalogDataSource struct {
	Name     string                   `json:"name"`
	DBType   string                   `json:"dbtype"`
	Snapshot connector.SchemaSnapshot `json:"snapshot"`
}

// CatalogContextOf is r's catalog context, its context sources reached through
// the canal-query at canalQueryBaseURL.
func CatalogContextOf(r repo.Repo, canalQueryBaseURL string) (CatalogContext, error) {
	ref, err := RefTo(r)
	if err != nil {
		return CatalogContext{}, err
	}
	return CatalogContext{RepoRef: ref, CanalQueryBaseURL: canalQueryBaseURL}, nil
}

// IngestCatalog builds the local search catalog through anfra-node. The
// anfra-node method is a void RPC: success means the catalog was written, while
// failures are returned through the JSON-RPC error channel.
func (c *Client) IngestCatalog(ctx context.Context, req CatalogIngestRequest) error {
	if err := req.Context.check(); err != nil {
		return err
	}
	return c.Call(ctx, "catalog.ingest", req, nil)
}

// CatalogSearchRequest mirrors anfra-node's catalog.search params. The Go host
// supplies the catalog's context; anfra-node owns search parsing, planning, and
// result shaping.
type CatalogSearchRequest struct {
	Context CatalogContext `json:"context"`
	Query   string         `json:"query"`
	Limit   int            `json:"limit,omitzero"`
	Offset  int            `json:"offset,omitzero"`
}

type CatalogSearchResult map[string]any

// SearchCatalog searches the active local catalog through anfra-node.
func (c *Client) SearchCatalog(ctx context.Context, req CatalogSearchRequest) (CatalogSearchResult, error) {
	var res CatalogSearchResult
	if err := req.Context.check(); err != nil {
		return res, err
	}
	err := c.Call(ctx, "catalog.search", req, &res)
	return res, err
}

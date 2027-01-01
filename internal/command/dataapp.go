package command

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/holistics/anfra/internal/dataapp"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
)

// DataApps are the repo's Data Apps that the caller may open. A host supplies
// them, since only it knows where they are kept and who may open each.
type DataApps interface {
	List(ctx context.Context) ([]DataAppEntry, error)
	// Definition is the HTML of the Data App at path. It fails with
	// apperr.NotFound when there is none that the caller may open.
	Definition(ctx context.Context, path string) ([]byte, error)
}

// DataAppEntry is a Data App as a list names it.
type DataAppEntry struct {
	Path  string `json:"path" doc:"the Data App's path in the repo, such as apps/sales.html"`
	Title string `json:"title" doc:"its title, or its file's name when it has none"`
}

// CallOrigin is where a call started: its provenance, as the caller says it.
// The ops hold a call from a Data App to the datasets the Data App lists
// (Def.CheckCallOrigin), and answer the same otherwise. It's never part of
// a cache key. anfra logs it with the request, and a host may read it to decide
// what the caller may do.
//
// The Data App's id is what limits the call, so the page that hosts the app sets
// it, never the app's own code.
//
// Each field is a kind of origin, and has its check in CallOriginChecks.
type CallOrigin struct {
	DataApp *DataAppCall `json:"data_app,omitempty" doc:"the Data App the call started in, and which of its queries or filter controls it is for, as its page says it: none of them for a call for its page as a whole"`
}

// Check refuses a call origin that says two things at once.
func (o *CallOrigin) Check() error {
	if o == nil {
		return nil
	}
	return o.DataApp.Check("call_origin.data_app")
}

// LogAttrs are the request log's attributes for o: none without one.
func (o *CallOrigin) LogAttrs() []slog.Attr {
	if o == nil {
		return nil
	}
	return o.DataApp.LogAttrs()
}

// ParentCallOrigin is where an exploratory query was opened from: a query that
// isn't one of the app's own, such as one for the rows behind a chart's point. Its Data App still limits the call to the datasets it
// lists, and has to allow such queries, but the call isn't held to the queries it
// declares.
//
// It can only limit a call, never widen it, since anyone who calls the API can
// write any parent. So a host requires at least what it would if the call
// named no app.
//
// Its kinds are CallOrigin's. It's a type of its own so that one is never taken
// for the other.
type ParentCallOrigin struct {
	DataApp *DataAppCall `json:"data_app,omitempty" doc:"the Data App the call was opened from, and which of its queries it was opened on"`
}

// Check refuses a parent call origin that says two things at once.
func (o *ParentCallOrigin) Check() error {
	if o == nil {
		return nil
	}
	return o.DataApp.Check("parent_call_origin.data_app")
}

// LogAttrs are the request log's attributes for o: none without one.
func (o *ParentCallOrigin) LogAttrs() []slog.Attr {
	if o == nil || o.DataApp == nil {
		return nil
	}
	return append(o.DataApp.LogAttrs(), slog.Bool("data_app_exploratory", true))
}

// DataAppCall is the Data App a call comes from, and what in it the call is
// for (CallOrigin): its app and a query or a filter control, or none of them
// for a call for its page as a whole, such as the datasets it uses.
type DataAppCall struct {
	ID     string `json:"id" minLength:"1" doc:"the Data App's id: its path in the repo, such as apps/sales.html"`
	App    string `json:"app,omitempty" maxLength:"100" pattern:"^([A-Za-z][A-Za-z0-9_-]*)?$" doc:"which of the Data App's apps the call is for, by its name. Leave it out for the app without a name"`
	Query  string `json:"query,omitempty" doc:"the name of that app's query the call runs or exports. Not with filter."`
	Filter string `json:"filter,omitempty" doc:"the name of that app's filter control the call suggests values for. Not with query."`
}

// Check refuses a call that names both a query and a filter. arg is the
// field's name, for the refusal.
func (c *DataAppCall) Check(arg string) error {
	if c != nil && c.Query != "" && c.Filter != "" {
		return InvalidArg(arg+".filter", "invalid", "a call is for one query or one filter control, so it can't name both")
	}
	return nil
}

// LogAttrs are the request log's attributes for c (http.request's data_app
// and data_app_call): none without one.
func (c *DataAppCall) LogAttrs() []slog.Attr {
	if c == nil {
		return nil
	}
	attrs := []slog.Attr{slog.String("data_app", c.ID)}
	if call := c.call(); call != "" {
		attrs = append(attrs, slog.String("data_app_call", call))
	}
	return attrs
}

// call is what in the Data App the call is for, as data_app_call logs it:
// the kind and the name, after the app's name if it has one, such as
// query/byDept or builder/filter/region. None when it names neither.
func (c *DataAppCall) call() string {
	call := ""
	switch {
	case c.Query != "":
		call = "query/" + c.Query
	case c.Filter != "":
		call = "filter/" + c.Filter
	}
	if call != "" && c.App != "" {
		return c.App + "/" + call
	}
	return call
}

// CallingApp is the Data App a call comes from, and what it may ask.
type CallingApp struct {
	dataapp.App
	// Call is the call's origin in the Data App, or its parent when it's Exploratory.
	Call DataAppCall
	// Exploratory is whether the call was opened from the Data App rather than
	// made by it. The input says so by which origin it has (ParentCallOrigin), so
	// it isn't a field of Call, which is the input's own.
	Exploratory bool
}

// CallingApp is the Data App the call is from, for a command whose answer depends on it. Nil when
// it's from none, which holds it to nothing.
func (cc CommandContext) CallingApp() *CallingApp { return cc.callingApp }

// DataAppQuery is a query that a Data App declares.
type DataAppQuery struct {
	DataApp string // the Data App's id
	Name    string // the query's name in the declaration
	Dataset string
	AQL     string
}

// CompiledDataAppQuery is what a DataAppQuery compiles to, whoever runs it.
//
// A host saves it. What it saved before a field was added here lacks that field, so adding one means
// that hosts have to save it, and compile again what they saved without it. Compiler is only for
// deciding whether to save it.
type CompiledDataAppQuery struct {
	// Columns are the query's columns. None when it doesn't compile.
	Columns []anfranode.ExploreColumn
	// Compiler is the build of anfra-node that compiled it. During an upgrade it can be another than
	// the host expects, so a host that saves the query under a version compares the two. Its versions
	// are "" when that isn't known: an older anfra-node doesn't say, nor does one that finds the query
	// invalid.
	Compiler anfranode.Compiler
}

// readCallingApp reads the Data App that call names.
func (cc CommandContext) readCallingApp(ctx context.Context, call DataAppCall) (*CallingApp, error) {
	app, err := cc.ReadDataApp(ctx, call.ID)
	if err != nil {
		return nil, err
	}
	return &CallingApp{App: app, Call: call}, nil
}

// ReadDataApp reads the Data App named id as the host gives it (CommandContext.LoadDataApp), or from a
// local repo's file.
func (cc CommandContext) ReadDataApp(ctx context.Context, id string) (dataapp.App, error) {
	if cc.LoadDataApp != nil {
		return cc.LoadDataApp(ctx, id)
	}
	local, ok := cc.Repo.Local()
	if !ok {
		return dataapp.App{}, fmt.Errorf("a call from the Data App %s in repo %s, whose host doesn't say how to read its Data Apps (Invocation.LoadDataApp)", id, cc.Repo)
	}
	app, ok := dataapp.ReadLocal(local.Dir, id)
	if !ok {
		return dataapp.App{}, apperr.New(apperr.NotFound, fmt.Sprintf("There's no Data App at %s.", id))
	}
	return app, nil
}

// CheckDataset refuses a dataset that the app doesn't list as one it uses.
func (a *CallingApp) CheckDataset(fqn string) error {
	if a.Lists(fqn) {
		return nil
	}
	return apperr.New(errcode.DatasetNotListedInApp, fmt.Sprintf("%s doesn't list dataset %q, so it can't use it. "+
		"Someone who can edit the app can add it to its <meta name=\"anfra-datasets\">.", a.Call.ID, fqn))
}

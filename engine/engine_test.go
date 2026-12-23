package engine_test

import (
	"context"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/sdkscript/sdkscripttest"
	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/jsonkit"

	"github.com/holistics/anfra/engine"
)

// The tests in this file deliberately import only the public package, exactly
// as a consumer in another module would. If any of them needs something from
// internal/, that is a signal the facade is missing something — not a reason to
// reach past it.

func TestCommandsReportsTheRegistryByNameOnly(t *testing.T) {
	names := engine.Commands()
	if len(names) == 0 {
		t.Fatal("Commands() returned nothing")
	}
	// version is the one command certain to exist and to need no sidecars.
	var found bool
	for _, n := range names {
		if n == "version" {
			found = true
		}
		if n == "" {
			t.Error("Commands() returned an empty name")
		}
	}
	if !found {
		t.Errorf("Commands() = %v, expected it to include \"version\"", names)
	}
}

// A caller must not be able to mutate the registry through the slice it is
// handed.
func TestCommandsReturnsACopy(t *testing.T) {
	first := engine.Commands()
	if len(first) == 0 {
		t.Fatal("Commands() returned nothing")
	}
	first[0] = "clobbered"
	if engine.Commands()[0] == "clobbered" {
		t.Error("mutating the returned slice changed the registry")
	}
}

// The headline guarantee of this package: a host that has not said what the
// caller may see gets nothing, for every command.
func TestDispatchRefusesUndecidedPermissions(t *testing.T) {
	for _, name := range engine.Commands() {
		_, err := engine.Dispatch(context.Background(), engine.Invocation{}, engine.Request{Command: name})
		if err == nil {
			t.Errorf("command %q ran with undecided DataPerms", name)
			continue
		}
		if !strings.Contains(err.Error(), "no data permissions") {
			t.Errorf("command %q: want a data-permissions refusal, got: %v", name, err)
		}
	}
}

func TestUngovernedLetsACommandRun(t *testing.T) {
	res, err := engine.Dispatch(context.Background(),
		engine.Invocation{DataPerms: engine.Ungoverned()},
		engine.Request{Command: "version"})
	if err != nil {
		t.Fatalf("version under Ungoverned: %v", err)
	}
	if res.Status != engine.StatusOK {
		t.Errorf("status = %q, want %q", res.Status, engine.StatusOK)
	}
}

func TestGovernedLetsACommandRun(t *testing.T) {
	inv := engine.Invocation{
		DataPerms:   engine.Governed(engine.Attributes{"region": "APAC"}),
		Attribution: engine.Attribution{"tenant": "acme", "user": "u-1"},
	}
	if _, err := engine.Dispatch(context.Background(), inv, engine.Request{Command: "version"}); err != nil {
		t.Fatalf("version under Governed: %v", err)
	}
}

// Naming the caller is not the same as saying what they may see, and the API
// must not let the two be confused.
func TestAttributionAloneIsNotEnough(t *testing.T) {
	inv := engine.Invocation{Attribution: engine.Attribution{"tenant": "acme", "user": "u-1"}}
	_, err := engine.Dispatch(context.Background(), inv, engine.Request{Command: "version"})
	if err == nil {
		t.Fatal("an Attribution was accepted in place of a permissions decision")
	}
}

func TestConnectRequiresBothURLs(t *testing.T) {
	for _, tc := range []struct{ node, canal string }{
		{"", ""},
		{"http://node:8080", ""},
		{"", "http://canal:11320"},
	} {
		_, _, err := engine.Connect(context.Background(), tc.node, tc.canal)
		if err == nil {
			t.Errorf("Connect(%q, %q) succeeded; both URLs are required", tc.node, tc.canal)
		}
	}
}

func TestOpenRepoResolvesIdentity(t *testing.T) {
	r := engine.OpenRepo(t.TempDir())
	if r.ID() == "" {
		t.Error("OpenRepo returned a repo with no ID")
	}
	if local, ok := r.Local(); !ok || local.Dir == "" {
		t.Error("OpenRepo returned a repo with no directory")
	}
}

// Describe covers what Commands lists, through the public API alone.
func TestDescribeMatchesCommands(t *testing.T) {
	specs := engine.Describe()
	names := engine.Commands()
	if len(specs) != len(names) {
		t.Fatalf("%d specs for %d commands", len(specs), len(names))
	}
	for i, s := range specs {
		if s.Name != names[i] || s.Short == "" || len(s.ErrorCodes) == 0 {
			t.Errorf("spec %d: %+v", i, s)
		}
	}
}

// Every ref names an op that takes its input, so a host mounting by it gets the
// op it typed its authorization for.
func TestRefsNameTheirOps(t *testing.T) {
	ops := engine.Ops()
	for name, err := range map[string]error{
		"QueryOp":         apikit.CheckRef(ops, engine.QueryOp),
		"QueryCompileOp":  apikit.CheckRef(ops, engine.QueryCompileOp),
		"QueryValidateOp": apikit.CheckRef(ops, engine.QueryValidateOp),
		"QueryExportOp":   apikit.CheckRef(ops, engine.QueryExportOp),
		"ShowOp":          apikit.CheckRef(ops, engine.ShowOp),
	} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// AppDeclarationReader runs a definition against the datasets it's given, with nothing else: a
// query on one of them is declared, and one on a dataset they don't have throws, as in a browser.
func TestAppDeclarationReaderReadsAgainstTheDatasetsGiven(t *testing.T) {
	reader, err := engine.NewAppDeclarationReader(sdkscripttest.Load(t, sdkscripttest.Declaration))
	if err != nil {
		t.Fatal(err)
	}
	// As a host has them from show's answer.
	var datasets []engine.ShowDataset
	if err := jsonkit.Unmarshal([]byte(`[{"kind": "dataset", "fqn": "sales", "name": "sales", "models": [{
		"fqn": "orders", "name": "orders",
		"fields": [{"fqn": "orders.amount", "name": "amount", "role": "dimension", "type": "number"}]
	}]}]`), &datasets); err != nil {
		t.Fatal(err)
	}

	got, err := reader.Read(context.Background(), []byte(`<script>
const app = Anfra.createApp({});
app.createQuery('total', { dataset: 'sales', aql: 'orders | select(orders.amount)' });
</script>`), datasets)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Complete() || len(got.Apps) != 1 {
		t.Fatalf("declaration: %+v", got)
	}
	if queries, _ := got.Apps[0]["queries"].(map[string]any); queries["total"] == nil {
		t.Fatalf("queries: %+v", got.Apps[0]["queries"])
	}

	got, err = reader.Read(context.Background(), []byte(`<script>
const app = Anfra.createApp({});
app.createQuery('total', { dataset: 'missing', aql: 'orders | select(orders.amount)' });
</script>`), datasets)
	if err != nil {
		t.Fatal(err)
	}
	if got.Complete() || got.Problems[0].Kind != engine.AppDeclarationScriptError {
		t.Errorf("a query on a dataset not given: %+v, want a script error", got)
	}
}

// A definition's app declaration is read from its text: none, one that's wrong, or the app, which
// checks a call as the declaration of a run does.
func TestReadDeclaredApp(t *testing.T) {
	const good = `<script type="application/anfra-app">{ "queries": { "q": { "dataset": "sales", "aql": "x" } } }</script>`

	if app, issues := engine.ReadDeclaredApp([]byte(`<script>Anfra.createApp()</script>`)); app != nil || issues != nil {
		t.Errorf("no app declaration: %+v, %+v", app, issues)
	}
	app, issues := engine.ReadDeclaredApp([]byte("<p></p>\n" + strings.Replace(good, `"aql"`, `"AQL"`, 1)))
	if app != nil || len(issues) != 1 || issues[0].Line != 2 {
		t.Errorf("a broken one: %+v, %+v, want one issue on line 2", app, issues)
	}
	app, issues = engine.ReadDeclaredApp([]byte(good))
	if app == nil || issues != nil {
		t.Fatalf("a good one: %+v, %+v", app, issues)
	}
	if got := app.Check(engine.AppQueryCall{Query: "q", Dataset: "sales", AQL: "x"}, nil); len(got) != 0 {
		t.Errorf("its own query departs: %+v", got)
	}
	if got := app.Check(engine.AppQueryCall{Query: "q", Dataset: "sales", AQL: "y"}, nil); len(got) == 0 {
		t.Error("another AQL conforms")
	}
}

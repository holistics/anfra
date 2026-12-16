package appdeclaration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/sdkscript/sdkscripttest"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/jsonkit"
)

var sales = []anfranode.ShowDataset{{
	Kind: "dataset",
	Fqn:  "sales",
	Name: "sales",
	Models: []anfranode.ShowModel{{
		Fqn:  "orders",
		Name: "orders",
		Fields: []anfranode.ShowField{
			{Fqn: "orders.amount", Name: "amount", Role: "dimension", Type: "number"},
			{Fqn: "orders.status", Name: "status", Role: "dimension", Type: "text"},
			{Fqn: "orders.created_at", Name: "created_at", Role: "dimension", Type: "date"},
		},
	}},
}}

// reader is a Reader on the SDK's own bundle.
func reader(t *testing.T) *appdeclaration.Reader {
	t.Helper()
	r, err := appdeclaration.NewReader(sdkscripttest.Load(t, sdkscripttest.Declaration))
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	return r
}

func read(t *testing.T, definition string) appdeclaration.Result {
	t.Helper()
	res, err := reader(t).Read(context.Background(), []byte(definition), sales)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return res
}

// asJSON is v as JSON, for comparing an answer with what a test expects.
func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := jsonkit.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var round any
	if err := jsonkit.Unmarshal(b, &round); err != nil {
		t.Fatal(err)
	}
	b, _ = jsonkit.Marshal(round)
	return string(b)
}

func TestReadsWhatAnAppDeclares(t *testing.T) {
	res := read(t, `<!doctype html>
<title>Sales</title>
<script>
  const DS = 'sales';
  const app = Anfra.createApp({ title: 'Sales ' + 'overview' });
  app.createQuery('revenue', { dataset: DS, aql: `+"`"+`${DS} | select(orders.amount)`+"`"+` });
</script>`)

	if len(res.Problems) != 0 {
		t.Fatalf("problems: %+v", res.Problems)
	}
	want := `[{"dateDrills":{},"filters":{},"mappings":[],"queries":{"revenue":{"aql":"sales | select(orders.amount)","dataset":"sales"}},"title":"Sales overview"}]`
	if got := asJSON(t, res.Apps); got != want {
		t.Errorf("apps:\n got %s\nwant %s", got, want)
	}
}

func TestAScriptThatThrowsStopsOnlyItself(t *testing.T) {
	res := read(t, `<!doctype html>
<script>
  const app = Anfra.createApp({ title: 'Partial' });
  missingLibrary.call();
  throw new Error('before its queries');
  app.createQuery('never', { dataset: 'sales', aql: 'sales' });
</script>
<script>
  Anfra.apps[0].createQuery('later', { dataset: 'sales', aql: 'sales | select(orders.amount)' });
</script>`)

	want := `[{"kind":"script_error","line":5,"message":"Error: before its queries"}]`
	if got := asJSON(t, res.Problems); got != want {
		t.Errorf("problems:\n got %s\nwant %s", got, want)
	}
	if got := asJSON(t, res.Apps[0]["queries"]); got != `{"later":{"aql":"sales | select(orders.amount)","dataset":"sales"}}` {
		t.Errorf("queries: %s", got)
	}
	if res.Complete() {
		t.Error("a declaration with a problem is complete")
	}
}

func TestAnUnknownDatasetThrowsWhereItIsDeclared(t *testing.T) {
	res := read(t, `<script>
  const app = Anfra.createApp({});
  app.createQuery('known', { dataset: 'sales', aql: 'sales' });

  app.createQuery('unknown', { dataset: 'marketing', aql: 'marketing' });
</script>`)

	if len(res.Problems) != 1 || res.Problems[0].Kind != appdeclaration.ScriptError || res.Problems[0].Line != 5 {
		t.Fatalf("problems: %+v", res.Problems)
	}
	if got := asJSON(t, res.Apps[0]["queries"]); got != `{"known":{"aql":"sales","dataset":"sales"}}` {
		t.Errorf("queries: %s", got)
	}
}

func TestAnInfiniteLoopIsALimitThatKeepsWhatWasDeclared(t *testing.T) {
	start := time.Now()
	res := read(t, `<script>
  Anfra.createApp({ title: 'Before the loop' });
</script>
<script>
  while (true) {}
</script>`)

	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("the run took %s", elapsed)
	}
	if len(res.Problems) != 1 || res.Problems[0].Kind != appdeclaration.Limit {
		t.Fatalf("problems: %+v", res.Problems)
	}
	if len(res.Apps) != 1 || res.Apps[0]["title"] != "Before the loop" {
		t.Errorf("apps: %s", asJSON(t, res.Apps))
	}
}

func TestALimitInTheScriptThatCreatesTheAppIsOnlyALimit(t *testing.T) {
	res := read(t, `<script>
  Anfra.createApp({ title: 'Lost with its script' });
  while (true) {}
</script>`)

	if len(res.Problems) != 1 || res.Problems[0].Kind != appdeclaration.Limit {
		t.Fatalf("problems: %+v", res.Problems)
	}
}

func TestAMemoryBombIsALimit(t *testing.T) {
	for name, bomb := range map[string]string{
		"strings": `let a = []; while (true) a.push('x'.repeat(1e6) + a.length);`,
		"arrays":  `let a = []; while (true) a.push(new Array(1e6).fill(a.length));`,
		"stack":   `function deeper (n) { return deeper(n + 1) + 1; } deeper(0);`,
	} {
		t.Run(name, func(t *testing.T) {
			res := read(t, `<script>Anfra.createApp({ title: 'Before the bomb' });</script><script>`+bomb+`</script>`)

			if len(res.Problems) == 0 || res.Problems[0].Kind != appdeclaration.Limit {
				t.Fatalf("problems: %+v", res.Problems)
			}
			if len(res.Apps) != 1 {
				t.Errorf("apps: %s", asJSON(t, res.Apps))
			}
		})
	}
}

func TestADefinitionWithNoAppHasNoDeclaration(t *testing.T) {
	res := read(t, `<p>Nothing here.</p><script>document.title = 'Not an app';</script>`)

	if len(res.Apps) != 0 || len(res.Problems) != 1 || res.Problems[0].Kind != appdeclaration.NoApp {
		t.Fatalf("result: %s", asJSON(t, res))
	}
}

func TestTwoAppsAnswerTwoDeclarationsInCreationOrder(t *testing.T) {
	res := read(t, `<script>
  const second = () => Anfra.createApp({ title: 'Second' });
  Anfra.createApp({ title: 'First' });
  second();
</script>`)

	if len(res.Apps) != 2 || res.Apps[0]["title"] != "First" || res.Apps[1]["title"] != "Second" {
		t.Fatalf("apps: %s", asJSON(t, res.Apps))
	}
}

func TestMissingExternalScriptsLeaveTheDeclarationWholeAndTheirThrowsAreProblems(t *testing.T) {
	res := read(t, `<!doctype html>
<script src="https://cdn.jsdelivr.net/npm/echarts@6.1.0/dist/echarts.min.js"></script>
<script src="https://cdn.jsdelivr.net/npm/basecoat-css@1.0.2/dist/js/all.min.js" defer></script>
<div id="chart"></div>
<script>
  const app = Anfra.createApp({ title: 'Charts' });
  const revenue = app.createQuery('revenue', { dataset: 'sales', aql: 'sales | select(orders.amount)' });
  const chart = echarts.init(document.getElementById('chart'));
  revenue.subscribe(() => chart.setOption({}));
  document.addEventListener('DOMContentLoaded', () => {
    app.createQuery('onLoad', { dataset: 'sales', aql: 'sales' });
    const settings = JSON.parse(document.getElementById('settings').textContent);
  });
</script>`)

	want := `[{"kind":"script_error","line":12,"message":"SyntaxError: Unexpected end of JSON input"}]`
	if got := asJSON(t, res.Problems); got != want {
		t.Errorf("problems:\n got %s\nwant %s", got, want)
	}
	if got := asJSON(t, res.Apps[0]["queries"]); got != `{"onLoad":{"aql":"sales","dataset":"sales"},"revenue":{"aql":"sales | select(orders.amount)","dataset":"sales"}}` {
		t.Errorf("queries: %s", got)
	}
}

func TestScriptsRunAsABrowserRunsThem(t *testing.T) {
	res := read(t, `<!doctype html>
<script type="module">
  Anfra.apps[0].createQuery('fromModule', { dataset: 'sales', aql: 'module' });
  throw new Error('a module threw');
</script>
<script type="application/json" id="data">{ "not": "a script" }</script>
<template><script>Anfra.createApp({ title: 'In a template' });</script></template>
<script nomodule>Anfra.createApp({ title: 'No module' });</script>
<script>
  const app = Anfra.createApp({ title: 'Classic first' });
  window.order = ['classic'];
</script>
<script type="text/javascript">
  document.addEventListener('DOMContentLoaded', () => window.order.push('DOMContentLoaded:' + document.readyState));
  addEventListener('load', () => window.order.push('load:' + document.readyState));
  Promise.resolve().then(() => window.order.push('microtask'));
  setTimeout(() => app.createQuery('fromTimer', { dataset: 'sales', aql: 'timer' }), 0);
</script>
<script>
  document.addEventListener('DOMContentLoaded', () => window.order.push('after modules: ' + Object.keys(app.toJSON().queries)));
  addEventListener('load', () => app.createQuery('order', { dataset: 'sales', aql: window.order.join(', ') }));
</script>`)

	want := `[{"kind":"script_error","line":4,"message":"Error: a module threw"}]`
	if got := asJSON(t, res.Problems); got != want {
		t.Errorf("problems:\n got %s\nwant %s", got, want)
	}
	if len(res.Apps) != 1 {
		t.Fatalf("apps: %s", asJSON(t, res.Apps))
	}
	wantQueries := `{"fromModule":{"aql":"module","dataset":"sales"},"order":{"aql":"classic, microtask, DOMContentLoaded:interactive, after modules: fromModule, load:complete","dataset":"sales"}}`
	if got := asJSON(t, res.Apps[0]["queries"]); got != wantQueries {
		t.Errorf("queries:\n got %s\nwant %s", got, wantQueries)
	}
}

// Pages wait for their fonts as they load, to draw a chart again in them.
func TestADefinitionWaitsForFonts(t *testing.T) {
	res := read(t, `<script>
  const app = Anfra.createApp();
  const declare = (name) => app.createQuery(name, { dataset: 'sales', aql: name });
  document.fonts?.ready.then(() => declare('ready'));
  document.fonts.load('1em Inter').then(() => declare('loaded'));
  document.fonts.addEventListener('loadingdone', () => declare('never'));
  declare('after');
</script>`)
	if len(res.Problems) != 0 || len(res.Apps) != 1 {
		t.Fatalf("%d apps, problems: %s", len(res.Apps), asJSON(t, res.Problems))
	}
	want := `{"after":{"aql":"after","dataset":"sales"},"loaded":{"aql":"loaded","dataset":"sales"},"ready":{"aql":"ready","dataset":"sales"}}`
	if got := asJSON(t, res.Apps[0]["queries"]); got != want {
		t.Errorf("queries:\n got %s\nwant %s", got, want)
	}
}

func TestNothingInTheRunReachesTheNetworkOrTheFilesystem(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("Anfra.createApp({ title: 'fetched' });"))
	}))
	defer server.Close()
	secret := filepath.Join(t.TempDir(), "secret.js")
	if err := os.WriteFile(secret, []byte("Anfra.createApp({ title: 'read from disk' });"), 0o600); err != nil {
		t.Fatal(err)
	}

	res := read(t, `<!doctype html>
<script src="`+server.URL+`/script.js"></script>
<script type="module" src="`+server.URL+`/module.js"></script>
<script type="module">import '`+server.URL+`/static.js';</script>
<script>
  const app = Anfra.createApp({ title: 'Isolated' });
  const outcome = (name) => [
    (value) => app.createQuery(name, { dataset: 'sales', aql: 'resolved: ' + typeof value }),
    (error) => app.createQuery(name, { dataset: 'sales', aql: 'rejected' }),
  ];
  fetch('`+server.URL+`/fetch');
  const xhr = new XMLHttpRequest();
  xhr.open('GET', '`+server.URL+`/xhr');
  xhr.send();
  import('`+server.URL+`/dynamic.js').then(...outcome('urlImport'));
  import('`+secret+`').then(...outcome('fileImport'));
  import('qjs:std').then(...outcome('stdImport'));
  app.createQuery('globals', { dataset: 'sales', aql: [typeof std, typeof os, typeof print].join() });
</script>`)

	if n := hits.Load(); n != 0 {
		t.Errorf("the server was reached %d times", n)
	}
	if len(res.Apps) != 1 || res.Apps[0]["title"] != "Isolated" {
		t.Fatalf("apps: %s", asJSON(t, res.Apps))
	}
	want := `{"fileImport":{"aql":"rejected","dataset":"sales"},"globals":{"aql":"function,function,function","dataset":"sales"},"stdImport":{"aql":"rejected","dataset":"sales"},"urlImport":{"aql":"rejected","dataset":"sales"}}`
	if got := asJSON(t, res.Apps[0]["queries"]); got != want {
		t.Errorf("queries:\n got %s\nwant %s", got, want)
	}
}

func TestTheDOMsStandInsPassForStringsWhereAStringIsExpected(t *testing.T) {
	res := read(t, `<script>
  const app = Anfra.createApp({});
  const typed = document.getElementById('search').value.trim().toLowerCase();
  const matched = ['Revenue'].filter((label) => label.toLowerCase().includes(typed) || label.startsWith(typed));
  app.createQuery('q', { dataset: 'sales', aql: 'sales | ' + matched.length + ' ' + typed + ' ' + (typed * 2) });
</script>`)

	if len(res.Problems) != 0 {
		t.Fatalf("problems: %+v", res.Problems)
	}
	if got := asJSON(t, res.Apps[0]["queries"]); got != `{"q":{"aql":"sales | 1  0","dataset":"sales"}}` {
		t.Errorf("queries: %s", got)
	}
}

// The bundle comes from the SDK a host's Data Apps run, so what it speaks is checked, not assumed.
func TestNewReaderRefusesABundleOfAnotherProtocol(t *testing.T) {
	_, err := appdeclaration.NewReader([]byte(`var __anfraDeclaration = { protocol: 2 };`))
	if err == nil || !strings.Contains(err.Error(), "protocol 2") || !strings.Contains(err.Error(), "reads protocol 1") {
		t.Fatalf("a bundle of protocol 2: %v", err)
	}
}

func TestNewReaderRefusesABundleWithoutADeclaration(t *testing.T) {
	for name, bundle := range map[string]string{
		"nothing defined": `var other = 1;`,
		"no protocol":     `var __anfraDeclaration = {};`,
		"not an object":   `var __anfraDeclaration = 1;`,
	} {
		_, err := appdeclaration.NewReader([]byte(bundle))
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	_, err := appdeclaration.NewReader([]byte(`var other = 1;`))
	if err == nil || !strings.Contains(err.Error(), "defines no __anfraDeclaration") {
		t.Errorf("error: %v", err)
	}
}

func TestNewReaderRefusesABundleThatDoesNotRun(t *testing.T) {
	for _, bundle := range []string{`var = ;`, `throw new Error("boom");`} {
		if _, err := appdeclaration.NewReader([]byte(bundle)); err == nil {
			t.Errorf("%q: no error", bundle)
		}
	}
}

// The bundle is built with the SDK's version, so a definition reads the one the host runs.
func TestTheBundleCarriesTheSDKsVersion(t *testing.T) {
	res := read(t, `<script>
const app = Anfra.createApp({});
app.createQuery('v', { dataset: 'sales', aql: String(Anfra.version) });
</script>`)
	pkg, err := os.ReadFile("../../web/sdk/package.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := jsonkit.Unmarshal(pkg, &manifest); err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, res.Apps[0]["queries"]); !strings.Contains(got, `"aql":"`+manifest.Version+`"`) {
		t.Errorf("queries: %s (want version %s)", got, manifest.Version)
	}
}

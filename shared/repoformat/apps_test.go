package repoformat

import (
	"slices"
	"strings"
	"testing"
)

func TestCheckOrigin(t *testing.T) {
	for _, ok := range []string{"https://cdn.acme.com", "https://cdn.acme.com:8443", "https://10.0.0.1"} {
		if err := CheckOrigin(ok); err != nil {
			t.Errorf("CheckOrigin(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{
		"", "cdn.acme.com", "http://cdn.acme.com", "https://cdn.acme.com/", "https://cdn.acme.com/lib",
		"https://cdn.acme.com?x", "https://cdn.acme.com#x", "https://cdn.acme.com:443", "https://*.acme.com",
		"*", "https:", "https://CDN.acme.com", "https://a.com; connect-src *", "https://a.com https://b.com",
		"https://u@a.com", "https://bücher.de", "data:",
	} {
		if err := CheckOrigin(bad); err == nil {
			t.Errorf("CheckOrigin(%q) = nil, want an error", bad)
		}
	}
}

func TestCheckApp(t *testing.T) {
	const app = `<!doctype html>
<html><head>
<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/a@1/a.css">
<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/b@1/b.css" integrity="sha384-x" crossorigin="anonymous">
<link rel="icon" href="favicon.ico">
<script src="https://cdn.jsdelivr.net/npm/echarts@6/echarts.min.js"></script>
<script src="https://cdn.jsdelivr.net/npm/ok@1/ok.js" integrity="sha384-y" crossorigin="anonymous"></script>
<script src="./chart.js"></script>
<style>
  .a { background: url("bg.png") }
  .b { background: url(data:image/png;base64,AA) }
</style>
</head><body>
<img src="/logo.png" srcset="a.png 1x, https://x.com/b.png 2x">
<div style="background-image: url('../shared/c.png')"></div>
<a href="#top">top</a> <img src="data:image/png;base64,AA"> <img src="https://x.com/i.png">
<script>const s = "url(nope.png)"; </script>
</body></html>`
	var got []string
	for _, i := range CheckApp([]byte(app)) {
		got = append(got, i.String())
	}
	want := []string{
		`line 3: the stylesheet https://cdn.jsdelivr.net/npm/a@1/a.css has no integrity hash`,
		`line 5: "favicon.ico" is a file beside the app`,
		`line 6: the script https://cdn.jsdelivr.net/npm/echarts@6/echarts.min.js has no integrity hash`,
		`line 8: "./chart.js" is a file beside the app`,
		`line 10: "bg.png" is a file beside the app`,
		`line 14: "/logo.png" is a file beside the app`,
		`line 14: "a.png" is a file beside the app`,
		`line 15: "../shared/c.png" is a file beside the app`,
	}
	if len(got) != len(want) {
		t.Fatalf("CheckApp: got %d issues, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("issue %d = %q, want it to start %q", i, got[i], want[i])
		}
	}
}

func TestCheckAppClean(t *testing.T) {
	if issues := CheckApp([]byte(`<title>T</title><p>hi`)); len(issues) != 0 {
		t.Errorf("CheckApp = %v, want none", issues)
	}
}

// A Data App's datasets are what its <meta> lists, and nothing that only looks like one.
func TestAppDatasets(t *testing.T) {
	for name, c := range map[string]struct {
		html     string
		want     []string
		unlisted bool
	}{
		"listed": {`<head><meta name="anfra-datasets" content="sales bigquery_cost"></head>`, []string{"bigquery_cost", "sales"}, false},
		"across lines, twice, and self-closed": {
			"<META NAME='Anfra-Datasets' content='\n  sales\n  hr.people\n  sales\n' />", []string{"hr.people", "sales"}, false,
		},
		"in several":    {`<meta name="anfra-datasets" content="sales"><meta name="anfra-datasets" content="hr">`, []string{"hr", "sales"}, false},
		"an empty list": {`<meta name="anfra-datasets" content=" ">`, nil, false},
		"no content":    {`<meta name="anfra-datasets">`, nil, false},
		"no list":       {`<meta name="description" content="sales"><script>app.createQuery('q', { dataset: 'sales' })</script>`, nil, true},
		"in a comment":  {`<!-- <meta name="anfra-datasets" content="sales"> -->`, nil, true},
		"in a script":   {`<script>document.write('<meta name="anfra-datasets" content="sales">')</script>`, nil, true},
		"beside an app declaration": {
			`<meta name="anfra-datasets" content="sales"><script type="application/anfra-app">{ "queries": { "q": { "dataset": "hr", "aql": "x" } } }</script>`,
			[]string{"sales"}, false,
		},
		"beside a broken app declaration": {
			`<meta name="anfra-datasets" content="sales"><script type="application/anfra-app">{ "queries": { "q": { "dataset": "hr" </script>`,
			[]string{"sales"}, false,
		},
		"in an app declaration": {
			`<script type="application/anfra-app">{ "title": "<meta name='anfra-datasets' content='hr'>", "queries": { "q": { "dataset": "hr", "aql": "x" } } }</script>`,
			nil, true,
		},
		"an empty file": {``, nil, true},
	} {
		if got := AppDatasets([]byte(c.html)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if _, listed := AppDatasetList([]byte(c.html)); listed == c.unlisted {
			t.Errorf("%s: listed = %v, want %v", name, listed, !c.unlisted)
		}
	}
}

// Only mixed is a mode to write. Anything else does nothing, which is worth a warning.
func TestAppIsMixed(t *testing.T) {
	for html, want := range map[string]struct {
		mixed bool
		line  int // of the warning, or 0
	}{
		`<meta name="anfra-app-mode" content="mixed">`:                    {true, 0},
		"\n<META NAME='Anfra-App-Mode' CONTENT=' Mixed ' />":              {true, 0},
		"\n<meta name=\"anfra-app-mode\" content=\"strict\">":             {false, 2},
		`<meta name="anfra-app-mode">`:                                    {false, 1},
		`<!-- <meta name="anfra-app-mode" content="mixed"> -->`:           {false, 0},
		`<script>'<meta name="anfra-app-mode" content="mixed">'</script>`: {false, 0},
		`<title>mixed</title>`:                                            {false, 0},
	} {
		mixed, issues := AppIsMixed([]byte(html))
		if mixed != want.mixed || (len(issues) > 0) != (want.line > 0) || len(issues) > 0 && issues[0].Line != want.line {
			t.Errorf("%s: %v, %v, want %+v", html, mixed, issues, want)
		}
	}
}

func TestLoadAppIssue(t *testing.T) {
	const declared = "<script type=\"application/anfra-app\">{}</script>\n"
	const load = "<script>\nconst app = Anfra.loadApp();\n</script>\n"
	for _, c := range []struct {
		name, html string
		line       int
	}{
		{"declared above", declared + load, 0},
		{"declared below", load + declared, 2},
		{"a module runs after the whole page", `<script type="module">Anfra.loadApp()</script>` + declared, 0},
		{"a later script loads it", "<script>// Anfra.loadApp() comes later</script>" + declared + load, 0},
		{"a script that doesn't run", `<script type="text/plain">Anfra.loadApp()</script>` + declared, 0},
		{"no app declaration", load, 2},
		{"no app declaration for a module", `<script type="module">Anfra.loadApp()</script>`, 1},
		{"a misspelled type", strings.Replace(declared, "-app", "_app", 1) + load, 3},
		{"an app built in code", "<script>Anfra.createApp()</script>", 0},
		{"no call", declared, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := 0
			if issue := LoadAppIssue([]byte(c.html)); issue != nil {
				got = issue.Line
			}
			if got != c.line {
				t.Errorf("line %d, want %d", got, c.line)
			}
		})
	}
}

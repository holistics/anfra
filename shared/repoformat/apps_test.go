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

func TestAppTemplate(t *testing.T) {
	for name, c := range map[string]struct {
		html string
		want []string
	}{
		"marked":          {`<head><meta name="anfra-template" content="ecommerce-overview/apps/overview.html"></head>`, []string{"ecommerce-overview/apps/overview.html"}},
		"in another case": {"<META NAME='Anfra-Template' content=' shop/apps/a.html\n' />", []string{"shop/apps/a.html"}},
		"in several": {
			`<meta name="anfra-template" content="b/apps/x.html"><meta name="anfra-template" content="a/apps/x.html"><meta name="anfra-template" content="b/apps/x.html">`,
			[]string{"a/apps/x.html", "b/apps/x.html"},
		},
		"no content":   {`<meta name="anfra-template" content=" ">`, nil},
		"unmarked":     {`<meta name="anfra-datasets" content="sales">`, nil},
		"in a comment": {`<!-- <meta name="anfra-template" content="a/apps/x.html"> -->`, nil},
		"in a script":  {`<script>document.write('<meta name="anfra-template" content="a/apps/x.html">')</script>`, nil},
	} {
		if got := AppTemplate([]byte(c.html)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

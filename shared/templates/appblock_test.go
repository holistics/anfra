package templates

import (
	"bytes"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/repoformat"
)

const app = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Revenue &amp; orders</title>
  <meta name="anfra-datasets" content="sales crm">
  <script type="application/anfra-app">
  { "queries": { "kpis": { "dataset": "sales", "aql": ` + "`" + `select(sum(orders.amount))
      | where(orders.status == 'Hoàn tất')` + "`" + ` } } }
  </script>
</head>
<body><script>Anfra.loadApp()</script></body>
</html>
`

func block() AppBlock {
	return AppBlock{
		Install: "k7f3q9x2",
		Parts:   []string{"apps"},
		Provenance: Provenance{
			Template: "acme/anfra-templates/revenue-overview", Version: "1.2.0", Commit: "3f2a9c1",
			File: "apps/overview.html", Hash: Hash([]byte(app)),
			Mapping: Mapping{
				Datasets: map[string]string{"ecommerce": "sales"},
				Models:   map[string]string{"order_items": "orders"},
				Fields:   map[string]string{"order_items.revenue": "orders.amount", "revenue": "sum(orders.amount)"},
				Values:   map[string]map[string]string{"order_items.status": {"completed": "Hoàn tất"}},
				Listed:   []string{"crm"},
			},
		},
	}
}

func written(t *testing.T, content string, b AppBlock) string {
	t.Helper()
	out, err := WithAppBlock([]byte(content), b)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func read(t *testing.T, content string) AppBlock {
	t.Helper()
	b, issue := ReadAppBlock([]byte(content))
	if issue != nil || b == nil {
		t.Fatalf("read block: %v, %v\n%s", b, issue, content)
	}
	return *b
}

func TestAppBlockReadsBack(t *testing.T) {
	out := written(t, app, block())
	if got := read(t, out); !reflect.DeepEqual(got, block()) {
		t.Errorf("got %+v\nwant %+v", got, block())
	}
	before, after, _ := strings.Cut(app, "<head>")
	if !strings.HasPrefix(out, before+"<head>\n<script type=\"application/anfra-template\">") || !strings.HasSuffix(out, "</script>"+after) {
		t.Errorf("the rest of the file changed:\n%s", out)
	}

	b := block()
	b.Version, b.Mapping = "1.3.0", Mapping{Datasets: map[string]string{"ecommerce": "crm"}}
	replaced := written(t, out, b)
	if got := read(t, replaced); !reflect.DeepEqual(got, b) {
		t.Errorf("replaced: got %+v\nwant %+v", got, b)
	}
	if replaced != written(t, app, b) {
		t.Errorf("replacing changed the rest of the file:\n%s", replaced)
	}
	if strings.Contains(replaced, `"models"`) || strings.Contains(replaced, `"listed"`) {
		t.Errorf("empty sections are written:\n%s", replaced)
	}
	if got, issue := ReadAppBlock([]byte(app)); got != nil || issue != nil {
		t.Errorf("an app with no block: %v, %v", got, issue)
	}
}

func TestWithAppBlockPlacesItInTheHead(t *testing.T) {
	for name, c := range map[string]struct{ before, after string }{
		"head with attributes":     {`<!doctype html><html><head data-x=">">`, `<title>A</title></head>`},
		"a head named in comments": {`<!-- <head> --><!doctype html><!-- <head> --><html><head>`, `</head>`},
		"no head":                  {`<!doctype html><html lang="en">`, `<title>A</title><p>x</p>`},
		"only a doctype":           {"<!doctype html>", "\n<title>A</title>"},
		"a fragment":               {"", `<p>x</p><script>const s = "<head>"</script>`},
		"a byte order mark":        {"\ufeff", `<title>A</title>`},
		"a script above the head":  {`<!doctype html>`, `<script>1</script><head></head>`},
	} {
		out := written(t, c.before+c.after, block())
		middle, ok := strings.CutPrefix(out, c.before+"\n<script ")
		if !ok || !strings.HasSuffix(middle, "</script>"+c.after) {
			t.Errorf("%s:\n%s", name, out)
		}
		if got := read(t, out); got.Install != "k7f3q9x2" {
			t.Errorf("%s: read %+v", name, got)
		}
	}
}

func TestAppBlockHoldsAnyText(t *testing.T) {
	for _, s := range []string{
		`</script><script>alert(1)</script>`, `<!--<script>`, `-->`, `"quoted" 'single'`, `a & b &lt; &amp;`,
		"Đã giao 🚚 \u2028", `back\slash \u003c`, "two\nlines", "`${x}`",
	} {
		b := block()
		b.Mapping = Mapping{
			Datasets: map[string]string{s: s}, Models: map[string]string{s: s}, Fields: map[string]string{s: s},
			Values: map[string]map[string]string{s: {s: s}}, Listed: []string{s},
		}
		out := written(t, app, b)
		if got := read(t, out); !reflect.DeepEqual(got, b) {
			t.Errorf("%q reads back as %+v", s, got.Mapping)
		}

		want, _ := repoformat.ReadAppDeclaration([]byte(app))
		got, issues := repoformat.ReadAppDeclaration([]byte(out))
		if got == nil || !reflect.DeepEqual(got.Queries, want.Queries) {
			t.Errorf("%q: the app declaration reads as %+v, %v", s, got, issues)
		}
		if got := repoformat.AppDatasets([]byte(out)); !slices.Equal(got, []string{"crm", "sales"}) {
			t.Errorf("%q: listed datasets %q", s, got)
		}
		if got := repoformat.AppLabel("apps/a.html", []byte(out)); got != "Revenue & orders" {
			t.Errorf("%q: title %q", s, got)
		}
	}
}

func TestHash(t *testing.T) {
	want := Hash([]byte(app))
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	out := written(t, app, block())
	for name, content := range map[string]string{
		"a block":                    out,
		"CRLF":                       crlf(app),
		"a block, then CRLF":         crlf(out),
		"CRLF, then a block":         written(t, crlf(app), block()),
		"a block with other content": strings.Replace(out, "k7f3q9x2", "other", 1),
	} {
		if got := Hash([]byte(content)); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	for name, content := range map[string]string{
		"an edit":       strings.Replace(out, "Revenue", "Income", 1),
		"a blank line":  strings.Replace(out, "<body>", "\n<body>", 1),
		"another block": strings.Replace(out, "<body>", `<body><script type="application/anfra-template">{}</script>`, 1),
	} {
		if Hash([]byte(content)) == want {
			t.Errorf("%s: the hash is the same", name)
		}
	}
	if got := Hash([]byte("a\r\nb")); got != "sha256:7e18f737311b2dc3b2f269dd78396b0351f14fb66efa879f768cb23181883c78" {
		t.Errorf("the hash of a\\r\\nb is %s, want sha256 of a\\nb", got)
	}
}

func TestReadAppBlockIssues(t *testing.T) {
	const open = `<script type="application/anfra-template">`
	good := `{"install":"a","file":"apps/a.html"}`
	for name, c := range map[string]struct {
		content string
		line    int
	}{
		"not JSON":           {"<head>\n" + open + "\n{ \"install\": \"a\",\n  oops }\n</script>", 4},
		"empty":              {"<head>\n" + open + "</script>", 2},
		"a wrong type":       {open + "\n{ \"install\": \"a\",\n\"mapping\": [] }</script>", 3},
		"a repeated key":     {open + "{\"install\":\"a\",\n\"install\":\"b\"}</script>", 2},
		"no install or file": {"\n" + open + `{}</script>`, 2},
		"a second block":     {open + good + "</script>\n" + open + good + "</script>", 2},
		"never closed":       {"\n\n" + open + good, 1},
		"in an svg":          {"<svg>\n" + open + good + "</script></svg>", 2},
	} {
		b, issue := ReadAppBlock([]byte(c.content))
		if b != nil || issue == nil || issue.Line != c.line {
			t.Errorf("%s: %+v, %v, want an issue on line %d", name, b, issue, c.line)
		}
	}

	b, issue := ReadAppBlock([]byte(`<script TYPE=" Application/Anfra-Template ">{"install":"a","file":"apps/a.html","later":{"x":1},"mapping":{"metrics":{}}}</script>`))
	if issue != nil || b == nil || b.Install != "a" {
		t.Errorf("a block with keys of a newer anfra: %+v, %v", b, issue)
	}
	for _, content := range []string{"<!-- " + open + good + "</script> -->", "<template>" + open + good + "</script></template>", "<script type=\"\u00a0application/anfra-template\">" + good + "</script>"} {
		if b, issue := ReadAppBlock([]byte(content)); b != nil || issue != nil {
			t.Errorf("%s: %+v, %v, want no block", content, b, issue)
		}
	}
}

func TestWithAppBlockRefuses(t *testing.T) {
	for name, edit := range map[string]func(*AppBlock){
		"no install":          func(b *AppBlock) { b.Install = "" },
		"an absolute folder":  func(b *AppBlock) { b.Template = "/home/ana/templates/revenue" },
		"a relative folder":   func(b *AppBlock) { b.Template = "../templates/revenue" },
		"a home folder":       func(b *AppBlock) { b.Template = "~/templates/revenue" },
		"a Windows folder":    func(b *AppBlock) { b.Template = `C:\templates\revenue` },
		"an absolute file":    func(b *AppBlock) { b.File = "/home/ana/templates/apps/overview.html" },
		"no file":             func(b *AppBlock) { b.File = "" },
		"a Windows file":      func(b *AppBlock) { b.File = `C:\Users\ana\apps\overview.html` },
		"a drive's file":      func(b *AppBlock) { b.File = "C:/Users/ana/apps/overview.html" },
		"a home file":         func(b *AppBlock) { b.File = "~/templates/apps/overview.html" },
		"a folder as a part":  func(b *AppBlock) { b.Parts = []string{"apps", "/home/ana/templates/models"} },
		"a path as a version": func(b *AppBlock) { b.Version = "/home/ana/templates" },
		"a path as a commit":  func(b *AppBlock) { b.Commit = `C:\templates` },
		"a path as an ID":     func(b *AppBlock) { b.Install = "/home/ana/templates" },
		"no hash":             func(b *AppBlock) { b.Hash = "" },
		"no template":         func(b *AppBlock) { b.Template, b.Version, b.Commit = "", "", "" },
		"a local version":     func(b *AppBlock) { b.Template, b.Commit = "local:revenue", "" },
		"a local commit":      func(b *AppBlock) { b.Template, b.Version = "local:revenue", "" },
		"a local path":        func(b *AppBlock) { b.Template, b.Version, b.Commit = "local:ana/revenue", "", "" },
		"a local root":        func(b *AppBlock) { b.Template, b.Version, b.Commit = "local:/", "", "" },
		"a local Windows one": func(b *AppBlock) { b.Template, b.Version, b.Commit = `local:C:\revenue`, "", "" },
		"a local with none":   func(b *AppBlock) { b.Template, b.Version, b.Commit = "local:", "", "" },
		"a one-part template": func(b *AppBlock) { b.Template = "revenue" },
		"a templates repo":    func(b *AppBlock) { b.Template = "acme/anfra-templates" },
	} {
		b := block()
		edit(&b)
		if out, err := WithAppBlock([]byte(app), b); err == nil {
			t.Errorf("%s: written\n%s", name, out)
		}
	}
	twice := app + `<script type="application/anfra-template">{}</script><script type="application/anfra-template">{}</script>`
	if _, err := WithAppBlock([]byte(twice), block()); err == nil {
		t.Error("written into an app with two blocks")
	}
	if _, err := WithAppBlock([]byte(app+`<script type="application/anfra-template">`), block()); err == nil {
		t.Error("written into an app whose block is never closed")
	}
}

func TestLocalInstallKeepsOnlyTheFolderName(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)
	for _, dir := range []string{filepath.Join(home, "clients", "my templates"), "clients/my templates", "./clients/my templates/"} {
		b := block()
		b.Version, b.Commit = "", ""
		var err error
		if b.Template, err = LocalTemplate(dir); err != nil {
			t.Fatal(err)
		}
		out := written(t, app, b)
		if got := read(t, out); got.Template != "local:my templates" || !reflect.DeepEqual(got, b) {
			t.Errorf("%s: got %+v", dir, got)
		}
		for _, leak := range []string{"clients", home, `"version"`, `"commit"`} {
			if strings.Contains(out, leak) {
				t.Errorf("%s: %s is written:\n%s", dir, leak, out)
			}
		}
	}
}

func TestInstalledApps(t *testing.T) {
	out := written(t, app, block())
	other := block()
	other.Install = "p4d8"
	files := map[string][]byte{
		"apps/finance/renamed.html": []byte(strings.Replace(out, "Revenue", "Income", 1)),
		"apps/other.html":           []byte(written(t, app, other)),
		"apps/plain.html":           []byte(app),
		"apps/broken.html":          []byte(`<script type="application/anfra-template">{</script>`),
		"docs/overview.html":        []byte(out),
	}
	want := map[InstalledApp][]string{
		{Install: "k7f3q9x2", File: "apps/overview.html"}: {"apps/finance/renamed.html"},
		{Install: "p4d8", File: "apps/overview.html"}:     {"apps/other.html"},
	}
	if got := InstalledApps(files); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	files["apps/a.html"] = bytes.Clone([]byte(out))
	if got := InstalledApps(files)[InstalledApp{Install: "k7f3q9x2", File: "apps/overview.html"}]; !slices.Equal(got, []string{"apps/a.html", "apps/finance/renamed.html"}) {
		t.Errorf("a copy: %v", got)
	}
}

func TestCheckApp(t *testing.T) {
	out := written(t, app, block())
	for name, content := range map[string]string{
		"no block": app, "unedited": out, "with CRLF": strings.ReplaceAll(out, "\n", "\r\n"),
	} {
		if got := CheckApp([]byte(content)); len(got) != 0 {
			t.Errorf("%s: %v, want nothing", name, got)
		}
	}

	got := CheckApp([]byte(strings.Replace(out, `'Hoàn tất'`, `'done'`, 1)))
	if len(got) != 1 || got[0].Line != 4 || !strings.Contains(got[0].Message, `"Hoàn tất"`) {
		t.Errorf("a value the app no longer has: %v", got)
	}
	if got := CheckApp([]byte(`<script type="application/anfra-template">{</script>`)); len(got) != 1 || got[0].Line != 1 {
		t.Errorf("a broken block: %v", got)
	}

	b := block()
	b.Mapping = Mapping{
		Datasets: map[string]string{"a": "gone_dataset"}, Models: map[string]string{"a": "gone_model"},
		Fields: map[string]string{"a": "gone_field"}, Listed: []string{"gone_listed"},
	}
	var all string
	for _, issue := range CheckApp([]byte(written(t, app, b))) {
		all += issue.Message + "\n"
	}
	for _, target := range []string{"gone_dataset", "gone_model", "gone_field", "gone_listed"} {
		if strings.Count(all, target) != 1 {
			t.Errorf("%s isn't reported once:\n%s", target, all)
		}
	}
}

func TestCheckAppFindsEscapedTargets(t *testing.T) {
	const target = `</b> "R&D" é🚚`
	b := block()
	b.Mapping = Mapping{Values: map[string]map[string]string{"dept.name": {"x": target}}}
	for name, body := range map[string]string{
		"JSON": `{"default": "\u003c/b> \"R\u0026D\" \u00e9\ud83d\ude9a"}`,
		"HTML": `<p title="&lt;/b&gt; &quot;R&amp;D&quot; &eacute;🚚">`,
		"both": `<p data-x="{&quot;v&quot;: &quot;\u003c\/b> \&quot;R&amp;D\&quot; é🚚&quot;}">`,
	} {
		if got := CheckApp([]byte(written(t, body, b))); len(got) != 0 {
			t.Errorf("%s: %v, want nothing", name, got)
		}
	}
	if got := CheckApp([]byte(written(t, "<p>R&D</p>", b))); len(got) != 1 {
		t.Errorf("an app without it: %v", got)
	}
}

func TestCheckAppFindsTargetsInQuotedAQL(t *testing.T) {
	for name, tt := range map[string]struct{ target, body string }{
		"JSON":          {`Men's`, `{"aql": "where(orders.dept == 'Men\\'s')"}`},
		"HTML":          {`Men's`, `<p data-x="{&quot;aql&quot;: &quot;where(orders.dept == 'Men\\&#39;s')&quot;}">`},
		"script":        {`Men's`, "<script>const q = `where(orders.dept == 'Men\\\\'s')`</script>"},
		"double quotes": {`5" pipe`, `{"aql": "where(orders.item == \"5\\\" pipe\")"}`},
		"backslash":     {`C\D`, `{"aql": "where(orders.path == 'C\\\\D')"}`},
	} {
		b := block()
		b.Mapping = Mapping{Values: map[string]map[string]string{"dept.name": {"x": tt.target}}}
		if got := CheckApp([]byte(written(t, tt.body, b))); len(got) != 0 {
			t.Errorf("%s: %v, want nothing", name, got)
		}
		if got := CheckApp([]byte(written(t, "<p>Men, 5 pipe, CD</p>", b))); len(got) != 1 {
			t.Errorf("%s, an app without it: %v, want one warning", name, got)
		}
	}
}

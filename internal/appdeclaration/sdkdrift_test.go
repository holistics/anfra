package appdeclaration_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/anfranode/anfranodetest"
)

// What app.extract recognizes of the Data App SDK is anfra-node's copy of the SDK's signatures. These
// tests hold the two together: a fixture app that uses every call extract recognizes runs against
// the SDK as it is built here, and is read by extract, so a signature the SDK changes, or one
// extract keeps, fails the one that moved.

// sdkHasTemplateCalls is whether the SDK has Anfra.aql, aql.join, aql.raw, Anfra.dataset and strict
// mode (#85). It does not yet, so only extract reads that fixture. When #85 lands,
// TestTemplateCallsAreNotInTheSDKYet fails and says to set this: from then the SDK runs the fixture too.
const sdkHasTemplateCalls = false

func fixture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "sdk", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestEveryCallExtractRecognizesRunsAgainstTheSDK(t *testing.T) {
	res, err := reader(t).Read(context.Background(), []byte(fixture(t, "sdk-calls.html")), sales)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 0 {
		t.Fatalf("the SDK refuses a call extract recognizes: %+v", res.Problems)
	}
	app := res.Apps[0]
	for key, want := range map[string]int{"queries": 2, "filters": 2, "dateDrills": 2, "mappings": 2} {
		got := 0
		switch v := app[key].(type) {
		case map[string]any:
			got = len(v)
		case []any:
			got = len(v)
		}
		if got != want {
			t.Errorf("the app declares %d %s, want %d: %+v", got, key, want, app[key])
		}
	}
}

func TestEveryCallExtractRecognizesIsRead(t *testing.T) {
	html := fixture(t, "sdk-calls.html")
	res, err := anfranodetest.Start(t).AppExtract(context.Background(), html)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 0 {
		t.Errorf("problems: %+v", res.Problems)
	}

	type call struct {
		method anfranode.SDKMethod
		name   string
		args   []string
	}
	want := []call{
		{anfranode.MethodCreateQuery, "revenue", []string{"dataset=sales", "aql=orders | select(orders.amount)"}},
		{anfranode.MethodCreateQuery, "detail", []string{"dataset=sales", "aql=orders | select(orders.status)"}},
		{anfranode.MethodCreateFilter, "status", []string{"field=orders.status", "dataset=sales"}},
		{anfranode.MethodCreateFilter, "typed", nil},
		{anfranode.MethodCreateDateDrill, "grain", nil},
		{anfranode.MethodCreateDateDrill, "bare", nil},
		{anfranode.MethodMapControl, "", []string{"field=orders.status"}},
		{anfranode.MethodMapCrossFilter, "", nil},
	}
	var got []call
	for _, c := range res.Calls {
		g := call{method: c.Method}
		if c.Name != nil {
			g.name = *c.Name
		}
		for _, a := range c.Args {
			if a.Span.Of(html) != a.Value {
				t.Errorf("%s: span reads %q, value is %q", c.Method, a.Span.Of(html), a.Value)
			}
			g.args = append(g.args, string(a.Arg)+"="+a.Value)
		}
		got = append(got, g)
	}
	if !slices.EqualFunc(got, want, func(a, b call) bool {
		return a.method == b.method && a.name == b.name && slices.Equal(a.args, b.args)
	}) {
		t.Errorf("calls:\n got  %+v\n want %+v", got, want)
	}
}

// The calls #85 adds to the SDK, read by extract: every reference, and no problem beyond the one a
// strict app has for each createQuery and createFilter it builds from handles and fragments.
func TestTemplateCallsAreRead(t *testing.T) {
	html := fixture(t, "sdk-template-calls.html")
	res, err := anfranodetest.Start(t).AppExtract(context.Background(), html)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Strict {
		t.Error("createApp({ strict: true }) is not read as strict")
	}
	var handles []string
	for _, d := range res.Datasets {
		handles = append(handles, d.Span.Of(html))
	}
	if !slices.Equal(handles, []string{"sales"}) {
		t.Errorf("dataset handles = %v", handles)
	}
	var texts []string
	for _, f := range res.Fragments {
		texts = append(texts, f.Span.Of(html))
	}
	wantTexts := []string{
		"sum(orders.amount)",
		"count(orders.id)",
		"orders.status == ${'completed'}",
		"orders.amount > ${Anfra.aql.raw('100')}",
		"orders | select(${columns})",
		"orders.status",
	}
	if !slices.Equal(texts, wantTexts) {
		t.Errorf("fragments = %q, want %q", texts, wantTexts)
	}
	if len(res.Raws) != 1 || res.Raws[0].Span.Of(html) != "Anfra.aql.raw('100')" {
		t.Errorf("raws = %+v", res.Raws)
	}
	if len(res.Calls) != 2 {
		t.Errorf("calls = %+v", res.Calls)
	}
	for _, p := range res.Problems {
		if p.Code != anfranode.ProblemDynamicArgument {
			t.Errorf("problem %+v", p)
		}
	}
}

// The SDK has none of the template calls until #85. This holds that fact, so that #85 can't land
// without the fixture starting to run against it.
func TestTemplateCallsAreNotInTheSDKYet(t *testing.T) {
	res, err := reader(t).Read(context.Background(), []byte(fixture(t, "sdk-template-calls.html")), sales)
	if err != nil {
		t.Fatal(err)
	}
	if sdkHasTemplateCalls {
		if len(res.Problems) != 0 {
			t.Errorf("the SDK refuses a call a strict template writes: %+v", res.Problems)
		}
		return
	}
	if len(res.Problems) == 0 {
		t.Fatal("the SDK now runs the template calls (#85): set sdkHasTemplateCalls to true, so this fixture is checked against it")
	}
}

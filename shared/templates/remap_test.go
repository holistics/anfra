package templates_test

import (
	"context"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

func TestRemapMergesTheNewMappingOverTheUsersEdits(t *testing.T) {
	m := mapper(t, salesRepo())
	base, err := applyOverview(t, m, overviewMapping)
	if err != nil {
		t.Fatal(err)
	}
	remapping := overviewMapping
	remapping.Fields = map[string]string{}
	for k, v := range overviewMapping.Fields {
		remapping.Fields[k] = v
	}
	remapping.Fields["revenue"] = "gross_revenue"
	r := salesRepo()
	r.fields["sales"]["gross_revenue"] = templates.Field{Kind: templates.Metric, Type: "number"}
	theirs, err := applyOverview(t, mapper(t, r), remapping)
	if err != nil {
		t.Fatal(err)
	}
	app := target.Folder + "/overview.html"
	installed := string(base.Files[app])

	edited := strings.Replace(installed, "<h1>Overview</h1>", "<h1>Our overview</h1>", 1)
	merged, err := templates.Remap(context.Background(), base, theirs, map[string][]byte{app: []byte(edited)})
	if err != nil {
		t.Fatal(err)
	}
	got := string(merged.Files[app])
	if len(merged.Conflicts) != 0 || !strings.Contains(got, "<h1>Our overview</h1>") || !strings.Contains(got, "aql`gross_revenue`") {
		t.Errorf("a re-map over a separate edit gives conflicts %v and:\n%s", merged.Conflicts, got)
	}

	edited = strings.Replace(installed, "aql`net_revenue`", "aql`net_revenue * 2`", 1)
	merged, err = templates.Remap(context.Background(), base, theirs, map[string][]byte{app: []byte(edited)})
	if err != nil {
		t.Fatal(err)
	}
	got = string(merged.Files[app])
	if len(merged.Conflicts) != 1 || merged.Conflicts[0] != app || !strings.Contains(got, "<<<<<<< yours") ||
		!strings.Contains(got, "aql`net_revenue * 2`") || !strings.Contains(got, "aql`gross_revenue`") {
		t.Errorf("a re-map over an edit of the same line gives conflicts %v and:\n%s", merged.Conflicts, got)
	}
}

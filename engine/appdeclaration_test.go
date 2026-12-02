package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/sdkscript/sdkscripttest"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/jsonkit"
)

// Unlike engine_test.go, this test is inside the package: it stands in for anfra-node, whose client
// only internal/ can build without a running sidecar.
// The reader runs the definition against the datasets the show op answers for the repo.
func TestAppDeclarationReaderReadsAgainstShow(t *testing.T) {
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = jsonkit.MarshalWrite(w, map[string]any{"jsonrpc": "2.0", "id": 1, "result": anfranode.ShowResult{
			Object: anfranode.ShowObject{Repo: &anfranode.ShowRepo{Kind: "repo", Datasets: []anfranode.ShowDataset{{
				Kind: "dataset", Fqn: "sales", Name: "sales", Models: []anfranode.ShowModel{{
					Fqn: "orders", Name: "orders", Fields: []anfranode.ShowField{
						{Fqn: "orders.amount", Name: "amount", Role: "dimension", Type: "number"},
					},
				}},
			}}}},
		}})
	}))
	t.Cleanup(node.Close)
	inv := Invocation{
		Repo: OpenRepo(t.TempDir()), AllowLocalRepo: true, DataPerms: Ungoverned(), DataSources: datasource.Set{},
		Clients: Clients{Node: anfranode.NewClientHTTP(node.URL)},
	}

	reader, err := NewAppDeclarationReader(sdkscripttest.Load(t, sdkscripttest.Declaration))
	if err != nil {
		t.Fatal(err)
	}
	got, err := reader.Read(context.Background(), inv, []byte(`<script>
const app = Anfra.createApp({});
app.createQuery('total', { dataset: 'sales', aql: 'orders | select(orders.amount)' });
</script>`))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Complete() || len(got.Apps) != 1 {
		t.Fatalf("declaration: %+v", got)
	}
	if queries, _ := got.Apps[0]["queries"].(map[string]any); queries["total"] == nil {
		t.Fatalf("queries: %+v", got.Apps[0]["queries"])
	}
}

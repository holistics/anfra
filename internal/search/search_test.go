package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/jsonkit"
)

func TestRunPassesQueryToRPC(t *testing.T) {
	var captured anfranode.CatalogSearchRequest
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rpc" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		var req struct {
			Method string                         `json:"method"`
			Params anfranode.CatalogSearchRequest `json:"params"`
		}
		if err := jsonkit.UnmarshalRead(r.Body, &req); err != nil {
			t.Fatalf("decode rpc request: %v", err)
		}
		if req.Method != "catalog.search" {
			t.Fatalf("method = %q, want catalog.search", req.Method)
		}
		captured = req.Params
		_ = jsonkit.MarshalWrite(w, map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"result": map[string]any{
				"query": "type:aml.model orders",
				"total": 1,
				"entities": []any{
					map[string]any{"entity_id": "aml.model:orders"},
				},
			},
		})
	}))
	defer node.Close()

	repoDir := t.TempDir()
	r := repo.Local{
		Dir:       repoDir,
		ID:        "repo-123",
		DataDir:   filepath.Join(t.TempDir(), "repos", "repo-123"),
		ConfigDir: filepath.Join(repoDir, ".anfra"),
	}.Repo()
	res, err := Run(context.Background(),
		anfranode.NewClientHTTP(node.URL),
		canalquery.NewClient("http://127.0.0.1:9000/", false),
		r,
		Request{Query: "type:aml.model orders", Limit: 20, Offset: 40},
	)
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	if captured.Query != "type:aml.model orders" {
		t.Fatalf("query = %q, want type:aml.model orders", captured.Query)
	}
	if captured.Limit != 20 || captured.Offset != 40 {
		t.Fatalf("limit, offset = %d, %d, want 20, 40", captured.Limit, captured.Offset)
	}
	want := anfranode.CatalogContext{
		RepoRef:           anfranode.RepoRef{RepoID: "repo-123", RepoPath: repoDir, Files: []string{}},
		CanalQueryBaseURL: "http://127.0.0.1:9000",
	}
	if !reflect.DeepEqual(captured.Context, want) {
		t.Fatalf("context = %+v, want %+v", captured.Context, want)
	}
	entities, _ := res["entities"].([]any)
	if len(entities) != 1 {
		t.Fatalf("entities length = %d, want 1", len(entities))
	}
}

func TestRunRequiresQuery(t *testing.T) {
	_, err := Run(context.Background(),
		anfranode.NewClientHTTP("http://127.0.0.1:9001"),
		canalquery.NewClient("http://127.0.0.1:9000/", false),
		repo.Repo{},
		Request{Query: " "},
	)
	if err == nil || !strings.Contains(err.Error(), "search query is required") {
		t.Fatalf("error = %v, want clear missing query error", err)
	}
}

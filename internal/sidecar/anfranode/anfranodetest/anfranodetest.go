// Package anfranodetest starts a real anfra-node for tests of the calls the pinned release may
// not have yet.
package anfranodetest

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// methodNotFound is the JSON-RPC code of a call the server does not have.
const methodNotFound = -32601

// The template calls the tests make, probed once per test binary: an empty app and an empty query
// are valid input, so only a sidecar without the call fails them.
var (
	probeOnce sync.Once
	probeMiss string
)

func probe(ctx context.Context, c *anfranode.Client) {
	probeOnce.Do(func() {
		calls := []struct {
			method string
			run    func() error
		}{
			{"app.extract", func() error { _, err := c.AppExtract(ctx, ""); return err }},
			{"aql.references", func() error {
				_, err := c.AQLReferences(ctx, anfranode.AQLQueryRequest{AQL: "1"})
				return err
			}},
		}
		for _, call := range calls {
			var rpc *anfranode.RPCError
			if err := call.run(); errors.As(err, &rpc) && rpc.Code == methodNotFound {
				probeMiss = call.method
				return
			}
		}
	})
}

// Start is a client of the anfra-node that ANFRA_NODE_BIN names, which the test stops when it ends.
// The test is skipped when the variable is not set, and when the binary answers method-not-found
// for a template call (app.extract, aql.references): manifest.yml pins a release that may not have
// them yet, and bumping the pin to one that does removes the skip. Any other error from the probe
// is left for the test's own calls to report.
func Start(t testing.TB) *anfranode.Client {
	t.Helper()
	if os.Getenv("ANFRA_NODE_BIN") == "" {
		t.Skip("set ANFRA_NODE_BIN to an anfra-node that has the calls this test makes")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	node := anfranode.New(sidecar.Config{RepoID: "anfranodetest"})
	if err := node.Start(ctx); err != nil {
		t.Fatalf("start anfra-node: %v", err)
	}
	t.Cleanup(func() { node.Close(context.WithoutCancel(ctx)) })
	c := node.Client()
	probe(ctx, c)
	if probeMiss != "" {
		t.Skipf("the pinned anfra-node lacks the template calls (%s: method not found): bump the pin in manifest.yml to a release that has them and this skip goes away", probeMiss)
	}
	return c
}

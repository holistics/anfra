// Package anfranodetest starts a real anfra-node for tests of the calls the pinned release may
// not have yet.
package anfranodetest

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// Start is a client of the anfra-node that ANFRA_NODE_BIN names, which the test stops when it ends.
// The test is skipped when the variable is not set. The binary must have the calls the test makes:
// manifest.yml pins a release, which may not, so a test of a newer call points it at a build of
// anfra-node's branch.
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
	return node.Client()
}

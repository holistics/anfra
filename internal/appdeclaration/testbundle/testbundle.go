// Package testbundle loads the SDK's declaration bundle for tests, from the SDK's build.
package testbundle

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Load is web/sdk/dist/declaration.js, which the SDK's build writes. It fails the test, rather
// than skipping it, when the build hasn't run.
func Load(t testing.TB) []byte {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(file), "..", "..", "..", "web", "sdk", "dist", "declaration.js")
	bundle, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the SDK's declaration bundle is missing (%v): run pnpm build:sdk, or make test, which builds it", err)
	}
	return bundle
}

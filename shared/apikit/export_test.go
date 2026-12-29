package apikit

import (
	"context"
	"time"
)

// SetPingEvery shortens the ping interval for a test, and restores it after.
func SetPingEvery(d time.Duration) (restore func()) {
	old := pingEvery
	pingEvery = d
	return func() { pingEvery = old }
}

// CallArgsContext is the context a tool call whose arguments are raw runs its
// op in, as m's call args name it.
func CallArgsContext[Call any](m MCP[Call], ctx context.Context, raw []byte) (context.Context, error) {
	_, ctx, err := m.takeCallArgs(ctx, raw, m.CallArgs)
	return ctx, err
}

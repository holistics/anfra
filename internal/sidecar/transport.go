package sidecar

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
)

// Transport is a new HTTP transport to the sidecar. Its requests wait while the
// sidecar is being restarted, unless their context is WithoutWait. One that the
// sidecar was running when it exited fails, and is never sent again: Unreachable
// and Exited tell it from one that was never sent.
func (s *ProcessSupervisor) Transport() http.RoundTripper {
	return &transport{http: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return s.dial(ctx) },
	}}
}

// transport says of a request that failed whether its process's exit is why
// (exitError).
type transport struct{ http *http.Transport }

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	var proc *Process // that the request goes to; nil until it has a connection
	// Called again if http.Transport moves the request to another connection. It
	// does that to a POST, as every request but a health check is, only while
	// nothing of it was sent.
	traced := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if conn, ok := info.Conn.(*processConn); ok {
				proc = conn.proc
			}
		},
	})
	resp, err := t.http.RoundTrip(req.WithContext(traced))
	if err != nil {
		return nil, requestFailure(ctx, proc, err)
	}
	resp.Body = &trackedBody{ReadCloser: resp.Body, ctx: ctx, proc: proc}
	return resp, nil
}

// trackedBody is the body of a response from proc, which runs the request until
// the body ends.
type trackedBody struct {
	io.ReadCloser
	ctx  context.Context //nolint:containedctx // its request's, as http.Request holds it
	proc *Process
}

func (b *trackedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && err != io.EOF { //nolint:errorlint // a Reader answers io.EOF itself
		err = requestFailure(b.ctx, b.proc, err)
	}
	return n, err
}

// processConn is a connection to one process of a sidecar.
type processConn struct {
	net.Conn
	proc *Process
}

// requestFailure is err, which a request to proc failed with, as an exitError if
// proc exited. The connection breaks before the exit is known, so it waits for
// the exit. proc is nil for a request that never got a connection.
func requestFailure(ctx context.Context, proc *Process, err error) error {
	if proc == nil || !proc.waitForExit(ctx) {
		return err
	}
	return &exitError{status: proc.ExitStatus(), code: proc.ExitCode(), err: err}
}

// exitError is a request's failure because the sidecar exited while running it,
// or just as anfra was sending it.
type exitError struct {
	status string // Process.ExitStatus, for the log
	code   int    // Process.ExitCode
	err    error  // what the connection failed with
}

func (e *exitError) Error() string { return "the sidecar exited (" + e.status + "): " + e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

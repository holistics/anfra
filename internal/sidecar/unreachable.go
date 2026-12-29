package sidecar

import (
	"context"
	"errors"

	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/shared/apperr"
)

// Unreachable classifies a request's failure to get a response: as
// sidecar_exited when the sidecar exited while running it (Exited), otherwise as
// sidecar_unavailable. A caller that gave up first is not an outage: its
// cancellation or deadline is returned as it is, for the host to treat as its
// own.
func Unreachable(ctx context.Context, sidecar string, err error) error {
	if ctx.Err() != nil {
		return err
	}
	if exited, ok := Exited(ctx, sidecar, err); ok {
		return exited
	}
	return apperr.Encapsulate(err, errcode.SidecarUnavailable, sidecar+" is not responding.")
}

// Exited is err as sidecar_exited, when it is a request's failure because the
// sidecar exited while running it. Only a sidecar that anfra spawned is known to
// have exited (ProcessSupervisor.Transport). ok is false for any other failure,
// and when the caller gave up first.
func Exited(ctx context.Context, sidecar string, err error) (exited error, ok bool) {
	e, ok := errors.AsType[*exitError](err)
	if !ok || ctx.Err() != nil {
		return nil, false
	}
	return apperr.EncapsulateWith(err, errcode.SidecarExited, sidecar+" exited unexpectedly while running this request.",
		errcode.SidecarExit{Sidecar: sidecar, ExitCode: e.code}), true
}

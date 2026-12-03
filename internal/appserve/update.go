package appserve

import (
	"context"
	"fmt"
	"net/http"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/update"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/httpkit"
	"github.com/holistics/anfra/shared/jsonkit"
)

// Updater runs an update of anfra from the page. It isn't an op: replacing the binary acts on the
// machine, which no door a server serves may do for its callers; only anfra serve's own page asks.
type Updater interface {
	// Blocked says why this server can't update itself, or "" when it can.
	Blocked() string
	// Update installs version, telling its progress, and leaves the binary as it was when it fails.
	Update(ctx context.Context, version string, progress UpdateProgress) error
	// Restart has the server start again on the binary now installed, once this answer is sent.
	Restart()
}

// UpdateProgress is told how an update goes: its download as it arrives, then the check that the
// new binary starts.
type UpdateProgress struct {
	Downloading func(read, total int64)
	Checking    func()
}

// UpdateEvent is a step of an update, as the page is told it.
type UpdateEvent struct {
	Phase UpdatePhase `json:"phase"`
	// Progress is the download's share arrived, 0 to 1, while downloading; none when its size is
	// unknown.
	Progress *float64         `json:"progress,omitempty"`
	Error    *apperr.Response `json:"error,omitempty"`
}

// UpdatePhase is where an update stands.
type UpdatePhase string

const (
	UpdateStarting    UpdatePhase = "starting"
	UpdateDownloading UpdatePhase = "downloading"
	// UpdateChecking is the new binary, in place, being run to see that it starts.
	UpdateChecking UpdatePhase = "checking"
	// UpdateRestarting is the last event: the server restarts on the new binary as the stream ends.
	UpdateRestarting UpdatePhase = "restarting"
	UpdateFailed     UpdatePhase = "failed"
)

// updateBodyLimit bounds an update's request: one version.
const updateBodyLimit = 1 << 10

func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Version string `json:"version"`
	}
	if err := jsonkit.UnmarshalRead(http.MaxBytesReader(w, r.Body, updateBodyLimit), &body); err != nil {
		httpkit.WriteError(w, r, apperr.Encapsulate(err, apperr.InvalidRequest, `Send the version to update to as JSON, such as {"version": "0.24.0"}.`))
		return
	}
	if !update.IsReleaseVersion(body.Version) {
		httpkit.WriteError(w, r, apperr.New(apperr.InvalidRequest, fmt.Sprintf("%q is not a release's version, such as 0.24.0.", body.Version)))
		return
	}
	if why := s.opts.Updater.Blocked(); why != "" {
		httpkit.WriteError(w, r, clierr.Precondition("%s", why))
		return
	}
	if !s.updating.TryLock() {
		httpkit.WriteError(w, r, clierr.Precondition("anfra is already updating, from another page."))
		return
	}
	defer s.updating.Unlock()

	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	send := func(e UpdateEvent) {
		data, _ := jsonkit.Marshal(e)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
		_ = rc.Flush()
	}
	send(UpdateEvent{Phase: UpdateStarting})
	err := s.opts.Updater.Update(r.Context(), body.Version, UpdateProgress{
		Downloading: func(read, total int64) {
			e := UpdateEvent{Phase: UpdateDownloading}
			if total > 0 {
				p := float64(read) / float64(total)
				e.Progress = &p
			}
			send(e)
		},
		Checking: func() { send(UpdateEvent{Phase: UpdateChecking}) },
	})
	if err != nil {
		// The reader left, which stopped the download: no one to tell, and nothing failed.
		if r.Context().Err() != nil {
			httpkit.Canceled(r.Context())
			return
		}
		answer := httpkit.RenderError(r, err)
		send(UpdateEvent{Phase: UpdateFailed, Error: &answer})
		return
	}
	send(UpdateEvent{Phase: UpdateRestarting})
	s.opts.Updater.Restart()
}

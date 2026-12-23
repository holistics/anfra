package usagestats

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/usagestats"
)

// What one run sends at most.
const (
	batchEvents = 500
	batchBytes  = 256 << 10
	runBatches  = 10
)

const (
	// retryAfter is how long after a run that failed the next may start.
	retryAfter = time.Hour
	// retryAfterMost is the longest wait the endpoint can ask for.
	retryAfterMost = 24 * time.Hour
	// postTimeout is above the endpoint's own, 20 seconds, which includes
	// waiting for its database.
	postTimeout = 30 * time.Second
)

// ReadyToSend reports whether a sender has something to do now. It makes no
// network call. While events are printed instead (ANFRA_USAGE_STATS_LOG),
// nothing is sent.
func (s *Store) ReadyToSend() bool {
	if m, _ := s.Mode(); m != On || !s.Available() || envflag.On(envflag.UsageStatsLog) {
		return false
	}
	st := s.state()
	return st.StoppedVersion != meta.Version && !s.now().Before(st.NextTry) && len(s.readyFiles()) > 0
}

// batch is what one request sends, and where its events are.
type batch struct {
	body    []byte
	seq     int64
	dropped int64
	events  int
	lines   map[string]map[string]bool // by spool file
}

// Send sends the events that are ready, a batch at a time, until none is left
// or the endpoint doesn't take one. Nothing is tried twice in a run.
func (s *Store) Send(ctx context.Context) {
	if !s.ReadyToSend() {
		return
	}
	id := s.InstallID()
	if id == "" {
		return
	}
	// Set first, so commands that end meanwhile start no other sender, and one
	// that crashes is followed by another in an hour.
	s.updateState(func(st *state) { st.NextTry = s.now().Add(retryAfter).UTC() })
	refused := false
	for range runBatches {
		if m, _ := s.Mode(); m != On || s.InstallID() != id {
			return
		}
		b, ok, err := s.nextBatch(id)
		if err != nil {
			s.failed(fmt.Sprintf("couldn't read the recorded events: %v", err), retryAfter)
			return
		}
		if !ok {
			break
		}
		resp := s.post(ctx, b.body)
		// The user may have turned it off, or reset the ID, while the request was
		// on its way: then nothing is written, to bring back nothing they cleared.
		m, _ := s.Mode()
		if m == Off || s.InstallID() != id {
			return
		}
		next, wasRefused := s.settle(b, resp)
		refused = refused || wasRefused
		if !next || m != On {
			return
		}
	}
	s.updateState(func(st *state) {
		st.NextTry = time.Time{}
		if !refused {
			st.LastError = nil
		}
	})
}

// nextBatch is the oldest events that are ready, as many as a batch takes;
// false when there are none. A line cut short by a crash is dropped, and
// counted.
func (s *Store) nextBatch(id string) (batch, bool, error) {
	st := s.state()
	b := batch{seq: st.BatchSeq + 1, lines: map[string]map[string]bool{}}
	var events []jsontext.Value
	size := 512 // the batch's own fields
	files := s.readyFiles()
fill:
	for _, f := range files {
		cut := map[string]bool{}
		take := map[string]bool{}
		full := false
		for _, l := range readLines(f.path) {
			if !jsonkit.Valid([]byte(l)) {
				cut[l] = true
				continue
			}
			if full || take[l] {
				continue
			}
			if len(events) == batchEvents || size+len(l)+1 > batchBytes {
				full = true
				continue
			}
			take[l] = true
			events = append(events, jsontext.Value(l))
			size += len(l) + 1
		}
		if len(cut) > 0 {
			if err := removeLines(f.path, cut); err != nil {
				return batch{}, false, err
			}
			s.countDropped(f.time, len(cut))
		}
		if len(take) > 0 {
			b.lines[f.path] = take
		}
		if full {
			break fill
		}
	}
	if len(events) == 0 {
		return batch{}, false, nil
	}
	b.events, b.dropped = len(events), s.state().Dropped
	body, err := jsonkit.Marshal(usagestats.Batch{InstallID: id, BatchSeq: b.seq, DroppedSinceLast: b.dropped, Events: events})
	b.body = body
	return b, err == nil, err
}

// answer is the endpoint's: its status, or why there's none.
type answer struct {
	status     int
	retryAfter time.Duration // 0 when it gave none
	err        error
}

// settle does what the endpoint's answer to b says, and reports whether the run
// goes on, and whether the batch was refused for good.
func (s *Store) settle(b batch, a answer) (next, refused bool) {
	switch a.status {
	case http.StatusOK:
		if err := s.remove(b); err != nil {
			s.failed(fmt.Sprintf("couldn't remove events that were sent: %v", err), retryAfter)
			return false, false
		}
		s.keepSent(b)
		s.updateState(func(st *state) {
			st.BatchSeq = b.seq
			// Less what the batch reported, not zero: a command may have dropped
			// more meanwhile.
			st.Dropped = max(0, st.Dropped-b.dropped)
		})
		return true, false
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
		if err := s.remove(b); err != nil {
			s.failed(fmt.Sprintf("couldn't remove events that were refused: %v", err), retryAfter)
			return false, true
		}
		s.updateState(func(st *state) {
			st.Dropped += int64(b.events)
			st.LastError = s.failure(fmt.Sprintf("the server refused a batch (%d), so its %d events were dropped", a.status, b.events))
		})
		return true, true
	case http.StatusTooManyRequests:
		wait := retryAfter
		if a.retryAfter > 0 {
			wait = min(a.retryAfter, retryAfterMost)
		}
		s.failed("the server is taking no more events for now (429)", wait)
	case http.StatusGone:
		_ = os.RemoveAll(s.spoolDir())
		s.updateState(func(st *state) {
			st.StoppedVersion = meta.Version
			st.LastError = s.failure("the server no longer takes usage stats from this version of anfra (410)")
		})
	case 0:
		s.failed(fmt.Sprintf("couldn't reach the server: %v", a.err), retryAfter)
	default:
		s.failed(fmt.Sprintf("the server answered %d", a.status), retryAfter)
	}
	return false, false
}

func (s *Store) remove(b batch) error {
	for path, lines := range b.lines {
		if err := removeLines(path, lines); err != nil {
			return err
		}
	}
	return nil
}

// keepSent keeps a copy of a batch that was sent, for the user to read.
func (s *Store) keepSent(b batch) {
	s.trimSent(int64(len(b.body)))
	name := fmt.Sprintf("%s-%d.json", s.now().UTC().Format(sentForm), b.seq)
	_ = replaceFile(filepath.Join(s.sentDir(), name), append(b.body, '\n'))
}

// failed keeps why sending failed, for whoever asks, and when to try again.
func (s *Store) failed(msg string, wait time.Duration) {
	s.updateState(func(st *state) {
		st.LastError, st.NextTry = s.failure(msg), s.now().Add(wait).UTC()
	})
}

func (s *Store) failure(msg string) *Failure { return &Failure{Time: s.now().UTC(), Message: msg} }

func (s *Store) post(ctx context.Context, body []byte) answer {
	ctx, cancel := context.WithTimeout(ctx, postTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return answer{err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "anfra/"+meta.Version)
	// The default transport takes a company's proxy from the standard variables.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return answer{err: unwrapURL(err)}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return answer{status: resp.StatusCode, retryAfter: s.retryAfterOf(resp.Header.Get("Retry-After"))}
}

// unwrapURL is err without the request it names.
func unwrapURL(err error) error {
	if inner := errors.Unwrap(err); inner != nil {
		return inner
	}
	return err
}

// retryAfterOf reads a Retry-After header, in seconds or as a date.
func (s *Store) retryAfterOf(v string) time.Duration {
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(min(n, int(retryAfterMost/time.Second))) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return t.Sub(s.now())
	}
	return 0
}

// Status is where usage stats stand, for the user.
type Status struct {
	Mode   Mode
	Source Source
	// Waiting is how many events wait to be sent when the mode is on, and how many
	// are recorded here otherwise.
	Waiting   int
	LastError *Failure
	Stopped   bool
}

// Status is where usage stats stand now.
func (s *Store) Status() Status {
	m, by := s.Mode()
	waiting := 0
	for _, f := range timedFiles(s.spoolDir(), hourForm) {
		if m != On || s.sends(f.time) {
			waiting += len(readLines(f.path))
		}
	}
	return Status{Mode: m, Source: by, Waiting: waiting, LastError: s.state().LastError, Stopped: s.stopped()}
}

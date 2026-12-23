package usagestats

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/usagestats"
)

// clock is a time a test moves.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// testStore is a released anfra's store in a folder of its own, at half past
// eight, with nothing in the environment that decides the mode.
func testStore(t *testing.T) (*Store, *clock) {
	t.Helper()
	for _, name := range []string{"CI", "DO_NOT_TRACK", envflag.NoUsageStats, envflag.UsageStatsLog} {
		t.Setenv(name, "")
	}
	version, file := meta.Version, machineFile
	t.Cleanup(func() { meta.Version, machineFile = version, file })
	meta.Version, machineFile = "0.27.0", filepath.Join(t.TempDir(), "usage-stats")
	c := &clock{time.Date(2026, 12, 21, 8, 30, 0, 0, time.UTC)}
	return &Store{dir: filepath.Join(t.TempDir(), "usage"), endpoint: "http://127.0.0.1:0", now: c.now}, c
}

func record(t *testing.T, s *Store) {
	t.Helper()
	e, err := usagestats.New(usagestats.CommandRan, s.now(), ProcessEnvironment(),
		usagestats.CommandRanFields{Command: "query", Door: "cli", Outcome: "ok"})
	if err != nil {
		t.Fatal(err)
	}
	s.Record(e)
}

// server answers each post with the next of answers, the last one again after
// them, and keeps the batches it was sent.
type server struct {
	mu      sync.Mutex
	batches []usagestats.Batch
	headers []http.Header
	onPost  func()
}

func (srv *server) start(t *testing.T, s *Store, answers ...func(http.ResponseWriter)) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var b usagestats.Batch
		if err := jsonkit.Unmarshal(body, &b); err != nil {
			t.Errorf("batch: %v", err)
		}
		srv.mu.Lock()
		srv.batches, srv.headers = append(srv.batches, b), append(srv.headers, r.Header)
		n := len(srv.batches)
		srv.mu.Unlock()
		if srv.onPost != nil {
			srv.onPost()
		}
		answers[min(n, len(answers))-1](w)
	}))
	t.Cleanup(ts.Close)
	s.endpoint = ts.URL
}

func status(code int, headers ...string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		for i := 0; i+1 < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(code)
	}
}

// ready is a store turned on, with n events of an hour that has ended.
func ready(t *testing.T, n int) (*Store, *clock) {
	t.Helper()
	s, c := testStore(t)
	if err := s.Choose(On); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Hour)
	for range n {
		record(t, s)
	}
	c.t = c.t.Add(time.Hour)
	return s, c
}

func TestMode(t *testing.T) {
	s, _ := testStore(t)
	want := func(m Mode, by Source) {
		t.Helper()
		if gotM, gotBy := s.Mode(); gotM != m || gotBy != by {
			t.Errorf("mode = %s by %s, want %s by %s", gotM, gotBy, m, by)
		}
	}
	want(On, SourceDefault)
	meta.Version = "0.27.0+abc1234"
	want(Off, SourceBuild)
	t.Setenv("CI", "true")
	want(Off, SourceCI)
	if err := s.Choose(On); err != nil {
		t.Fatal(err)
	}
	want(On, SourceChoice)
	t.Setenv("DO_NOT_TRACK", "1")
	want(Off, SourceDoNotTrack)
	t.Setenv(envflag.NoUsageStats, "1")
	want(Off, SourceNoStats)
	for content, m := range map[string]Mode{"local\n": Local, "off": Off, "on": Off, "": Off} {
		if err := os.WriteFile(machineFile, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		want(m, SourceMachine)
	}
}

// Whatever else is saved at the same time, the user's choice stays, and so does a
// new install ID: each is in a file that only its own changes write.
func TestChoiceHasItsOwnFile(t *testing.T) {
	s, _ := testStore(t)
	record(t, s)
	if err := s.Choose(On); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		change func()
		path   string
	}{
		"a reset":  {func() { _, _ = s.Reset() }, s.settingsPath()},
		"the hint": {s.MarkNoticeShown, s.settingsPath()},
		"an off":   {func() { _ = s.Choose(Off) }, s.installPath()},
		"the first event": {func() {
			_ = os.Remove(s.installPath())
			_, _ = s.installID()
		}, s.settingsPath()},
	} {
		before, err := os.Stat(tc.path)
		if err != nil {
			t.Fatal(name, err)
		}
		tc.change()
		if after, err := os.Stat(tc.path); err != nil || !os.SameFile(before, after) {
			t.Errorf("%s wrote %s", name, filepath.Base(tc.path))
		}
	}
}

func TestDoNotTrack(t *testing.T) {
	s, _ := testStore(t)
	for v, want := range map[string]Mode{"": On, "0": On, "false": On, "FALSE": On, "1": Off, "true": Off, "yes": Off} {
		t.Setenv("DO_NOT_TRACK", v)
		if m, _ := s.Mode(); m != want {
			t.Errorf("DO_NOT_TRACK=%q: mode = %s, want %s", v, m, want)
		}
	}
}

// Settings that can't be read may have said off.
func TestUnreadableSettingsAreOff(t *testing.T) {
	s, _ := testStore(t)
	if err := replaceFile(s.settingsPath(), []byte("{")); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.Mode(); m != Off {
		t.Errorf("mode = %s", m)
	}
}

func TestSentByDefault(t *testing.T) {
	s, c := testStore(t)
	record(t, s)
	c.t = c.t.Add(2 * time.Hour)
	if n := len(s.Waiting()); n != 1 {
		t.Fatalf("%d events waiting, want 1", n)
	}
	if s.InstallID() == "" {
		t.Error("no install ID")
	}
	if !s.ReadyToSend() {
		t.Error("not ready to send with no choice saved")
	}
	if err := s.Choose(Local); err != nil {
		t.Fatal(err)
	}
	if s.ReadyToSend() {
		t.Error("ready to send after the user chose local")
	}
	if runtime.GOOS == "windows" {
		return // it ignores a file's mode
	}
	for _, p := range []string{s.spoolDir(), s.installPath()} {
		if info, err := os.Stat(p); err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: %v, %v: others can read it", p, info.Mode(), err)
		}
	}
}

func TestNotRecorded(t *testing.T) {
	for name, off := range map[string]func(s *Store){
		envflag.NoUsageStats: func(*Store) { t.Setenv(envflag.NoUsageStats, "1") },
		"DO_NOT_TRACK":       func(*Store) { t.Setenv("DO_NOT_TRACK", "1") },
		"off":                func(s *Store) { _ = s.Choose(Off) },
		"no endpoint":        func(s *Store) { s.endpoint = "" },
		"stopped":            func(s *Store) { s.updateState(func(st *state) { st.StoppedVersion = meta.Version }) },
	} {
		s, _ := testStore(t)
		off(s)
		record(t, s)
		if _, err := os.Stat(s.spoolDir()); !os.IsNotExist(err) {
			t.Errorf("%s: recorded", name)
		}
	}
}

func TestOpenTakesHTTPSOnly(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	for url, want := range map[string]bool{"": false, "http://x.test/a": false, "https://": false, "https://x.test/a": true} {
		if got := Open(url).Available(); got != want {
			t.Errorf("Open(%q).Available() = %v", url, got)
		}
	}
}

func TestSendAccepted(t *testing.T) {
	s, _ := ready(t, 3)
	want := s.Waiting()
	s.updateState(func(st *state) { st.Dropped, st.LastError = 4, &Failure{Message: "before"} })
	var srv server
	// A command drops one more while the batch is on its way.
	srv.onPost = func() { s.updateState(func(st *state) { st.Dropped++ }) }
	srv.start(t, s, status(200))
	s.Send(t.Context())

	if len(srv.batches) != 1 {
		t.Fatalf("%d batches", len(srv.batches))
	}
	b := srv.batches[0]
	if b.InstallID != s.InstallID() || b.BatchSeq != 1 || b.DroppedSinceLast != 4 || len(b.Events) != 3 {
		t.Errorf("batch = %+v", b)
	}
	for i, e := range b.Events {
		if string(e) != want[i] {
			t.Errorf("event %d wasn't sent as recorded: %s", i, e)
		}
	}
	h := srv.headers[0]
	if h.Get("User-Agent") != "anfra/0.27.0" || h.Get("Content-Type") != "application/json" || h.Get("Authorization") != "" {
		t.Errorf("headers = %v", h)
	}
	st := s.state()
	if st.BatchSeq != 1 || st.Dropped != 1 || !st.NextTry.IsZero() || st.LastError != nil {
		t.Errorf("state = %+v", st)
	}
	if len(s.Waiting()) != 0 || len(timedFiles(s.spoolDir(), hourForm)) != 0 || len(s.Sent()) != 1 {
		t.Errorf("waiting %v, sent %v", s.Waiting(), s.Sent())
	}
}

func TestSendRefused(t *testing.T) {
	for _, code := range []int{400, 413} {
		s, _ := ready(t, 2)
		var srv server
		srv.start(t, s, status(code))
		s.Send(t.Context())
		st := s.state()
		if len(srv.batches) != 1 || len(s.Waiting()) != 0 || st.Dropped != 2 || st.BatchSeq != 0 || st.LastError == nil || !st.NextTry.IsZero() {
			t.Errorf("%d: %d batches, state %+v", code, len(srv.batches), st)
		}
	}
}

func TestSendKeepsWhatWasNotTaken(t *testing.T) {
	for name, tc := range map[string]struct {
		answer func(http.ResponseWriter)
		wait   time.Duration
	}{
		"500":                 {status(500), time.Hour},
		"503":                 {status(503), time.Hour},
		"403":                 {status(403), time.Hour},
		"a redirect":          {status(302, "Location", "/elsewhere"), time.Hour},
		"429":                 {status(429), time.Hour},
		"429, a minute":       {status(429, "Retry-After", "60"), time.Minute},
		"429, a week":         {status(429, "Retry-After", "604800"), 24 * time.Hour},
		"429, a date":         {status(429, "Retry-After", "Mon, 21 Dec 2026 12:30:00 GMT"), 2 * time.Hour},
		"429, not a duration": {status(429, "Retry-After", "soon"), time.Hour},
	} {
		s, c := ready(t, 2)
		var srv server
		srv.start(t, s, tc.answer)
		s.Send(t.Context())
		s.Send(t.Context()) // starts nothing: it's too soon
		st := s.state()
		if len(srv.batches) != 1 || len(s.Waiting()) != 2 || st.Dropped != 0 || st.LastError == nil {
			t.Errorf("%s: %d batches, %d waiting, state %+v", name, len(srv.batches), len(s.Waiting()), st)
		}
		if got := st.NextTry.Sub(c.t); got != tc.wait {
			t.Errorf("%s: next try in %s, want %s", name, got, tc.wait)
		}
	}
}

func TestSendUnreachable(t *testing.T) {
	s, _ := ready(t, 1)
	ts := httptest.NewServer(http.NotFoundHandler())
	s.endpoint = ts.URL
	ts.Close()
	s.Send(t.Context())
	if st := s.state(); st.LastError == nil || len(s.Waiting()) != 1 {
		t.Errorf("state = %+v", st)
	}
}

func TestSendStoppedForGood(t *testing.T) {
	s, _ := ready(t, 2)
	var srv server
	srv.start(t, s, status(410))
	s.Send(t.Context())
	record(t, s)
	if len(s.Waiting()) != 0 || !s.stopped() || s.ReadyToSend() {
		t.Errorf("not stopped: %+v", s.state())
	}
	if _, err := s.Reset(); err != nil || !s.stopped() {
		t.Error("a reset started it again")
	}
	meta.Version = "0.28.0"
	record(t, s)
	if len(s.Waiting()) != 1 {
		t.Error("a later version records nothing")
	}
}

// A sender that dies after the server took a batch leaves its events, which the
// next one sends again: the server keeps one of each.
func TestSendAgainAfterACrash(t *testing.T) {
	s, c := ready(t, 2)
	var srv server
	srv.start(t, s, status(200))
	b, ok, err := s.nextBatch(s.InstallID())
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	s.updateState(func(st *state) { st.NextTry = s.now().Add(retryAfter) })
	if a := s.post(t.Context(), b.body); a.status != 200 {
		t.Fatal(a)
	}
	// It dies here.
	if s.ReadyToSend() {
		t.Error("another sender would start at once")
	}
	c.t = c.t.Add(time.Hour)
	s.Send(t.Context())
	if len(srv.batches) != 2 || fmt.Sprint(srv.batches[0]) != fmt.Sprint(srv.batches[1]) || len(s.Waiting()) != 0 {
		t.Errorf("batches %v, waiting %v", srv.batches, s.Waiting())
	}
}

func TestSendInBatches(t *testing.T) {
	s, _ := ready(t, 1)
	path := timedFiles(s.spoolDir(), hourForm)[0].path
	line := readLines(path)[0]
	var b strings.Builder
	for i := range batchEvents + 10 {
		b.WriteString(strings.Replace(line, `"event_id":"`, fmt.Sprintf(`"event_id":"%d-`, i), 1) + "\n")
	}
	if err := os.WriteFile(path, []byte(b.String()+line[:20]), 0o600); err != nil { // the last cut short
		t.Fatal(err)
	}
	var srv server
	srv.start(t, s, status(200))
	s.Send(t.Context())
	sent := 0
	for i, b := range srv.batches {
		sent += len(b.Events)
		body, _ := jsonkit.Marshal(b)
		if len(b.Events) > batchEvents || len(body) > batchBytes || b.BatchSeq != int64(i+1) {
			t.Errorf("batch %d: %d events, %d bytes, seq %d", i, len(b.Events), len(body), b.BatchSeq)
		}
	}
	if sent != batchEvents+10 || srv.batches[0].DroppedSinceLast != 1 || len(s.Waiting()) != 0 {
		t.Errorf("sent %d events, dropped %d, %d waiting", sent, srv.batches[0].DroppedSinceLast, len(s.Waiting()))
	}
}

// What the user chooses while a request is on its way holds: the sender posts
// nothing more, and after off or reset writes nothing either.
func TestChangeWhileSending(t *testing.T) {
	for name, tc := range map[string]struct {
		change  func(s *Store)
		records bool
	}{
		"off":   {func(s *Store) { _ = s.Choose(Off) }, false},
		"reset": {func(s *Store) { _, _ = s.Reset() }, false},
		"local": {func(s *Store) { _ = s.Choose(Local) }, true},
	} {
		s, c := ready(t, 1)
		c.t = c.t.Add(-time.Minute)
		var srv server
		var after string
		srv.onPost = func() {
			tc.change(s)
			b, _ := os.ReadFile(s.statePath())
			after = string(b)
		}
		srv.start(t, s, status(200))
		c.t = c.t.Add(time.Hour)
		s.Send(t.Context())
		if len(srv.batches) != 1 {
			t.Errorf("%s: %d posts", name, len(srv.batches))
		}
		b, _ := os.ReadFile(s.statePath())
		if wrote := string(b) != after || len(s.Sent()) > 0; wrote != tc.records {
			t.Errorf("%s: wrote = %v, want %v", name, wrote, tc.records)
		}
	}
}

func TestOnSendsOnlyFromThenOn(t *testing.T) {
	s, c := testStore(t)
	record(t, s) // local, in the hour the user turns it on
	if err := s.Choose(On); err != nil {
		t.Fatal(err)
	}
	record(t, s) // the rest of that hour
	if n := s.Status().Waiting; n != 0 {
		t.Errorf("%d events said to wait, which are never sent", n)
	}
	c.t = c.t.Add(time.Hour)
	if s.ReadyToSend() {
		t.Error("what came before on is ready to send")
	}
	record(t, s)
	if n := s.Status().Waiting; n != 1 {
		t.Errorf("%d events said to wait, want 1", n)
	}
	c.t = c.t.Add(time.Hour)
	var srv server
	srv.start(t, s, status(200))
	s.Send(t.Context())
	if len(srv.batches) != 1 || len(srv.batches[0].Events) != 1 || len(s.Waiting()) != 2 {
		t.Errorf("%d batches, %d waiting", len(srv.batches), len(s.Waiting()))
	}
	// On again doesn't start over.
	record(t, s)
	if err := s.Choose(On); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Hour)
	if !s.ReadyToSend() {
		t.Error("on again skipped what was recorded since on")
	}
	// The caps delete the skipped ones uncounted.
	c.t = c.t.Add(keptFor - 2*time.Hour)
	record(t, s)
	if d := s.state().Dropped; d != 0 {
		t.Errorf("%d events counted as dropped", d)
	}
}

// A write that failed, on a full disk say, leaves the hour's file empty.
func TestEmptyFileIsNotReady(t *testing.T) {
	s, c := ready(t, 0)
	if err := os.MkdirAll(s.spoolDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	name := c.t.Add(-time.Hour).Truncate(time.Hour).Format(hourForm) + ".jsonl"
	if err := os.WriteFile(filepath.Join(s.spoolDir(), name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if s.ReadyToSend() {
		t.Error("a sender would start with nothing to send")
	}
}

func TestSpoolCaps(t *testing.T) {
	s, c := ready(t, 2)
	c.t = c.t.Add(keptFor)
	record(t, s)
	if st := s.state(); st.Dropped != 2 || len(s.Waiting()) != 1 {
		t.Errorf("after 7 days: dropped %d, %d waiting", st.Dropped, len(s.Waiting()))
	}
	// The oldest file goes when a new event doesn't fit.
	old := timedFiles(s.spoolDir(), hourForm)[0].path
	if err := os.WriteFile(old, []byte(strings.Repeat("x\n", keptBytes/2-10)), 0o600); err != nil {
		t.Fatal(err)
	}
	// While it's the current hour's, new events are what's dropped.
	record(t, s)
	if st := s.state(); st.Dropped != 3 {
		t.Errorf("a full hour: dropped %d, want 3", st.Dropped)
	}
	c.t = c.t.Add(time.Hour)
	record(t, s)
	if files := timedFiles(s.spoolDir(), hourForm); len(files) != 1 || files[0].path == old {
		t.Errorf("files = %v", files)
	}
}

// The copies of what was sent go too, though nothing more is sent.
func TestSentCaps(t *testing.T) {
	s, c := ready(t, 1)
	var srv server
	srv.start(t, s, status(200))
	s.Send(t.Context())
	if err := s.Choose(Local); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(keptFor)
	record(t, s)
	if len(s.Sent()) != 1 {
		t.Error("deleted within 7 days")
	}
	c.t = c.t.Add(time.Hour)
	record(t, s)
	if len(s.Sent()) != 0 {
		t.Error("kept past 7 days")
	}
}

func TestOffDeletesAndResetUnlinks(t *testing.T) {
	s, _ := ready(t, 2)
	var srv server
	srv.start(t, s, status(200))
	s.Send(t.Context())
	record(t, s)
	id := s.InstallID()
	s.updateState(func(st *state) { st.Dropped, st.NextTry = 5, s.now().Add(time.Hour) })
	newID, err := s.Reset()
	if err != nil || newID == id || newID != s.InstallID() {
		t.Errorf("reset: %q after %q, %v", newID, id, err)
	}
	if st := s.state(); st.BatchSeq != 0 || st.Dropped != 0 || st.NextTry.IsZero() {
		t.Errorf("state = %+v", st)
	}
	if len(s.Waiting()) != 0 || len(s.Sent()) != 0 {
		t.Error("reset left events")
	}
	record(t, s)
	if err := s.Choose(Off); err != nil || len(s.Waiting()) != 0 {
		t.Errorf("off left events: %v", err)
	}
}

func TestNotice(t *testing.T) {
	s, _ := testStore(t)
	if !s.NoticeDue() {
		t.Error("not due at first")
	}
	s.MarkNoticeShown()
	if s.NoticeDue() {
		t.Error("due after it was shown")
	}
	for name, f := range map[string]func(s *Store){
		"a choice":    func(s *Store) { _ = s.Choose(Local) },
		"no endpoint": func(s *Store) { s.endpoint = "" },
		"CI":          func(*Store) { t.Setenv("CI", "1") },
	} {
		s, _ := testStore(t)
		f(s)
		if s.NoticeDue() {
			t.Errorf("due with %s", name)
		}
	}
}

func TestAgentOf(t *testing.T) {
	for _, tc := range []struct {
		env  map[string]string
		want string
	}{
		{nil, ""},
		{map[string]string{"AI_AGENT": "claude-code_2-1-353_agent", "CLAUDE_CODE_CHILD_SESSION": "1"}, "claude_code"},
		{map[string]string{"CLAUDE_CODE_CHILD_SESSION": "1"}, "claude_code"},
		{map[string]string{"CLAUDE_CODE_CHILD_SESSION": "1", "CODEX_CI": "1"}, "codex"},
		{map[string]string{"AI_AGENT": "codex", "CURSOR_AGENT": "1"}, "codex"},
		{map[string]string{"ANFRA_AGENT": "Acme Bot", "CODEX_CI": "1"}, "other"},
		{map[string]string{"ANFRA_AGENT": "gemini-cli@1.2.3"}, "gemini"},
		{map[string]string{"OPENCODE": "1"}, "opencode"},
		{map[string]string{"OPENCODE": "1", "OPENCODE_TERMINAL": "1"}, ""},
		{map[string]string{"AGENT_DISPLAY_OUT": "a"}, ""},
		{map[string]string{"AGENT_DISPLAY_OUT": "a", "AGENT_CONTEXT_OUT": "b"}, "kiro"},
		{map[string]string{"AGENT": "amp"}, "amp"},
		{map[string]string{"AGENT": "acme"}, ""},
		{map[string]string{"CLINE_ACTIVE": "true"}, "cline"},
		{map[string]string{"COPILOT_AGENT_SESSION_ID": "x"}, "copilot"},
		{map[string]string{"WARP_RUN_ID": "x"}, "warp"},
	} {
		if got := agentOf(func(k string) string { return tc.env[k] }); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.env, got, tc.want)
		}
	}
	for name, want := range map[string]string{"claude-ai": "claude_ai", "codex-mcp-client": "codex", "cursor-vscode": "cursor", "amp_acme-bank": "other", "": ""} {
		if got := AgentNamed(name); got != want {
			t.Errorf("AgentNamed(%q) = %q, want %q", name, got, want)
		}
	}
	for name, known := range agentNames {
		if !slices.Contains(usagestats.List("agents"), known) {
			t.Errorf("%s means %s, which isn't listed", name, known)
		}
	}
}

// Processes record while senders run: nothing waits, no line is torn, and every
// event is either sent or still waiting.
func TestManyProcesses(t *testing.T) {
	if dir := os.Getenv("USAGE_STATS_TEST_DIR"); dir != "" {
		meta.Version, machineFile = "0.27.0", filepath.Join(dir, "none")
		s := &Store{dir: dir, endpoint: "http://127.0.0.1:0", now: time.Now}
		for range 50 {
			record(t, s)
		}
		return
	}
	const writers = 6
	s, c := ready(t, 200)
	s.now = time.Now // the writers' clock
	old := s.Waiting()
	if err := writeJSON(s.settingsPath(), settings{Choice: On, ChosenAt: c.t.Add(-24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	// The old events, in an hour that has just ended.
	for _, f := range timedFiles(s.spoolDir(), hourForm) {
		_ = os.Remove(f.path)
	}
	ended := time.Now().UTC().Add(-time.Hour).Format(hourForm)
	if err := replaceFile(filepath.Join(s.spoolDir(), ended+".jsonl"), []byte(strings.Join(old, "\n")+"\n")); err != nil {
		t.Fatal(err)
	}
	var srv server
	srv.start(t, s, status(200))
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			cmd := exec.Command(os.Args[0], "-test.run=^TestManyProcesses$") //nolint:gosec // this test binary
			cmd.Env = append(os.Environ(), "USAGE_STATS_TEST_DIR="+s.dir)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("writer: %v: %s", err, out)
			}
		})
	}
	for range 2 {
		wg.Go(func() { s.Send(t.Context()) })
	}
	wg.Wait()
	seen := map[string]bool{}
	add := func(line string) {
		e, err := usagestats.Parse([]byte(line))
		if err != nil {
			t.Fatalf("torn line %q: %v", line, err)
		}
		seen[e.EventID] = true
	}
	for _, l := range s.Waiting() {
		add(l)
	}
	for _, b := range srv.batches {
		for _, e := range b.Events {
			add(string(e))
		}
	}
	if want := 200 + writers*50; len(seen) != want {
		t.Errorf("%d events sent or waiting, want %d", len(seen), want)
	}
}

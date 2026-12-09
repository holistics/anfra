package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/holistics/anfra/shared/jsonkit"
)

// clickCheck clicks an element of the app in a browser, and counts the
// queries that run again with a condition or a filter. It catches a handler
// that the declaration maps but that does nothing on a click.
type clickCheck struct {
	// Target is a CSS selector in the app's page.
	Target string `yaml:"target"`
	// At is where to click in the target, as fractions of its width and
	// height. Its centre by default.
	At []float64 `yaml:"at"`
	// Filtered is how many queries must run again with a condition or a
	// filter after the click.
	Filtered int `yaml:"filtered"`
}

// The browser waits this long for the app's queries to stop, after it opens
// the app and after the click.
const (
	settleQuiet   = 2 * time.Second
	settleTimeout = 45 * time.Second
)

// browserNamespace keeps the evals' browser sessions apart from a person's.
const browserNamespace = "anfra-evals"

func (a anfraCLI) checkClick(ctx context.Context, appPath string, c clickCheck) (bool, string) {
	srv, err := a.serve(ctx)
	if err != nil {
		return false, err.Error()
	}
	defer srv.stop()

	url := fmt.Sprintf("http://127.0.0.1:%d/%s", srv.port, strings.TrimSuffix(appPath, ".html"))
	if err := servesApps(ctx, url); err != nil {
		return false, err.Error()
	}
	b := browser{session: fmt.Sprintf("evals-%d-%d", os.Getpid(), srv.port)}
	defer b.close(ctx)
	if _, err := b.run(ctx, "open", url); err != nil {
		return false, err.Error()
	}
	if _, err := b.run(ctx, "set", "viewport", "1440", "1100", "1"); err != nil {
		return false, err.Error()
	}
	if n, err := b.settle(ctx, 1); err != nil {
		return false, fmt.Sprintf("the app ran %d queries, then: %v", n, err)
	}
	x, y, err := b.point(ctx, c.Target, c.At)
	if err != nil {
		return false, err.Error()
	}
	if _, err := b.run(ctx, "network", "requests", "--clear"); err != nil {
		return false, err.Error()
	}
	for _, args := range [][]string{
		{"mouse", "move", strconv.Itoa(x), strconv.Itoa(y)},
		{"mouse", "down", "left"},
		{"mouse", "up", "left"},
	} {
		if _, err := b.run(ctx, args...); err != nil {
			return false, err.Error()
		}
	}
	if _, err := b.settle(ctx, 0); err != nil {
		return false, "after the click: " + err.Error()
	}
	reqs, err := b.queries(ctx)
	if err != nil {
		return false, err.Error()
	}
	var filtered []string
	for _, r := range reqs {
		if (len(r.Input.Conditions) > 0 || len(r.Input.Filters) > 0) && !slices.Contains(filtered, r.Query) {
			filtered = append(filtered, r.Query)
		}
	}
	if len(filtered) >= c.Filtered {
		return true, ""
	}
	return false, fmt.Sprintf("after a click on %s, %d queries ran, and %d of them with a condition or a filter; want at least %d",
		c.Target, len(reqs), len(filtered), c.Filtered)
}

// servesApps checks that anfra serves the app's page: a build without the
// web app answers 503.
func servesApps(ctx context.Context, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("anfra serve answered %s for the app. An anfra built without internal/appserve/dist answers 503: run `pnpm build:web` in the anfra checkout", res.Status)
	}
	return nil
}

// server is anfra serve, running in a repo for one check.
type server struct {
	cmd  *exec.Cmd
	port int
	log  *bytes.Buffer
}

// serve starts anfra serve in the repo on a free port, and waits until it
// answers.
func (a anfraCLI) serve(ctx context.Context) (*server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()

	s := &server{port: port, log: &bytes.Buffer{}}
	s.cmd = exec.Command(a.bin, "serve", "--addr", fmt.Sprintf("127.0.0.1:%d", port)) //nolint:gosec // G204: the anfra under test
	s.cmd.Dir = a.repo
	s.cmd.Stdout, s.cmd.Stderr = s.log, s.log
	s.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := s.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start anfra serve: %w", err)
	}
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/health", port), nil)
		if res, err := http.DefaultClient.Do(req); err == nil {
			_ = res.Body.Close()
			return s, nil
		}
		select {
		case <-ctx.Done():
			s.stop()
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	s.stop()
	return nil, fmt.Errorf("anfra serve didn't answer within a minute: %s", oneLine(s.log.String()))
}

func (s *server) stop() {
	_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
	_ = s.cmd.Wait()
}

// browser is one agent-browser session.
type browser struct{ session string }

func (b browser) run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "agent-browser", append([]string{"--session", b.session, "--json"}, args...)...) //nolint:gosec // G204: the check's own commands
	cmd.Env = append(os.Environ(), "AGENT_BROWSER_NAMESPACE="+browserNamespace)
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("the click check needs agent-browser on the PATH")
	}
	var res struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	if jerr := jsonkit.Unmarshal(out, &res); jerr != nil {
		return nil, fmt.Errorf("agent-browser %s: %v: %s", strings.Join(args, " "), err, oneLine(string(out)))
	}
	if !res.Success {
		return nil, fmt.Errorf("agent-browser %s: %s", strings.Join(args, " "), oneLine(res.Error))
	}
	return out, nil
}

// close closes the session, even when ctx is done.
func (b browser) close(ctx context.Context) {
	_, _ = b.run(context.WithoutCancel(ctx), "close")
}

// queryRequest is a query the app sent to anfra.
type queryRequest struct {
	Query string `json:"query"`
	Input struct {
		Conditions []any `json:"conditions"`
		Filters    []any `json:"filters"`
	} `json:"input"`
}

// queries are the queries the app sent since the requests were last
// cleared.
func (b browser) queries(ctx context.Context) ([]queryRequest, error) {
	out, err := b.run(ctx, "network", "requests", "--filter", "/api/core.query")
	if err != nil {
		return nil, err
	}
	var res struct {
		Data struct {
			Requests []struct {
				Method   string `json:"method"`
				PostData string `json:"postData"`
			} `json:"requests"`
		} `json:"data"`
	}
	if err := jsonkit.Unmarshal(out, &res); err != nil {
		return nil, fmt.Errorf("read agent-browser's requests: %w", err)
	}
	var reqs []queryRequest
	for _, r := range res.Data.Requests {
		if r.Method != http.MethodPost {
			continue
		}
		var q queryRequest
		if err := jsonkit.Unmarshal([]byte(r.PostData), &q); err != nil {
			return nil, fmt.Errorf("read a query request: %w", err)
		}
		reqs = append(reqs, q)
	}
	return reqs, nil
}

// settle waits until the app has sent at least min queries, then none for
// settleQuiet. It returns how many it sent.
func (b browser) settle(ctx context.Context, minimum int) (int, error) {
	deadline := time.Now().Add(settleTimeout)
	last, since := -1, time.Now()
	for {
		reqs, err := b.queries(ctx)
		if err != nil {
			return 0, err
		}
		if n := len(reqs); n != last {
			last, since = n, time.Now()
		} else if n >= minimum && time.Since(since) >= settleQuiet {
			return n, nil
		}
		if time.Now().After(deadline) {
			return last, fmt.Errorf("its queries didn't stop within %s", settleTimeout)
		}
		select {
		case <-ctx.Done():
			return last, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// point is where to click the target, in the page's coordinates. The app
// runs in a sandboxed frame, so the target's box is in the frame's
// coordinates, and the frame's box is added to it.
func (b browser) point(ctx context.Context, target string, at []float64) (int, int, error) {
	fx, fy := 0.5, 0.5
	if len(at) == 2 {
		fx, fy = at[0], at[1]
	}
	frame, err := b.box(ctx, "iframe")
	if err != nil {
		return 0, 0, err
	}
	ref, err := b.appFrame(ctx)
	if err != nil {
		return 0, 0, err
	}
	if _, err := b.run(ctx, "frame", "@"+ref); err != nil {
		return 0, 0, err
	}
	el, err := b.box(ctx, target)
	if _, ferr := b.run(ctx, "frame", "main"); err == nil {
		err = ferr
	}
	if err != nil {
		return 0, 0, err
	}
	return int(frame.X + el.X + fx*el.Width), int(frame.Y + el.Y + fy*el.Height), nil
}

// appFrame is the ref of the app's frame in agent-browser's snapshot.
func (b browser) appFrame(ctx context.Context) (string, error) {
	out, err := b.run(ctx, "snapshot")
	if err != nil {
		return "", err
	}
	var res struct {
		Data struct {
			Refs map[string]struct {
				Role string `json:"role"`
				Name string `json:"name"`
			} `json:"refs"`
		} `json:"data"`
	}
	if err := jsonkit.Unmarshal(out, &res); err != nil {
		return "", fmt.Errorf("read agent-browser's snapshot: %w", err)
	}
	for ref, el := range res.Data.Refs {
		if el.Role == "Iframe" && el.Name == "Data App" {
			return ref, nil
		}
	}
	return "", errors.New("the page has no Data App frame")
}

type box struct {
	X, Y, Width, Height float64
}

func (b browser) box(ctx context.Context, selector string) (box, error) {
	out, err := b.run(ctx, "get", "box", selector)
	if err != nil {
		return box{}, err
	}
	var res struct {
		Data struct {
			X      float64 `json:"x"`
			Y      float64 `json:"y"`
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		} `json:"data"`
	}
	if err := jsonkit.Unmarshal(out, &res); err != nil {
		return box{}, fmt.Errorf("read the box of %s: %w", selector, err)
	}
	return box{X: res.Data.X, Y: res.Data.Y, Width: res.Data.Width, Height: res.Data.Height}, nil
}

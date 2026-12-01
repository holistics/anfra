// Package update implements anfra's self-update: discover the latest GitHub
// release, compare it to the compiled-in version, download the binary for this
// platform, and atomically replace the running executable.
//
// Follows the common CLI pattern (gh, deno, bun): a manual `anfra update` command
// plus a cached, non-blocking "update available" notice. Fully-automatic update is
// opt-in (ANFRA_AUTO_UPDATE), never the default.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/shared/jsonkit"

	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/shared/appstep"
	"github.com/holistics/anfra/shared/apptracing"
	"github.com/minio/selfupdate"
	"golang.org/x/mod/semver"
)

const (
	// The GitHub repo whose Releases hold the anfra binaries.
	repoSlug = "holistics/anfra"
	// Release tags are v<version>; those up to 0.8.0 were anfra-v<version>.
	tagPrefix       = "v"
	legacyTagPrefix = "anfra-v"
	userAgent       = "anfra-cli"

	// The anfra skills' latest version is their plugin manifest's on the skills
	// repo's main: the skills repo bumps every manifest in lockstep on each
	// release (docs/designs/agent-setup.md).
	skillsRepo     = "holistics/anfra-skills"
	skillsManifest = "plugins/anfra/.claude-plugin/plugin.json"
	skillsRef      = "main"

	// How long a cached update check stays fresh: an hour, so a release, of
	// anfra or of the skills, is noticed within it.
	checkTTL = time.Hour
	// How long after a failed check of anfra the next waits, so that offline,
	// each command doesn't start another.
	retryAfter = 10 * time.Minute

	// Per-request timeouts: the release lookup is a small JSON response; the asset
	// download is a large binary (sidecars are embedded), so it gets much longer.
	lookupTimeout   = 30 * time.Second
	downloadTimeout = 10 * time.Minute
)

// webBase is GitHub's site, and rawBase where it serves a repo's files, which
// a test points at its own server.
var (
	webBase = "https://github.com"
	rawBase = "https://raw.githubusercontent.com"
)

// Release is the latest release plus the asset for the running platform.
type Release struct {
	Version  string // e.g. "0.2.0" (the tag without its prefix)
	Tag      string // e.g. "v0.2.0"
	AssetURL string // where this platform's asset downloads
}

// assetName maps the running platform to its release asset's file name,
// matching build_release.yml's: anfra-<target>.gz, gzipped for transport, or on
// Windows anfra-windows-x64.zip, what Windows opens with a double-click.
func assetName() (string, error) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		return "anfra-linux-x64.gz", nil
	case "linux/arm64":
		return "anfra-linux-arm64.gz", nil
	case "darwin/amd64":
		return "anfra-darwin-x64.gz", nil
	case "darwin/arm64":
		return "anfra-darwin-arm64.gz", nil
	case "windows/amd64":
		return "anfra-windows-x64.zip", nil
	default:
		return "", clierr.Precondition("There's no anfra release build for %s/%s.", runtime.GOOS, runtime.GOARCH)
	}
}

// get does a GET, which timeout bounds as a whole, the body's read included.
func get(ctx context.Context, url string, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	return (&http.Client{Timeout: timeout}).Do(req)
}

// checkUpdateStep is looking for a newer release: public, so that a failure
// in it, such as GitHub out of reach, says what anfra was doing in its context,
// and its message is the failure's own.
var checkUpdateStep = appstep.Define(clierr.NS, "check_update", appstep.Public("check for a newer anfra"))

// Latest fetches the newest release and resolves the asset for this platform.
//
// It asks GitHub's site, not its API: the API allows 60 anonymous calls an
// hour, shared by everyone behind one address, such as an office or CI. The
// site's latest release redirects to its tag, and its asset downloads at a
// fixed path. A release whose asset for this platform isn't there yet, as
// while its build uploads, isn't the latest.
func Latest(ctx context.Context) (_ *Release, err error) {
	ctx, span := apptracing.Start(ctx, checkUpdateStep)
	defer span.End(&err)
	want, err := assetName()
	if err != nil {
		return nil, err
	}
	page := fmt.Sprintf("%s/%s/releases/latest", webBase, repoSlug)
	resp, err := noRedirect(ctx, http.MethodGet, page)
	if err != nil {
		return nil, clierr.Unreachable(clierr.GitHub, err)
	}
	resp.Body.Close()
	_, tag, ok := strings.Cut(resp.Header.Get("Location"), "/releases/tag/")
	if resp.StatusCode < 300 || resp.StatusCode >= 400 || !ok || tag == "" || strings.Contains(tag, "/") {
		return nil, clierr.Unreachablef(clierr.GitHub, nil, "%s returned %s, instead of redirecting to the latest release.", page, resp.Status)
	}
	if tag, err = url.PathUnescape(tag); err != nil {
		return nil, clierr.Unreachablef(clierr.GitHub, err, "%s redirected to an invalid release tag: %v", page, err)
	}
	asset := fmt.Sprintf("%s/%s/releases/download/%s/%s", webBase, repoSlug, url.PathEscape(tag), want)
	head, err := noRedirect(ctx, http.MethodHead, asset)
	if err != nil {
		return nil, clierr.Unreachable(clierr.GitHub, err)
	}
	head.Body.Close()
	switch {
	// A missing asset can only be a release that's still uploading its builds:
	// they're all built before it's published, then uploaded together, and
	// assetName has already refused a platform no release has a build for.
	case head.StatusCode == http.StatusNotFound:
		return nil, clierr.Unreachablef(clierr.GitHub, nil, "anfra %s was just released, and its build for %s/%s isn't uploaded yet. Try again in a few minutes.",
			tagVersion(tag), runtime.GOOS, runtime.GOARCH)
	case head.StatusCode >= 400:
		return nil, clierr.Unreachablef(clierr.GitHub, nil, "%s returned %s.", asset, head.Status)
	}
	return &Release{Tag: tag, Version: tagVersion(tag), AssetURL: asset}, nil
}

// noRedirect sends a request whose redirect the caller reads rather than
// follows.
func noRedirect(ctx context.Context, method, target string) (*http.Response, error) {
	client := &http.Client{
		Timeout:       lookupTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	return client.Do(req)
}

// LatestSkills fetches the latest anfra skills version: the version in the
// skills repo's plugin manifest on main. It is a file GitHub serves from its
// CDN, not its API, so it doesn't count against the API's rate limit, which
// everyone behind one address shares (60 an hour, anonymous).
func LatestSkills(ctx context.Context) (string, error) {
	url := fmt.Sprintf("%s/%s/%s/%s", rawBase, skillsRepo, skillsRef, skillsManifest)
	resp, err := get(ctx, url, lookupTimeout)
	if err != nil {
		return "", clierr.Unreachablef(clierr.GitHub, err, "check the latest anfra skills: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", clierr.Unreachablef(clierr.GitHub, nil, "check the latest anfra skills: GitHub returned %s", resp.Status)
	}
	var m struct {
		Version string `json:"version"`
	}
	if err := jsonkit.UnmarshalRead(io.LimitReader(resp.Body, 1<<20), &m); err != nil {
		return "", fmt.Errorf("check the latest anfra skills: decode %s: %w", skillsManifest, err)
	}
	if semver.Canonical("v"+m.Version) != "v"+m.Version {
		return "", fmt.Errorf("check the latest anfra skills: %q in %s is not a version", m.Version, skillsManifest)
	}
	return m.Version, nil
}

// IsNewer reports whether the latest version is newer than the running one, so
// worth announcing and installing. Never for a build from source: it was built
// on purpose, and a release would replace it with something else.
func (r *Release) IsNewer() bool {
	cur := meta.Version
	if meta.FromSource() {
		return false
	}
	// Normalize to canonical vX.Y.Z so a stray "v"/"anfra-v" prefix on either side
	// can't produce an invalid string (e.g. "vv0.2.0"), which Compare treats as 0.
	return semver.Compare(canonicalVersion(r.Version), canonicalVersion(cur)) > 0
}

// tagVersion strips a release tag's prefix, v or anfra-v, if it has one.
func tagVersion(tag string) string {
	return strings.TrimPrefix(strings.TrimPrefix(tag, legacyTagPrefix), tagPrefix)
}

// canonicalVersion strips any anfra-v / v prefix and re-adds a single "v", so
// semver.Compare always sees a valid version regardless of the input format.
func canonicalVersion(v string) string {
	return "v" + tagVersion(v)
}

// Apply downloads the platform asset, checks it against the release's
// checksums, and atomically replaces the running binary. If progress is
// non-nil, download progress is rendered to it (a single, in-place updated
// line); pass nil for a silent download (agents/CI).
func Apply(ctx context.Context, r *Release, progress io.Writer) error {
	return applyTo(ctx, r, progress, "")
}

// applyTo is Apply, replacing the binary at target ("": the running one).
func applyTo(ctx context.Context, r *Release, progress io.Writer, target string) error {
	asset, sum, err := download(ctx, r, progress)
	if err != nil {
		return err
	}
	defer os.Remove(asset)
	if err := checkSum(ctx, r, sum); err != nil {
		return err
	}
	bin, err := unpack(asset)
	if err != nil {
		return fmt.Errorf("unpack %s: %w", r.Tag, err)
	}
	defer bin.Close()
	if err := selfupdate.Apply(bin, selfupdate.Options{TargetPath: target, OldSavePath: oldSavePath(target)}); err != nil {
		if rerr := selfupdate.RollbackError(err); rerr != nil {
			return fmt.Errorf("Couldn't replace this anfra (%v), or put it back (%v). Reinstall it with `%s`.", err, rerr, installCommand) //nolint:staticcheck // ST1005: the whole message, shown as it is
		}
		if errors.Is(err, fs.ErrPermission) {
			return clierr.Precondition("Can't replace this anfra: %v. Update it as the user that installed it.", err)
		}
		return fmt.Errorf("apply update: %w", err)
	}
	return nil
}

// download writes r's asset to a temporary file, never held in memory (a
// release with its sidecars is hundreds of MB), and answers its path and
// sha256. The caller removes the file.
func download(ctx context.Context, r *Release, progress io.Writer) (path, sum string, err error) {
	resp, err := get(ctx, r.AssetURL, downloadTimeout)
	if err != nil {
		return "", "", clierr.Unreachablef(clierr.GitHub, err, "download %s: %v", r.Tag, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", clierr.Unreachablef(clierr.GitHub, nil, "download %s: GitHub returned %s", r.Tag, resp.Status)
	}
	var src io.Reader = resp.Body
	if progress != nil {
		src = &progressReader{r: resp.Body, total: resp.ContentLength, w: progress}
	}
	f, err := os.CreateTemp("", "anfra-update-*")
	if err != nil {
		return "", "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", "", clierr.Unreachablef(clierr.GitHub, err, "download %s: %v", r.Tag, err)
	}
	return f.Name(), hex.EncodeToString(h.Sum(nil)), nil
}

// checkSum refuses an asset whose sha256 isn't the one r's SHA256SUMS gives
// it, or that it gives none: an update replaces anfra itself, so it must be
// the file the release published, whole.
func checkSum(ctx context.Context, r *Release, sum string) error {
	// SHA256SUMS sits beside the asset in the release.
	i := strings.LastIndex(r.AssetURL, "/")
	file, err := url.PathUnescape(r.AssetURL[i+1:])
	if err != nil {
		return err
	}
	want := ""
	resp, err := get(ctx, r.AssetURL[:i+1]+"SHA256SUMS", lookupTimeout)
	if err != nil {
		return clierr.Unreachablef(clierr.GitHub, err, "download %s's checksums: %v", r.Tag, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound: // the release has no SHA256SUMS: refused below
	default:
		return clierr.Unreachablef(clierr.GitHub, nil, "download %s's checksums: GitHub returned %s", r.Tag, resp.Status)
	}
	if resp.StatusCode == http.StatusOK {
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return clierr.Unreachablef(clierr.GitHub, err, "download %s's checksums: %v", r.Tag, err)
		}
		for line := range strings.Lines(string(body)) {
			if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == file {
				want = strings.ToLower(f[0])
			}
		}
	}
	switch {
	case want == "":
		return clierr.Precondition("Not updated, because anfra %s's release has no checksum for %s (SHA256SUMS), so the download can't be checked. Install it by hand: `%s`.", r.Version, file, installCommand)
	case want != sum:
		return clierr.Precondition("Not updated, because the downloaded %s doesn't match the checksum anfra %s's release gives it: it may have been cut short or changed. Try again, or install it by hand: `%s`.", file, r.Version, installCommand)
	}
	return nil
}

// readCloser is an unpacked binary that closes what it's read from too.
type readCloser struct {
	io.Reader
	close func() error
}

func (r readCloser) Close() error { return r.close() }

// progressReader wraps the download stream and renders a single, carriage-return
// updated progress line as bytes flow through. It redraws only when the whole
// percent changes (or every ~1 MB when the total is unknown), so it stays cheap.
type progressReader struct {
	r       io.Reader
	w       io.Writer
	total   int64 // -1 if the server didn't send Content-Length
	read    int64
	lastPct int
	lastN   int64
	done    bool
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.read += int64(n)
		p.maybeRender()
	}
	if err == io.EOF && !p.done {
		p.done = true
		p.render()
		fmt.Fprintln(p.w)
	}
	return n, err
}

func (p *progressReader) maybeRender() {
	if p.total > 0 {
		if pct := int(p.read * 100 / p.total); pct != p.lastPct {
			p.lastPct = pct
			p.render()
		}
		return
	}
	if p.read-p.lastN >= 1<<20 {
		p.lastN = p.read
		p.render()
	}
}

func (p *progressReader) render() {
	if p.total > 0 {
		fmt.Fprintf(p.w, "\r  downloading %3d%% (%s / %s)   ", p.read*100/p.total, humanBytes(p.read), humanBytes(p.total))
		return
	}
	fmt.Fprintf(p.w, "\r  downloading %s   ", humanBytes(p.read))
}

// humanBytes renders a byte count as a human-readable size (e.g. "117.2 MB").
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for x := n / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// --- cached background check (for the "update available" notice) ---

// cache is the last background check: anfra's latest release, and the anfra
// skills' latest version, each with when it was checked. They are checked
// together, but `anfra update` records anfra's alone.
type cache struct {
	CheckedAt     time.Time `json:"checked_at"`
	LatestVersion string    `json:"latest_version"`
	LatestTag     string    `json:"latest_tag"`
	// SkillsLatest is "" when the last fetch failed: a failure is cached as
	// unknown, never as a version, so it can't pass for current.
	SkillsLatest    string    `json:"skills_latest,omitempty"`
	SkillsCheckedAt time.Time `json:"skills_checked_at,omitzero"`
	// FailedAt is when anfra's last check failed; zero once one succeeds. The
	// skills' needs none: their failure is cached, as unknown.
	FailedAt time.Time `json:"failed_at,omitzero"`
}

func cachePath() (string, error) {
	return filepath.Join(home.Dir(), "update-check.json"), nil
}

func readCache() (*cache, bool) {
	p, err := cachePath()
	if err != nil {
		return nil, false
	}
	data, err := os.ReadFile(p) //nolint:gosec // G304: our own cache path, not user input
	if err != nil {
		return nil, false
	}
	var c cache
	if jsonkit.Unmarshal(data, &c) != nil {
		return nil, false
	}
	return &c, true
}

func writeCache(c *cache) {
	p, err := cachePath()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil { //nolint:gosec // G301: cache dir
		return
	}
	if data, err := jsonkit.Marshal(c); err == nil {
		_ = os.WriteFile(p, data, 0o644) //nolint:gosec // G306: non-secret cache file
	}
}

// Stale reports whether the cached check, of anfra or of the skills, is missing
// or older than the TTL, unless anfra's check failed less than retryAfter ago.
// A time in the future, left by a clock moved back, counts as long ago, so
// checks don't pause until the clock catches up.
func Stale() bool {
	c, ok := readCache()
	if !ok {
		return true
	}
	if within(c.FailedAt, retryAfter) {
		return false
	}
	return !within(c.CheckedAt, checkTTL) || !within(c.SkillsCheckedAt, checkTTL)
}

// within reports whether t is set, not in the future, and at most d ago.
func within(t time.Time, d time.Duration) bool {
	since := time.Since(t)
	return !t.IsZero() && since >= 0 && since <= d
}

// Refresh runs a live check, of anfra and of the skills, and updates the cache.
// One failing doesn't stop the other. Called from the detached background
// refresh (see cmd/anfra), never in a command's hot path.
func Refresh(ctx context.Context) error {
	rel, err := Latest(ctx)
	if err == nil {
		RecordCheck(rel)
	} else {
		c := cached()
		c.FailedAt = time.Now()
		writeCache(c)
	}
	return errors.Join(err, RefreshSkills(ctx))
}

// RefreshSkills runs a live check of the skills alone, and updates the cache.
// A failure is cached as unknown.
func RefreshSkills(ctx context.Context) error {
	skills, err := LatestSkills(ctx)
	c := cached()
	c.SkillsLatest, c.SkillsCheckedAt = skills, time.Now()
	writeCache(c)
	return err
}

// cached is the cache, or an empty one when there is none.
func cached() *cache {
	if c, ok := readCache(); ok {
		return c
	}
	return &cache{}
}

// RecordCheck stores an already-fetched release in the cache (no network), so a
// foreground check refreshes the notice cache without a second request. It
// keeps the skills' check as it was.
func RecordCheck(r *Release) {
	c := cached()
	c.CheckedAt, c.LatestVersion, c.LatestTag = time.Now(), r.Version, r.Tag
	c.FailedAt = time.Time{}
	writeCache(c)
}

// CachedSkills is the latest anfra skills version from the cached check, and
// when it was checked; false when it wasn't, or the fetch failed. No network.
func CachedSkills() (latest string, checkedAt time.Time, ok bool) {
	c, found := readCache()
	if !found || c.SkillsLatest == "" {
		return "", time.Time{}, false
	}
	return c.SkillsLatest, c.SkillsCheckedAt, true
}

// Cached returns the latest release from the cached check (no network), or nil
// when there is none. Its AssetURL is empty: it can be reported, not applied.
func Cached() *Release {
	c, ok := readCache()
	if !ok || c.LatestVersion == "" {
		return nil
	}
	return &Release{Version: c.LatestVersion, Tag: c.LatestTag}
}

// Check returns the latest release: the cached one while it is fresh, else a
// live lookup, which it caches. For a long-running process (serve), which can
// afford the request off its hot path; a short command uses Cached and Refresh.
func Check(ctx context.Context) (*Release, error) {
	// anfra's check alone: serve doesn't check the skills.
	if c, ok := readCache(); ok && c.LatestVersion != "" && time.Since(c.CheckedAt) <= checkTTL {
		return &Release{Version: c.LatestVersion, Tag: c.LatestTag}, nil
	}
	r, err := Latest(ctx)
	if err != nil {
		return nil, err
	}
	RecordCheck(r)
	return r, nil
}

// Notice is the one-line "update available" message for r, or "" when r is not
// newer than the running version.
func Notice(r *Release) string {
	if r == nil || !r.IsNewer() {
		return ""
	}
	return fmt.Sprintf("anfra %s is available (you have %s). Run `anfra update`.", r.Version, meta.Version)
}

// CachedNotice returns a one-line "update available" message from the cached
// check, or "" if none is available / the cache says we're current.
func CachedNotice() string {
	return Notice(Cached())
}

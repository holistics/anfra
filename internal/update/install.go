package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/filelock"
	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/minio/selfupdate"
	"golang.org/x/mod/semver"
)

// startTimeout bounds how long a binary may take to say its version: a new
// one that takes longer doesn't start, as far as an update can tell.
const startTimeout = 15 * time.Second

// InstallProgress is told how an install goes. Either may be nil.
type InstallProgress struct {
	// Downloading is told of the download as it arrives; total is -1 when its
	// size is unknown.
	Downloading func(read, total int64)
	// Checking is told once the new binary is in place, before it is run to
	// see that it starts: a binary just downloaded can take seconds to start
	// the first time, while the system checks it.
	Checking func()
}

// Install puts version's release in place of the binary at exe, and keeps it
// only once it runs: one that doesn't start is put back. When exe already is
// that version or a newer one, as after another repo's server or `anfra
// update` installed it, there is nothing to download, and nothing older is put
// over it.
func Install(ctx context.Context, exe, version string, progress InstallProgress) error {
	unlock, err := lockUpdate()
	if err != nil {
		return err
	}
	defer unlock()
	if v, err := binaryVersion(ctx, exe); err == nil && IsReleaseVersion(v) && semver.Compare("v"+v, "v"+version) >= 0 {
		return nil
	}
	asset, err := assetName()
	if err != nil {
		return err
	}
	rel, err := releaseAt(ctx, tagPrefix+version, asset+".gz")
	if err != nil {
		return err
	}
	kept := filepath.Join(filepath.Dir(exe), "."+filepath.Base(exe)+".previous")
	if err := replace(ctx, rel, selfupdate.Options{TargetPath: exe, OldSavePath: kept}, nil, progress.Downloading); err != nil {
		return err
	}
	if progress.Checking != nil {
		progress.Checking()
	}
	v, err := binaryVersion(ctx, exe)
	if err == nil && v != version {
		err = fmt.Errorf("it runs as %s", v)
	}
	if err != nil {
		if rerr := os.Rename(kept, exe); rerr != nil {
			return fmt.Errorf("Couldn't run the anfra %s downloaded (%v), or put the one you had back (%v). Reinstall it with `curl -fsSL https://anfra.ai/install.sh | bash`.", version, err, rerr) //nolint:staticcheck // ST1005: the whole message, shown as it is
		}
		return fmt.Errorf("Couldn't run the anfra %s downloaded (%v), so the one you had is back.", version, err) //nolint:staticcheck // ST1005: the whole message, shown as it is
	}
	_ = os.Remove(kept)
	return nil
}

// binaryVersion is the version the anfra binary at exe says it is. It runs
// away from any repo, so it finds no server to ask, and with the notices off,
// so it starts no background check.
func binaryVersion(ctx context.Context, exe string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "version", "--json") //nolint:gosec // our own binary
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(), envflag.NoUpdateNotifier+"=1")
	out, err := cmd.Output()
	if err != nil {
		// What a binary that won't start says first is why: a library it can't load, or its panic.
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if why, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), "\n"); why != "" {
				return "", fmt.Errorf("%w: %s", err, why)
			}
		}
		return "", err
	}
	var answer struct {
		Version string `json:"version"`
	}
	if err := jsonkit.Unmarshal(out, &answer); err != nil {
		return "", fmt.Errorf("read its version: %w", err)
	}
	return answer.Version, nil
}

// lockUpdate takes this install's update lock, or refuses while another
// process holds it: an update writes a temporary binary of a fixed name beside
// the one it replaces, which two at once would write over each other.
func lockUpdate() (unlock func(), err error) {
	if err := os.MkdirAll(home.Dir(), 0o755); err != nil { //nolint:gosec // G301: anfra's home
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(home.Dir(), "update.lock"), os.O_CREATE|os.O_RDWR, 0o644) //nolint:gosec // G302,G304: our own lock file
	if err != nil {
		return nil, err
	}
	if err := filelock.TryLock(f); err != nil {
		f.Close()
		if errors.Is(err, filelock.ErrHeld) {
			return nil, clierr.Precondition("anfra is already updating, in another process. Try again once it's done.")
		}
		return nil, err
	}
	return func() {
		filelock.Unlock(f)
		f.Close()
	}, nil
}

// CheckReplaceable refuses when the binary at exe can't be replaced by this
// user: an update writes beside it, then renames it.
func CheckReplaceable(exe string) error {
	f, err := os.CreateTemp(filepath.Dir(exe), ".anfra-write-check-*")
	if err != nil {
		return clierr.Precondition("Can't replace this anfra, in %s: %v. Update it as the user that installed it.", filepath.Dir(exe), err)
	}
	f.Close()
	return os.Remove(f.Name())
}

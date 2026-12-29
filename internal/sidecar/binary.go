package sidecar

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/shared/logkit"
)

// Unpacking's log events (docs/designs/logs.md). name is the binary's:
// anfra-canal, for canal-query and canal-lake.
var (
	eventBinaryReplaced = logkit.DefineEvent("sidecar.binary_replaced", "A sidecar's unpacked binary wasn't the one anfra embeds, so anfra unpacked it again.", "name", "path")
	eventFolderWritable = logkit.DefineEvent("sidecar.folder_writable", "Other users may be able to replace the sidecars' binaries: making their folder writable by anfra's user only failed.", "path", "error")
)

// Binary returns a path to a sidecar's executable, to ask for before each start:
// the environment variable env's, when set, or else the embedded one, which
// Unpack writes to anfra's folder. A build from source embeds nothing, so needs env.
func Binary(ctx context.Context, cfg Config, embedded *EmbeddedBinary, env string) (string, error) {
	// env wins even over an embedded binary: anfra-node's LGPL lets users run
	// a release with an anfra-node they rebuilt (its notices say how).
	if path := os.Getenv(env); path != "" {
		return path, nil
	}
	if len(embedded.data) > 0 {
		return embedded.Unpack(ctx, cfg)
	}
	return "", fmt.Errorf("this build of anfra doesn't include %[1]s. Set %[2]s to the path of %[1]s's binary", embedded.name, env)
}

// EmbeddedBinary is a sidecar's binary that a release embeds, and its file in
// anfra's folder, which the sidecar runs from
// (docs/designs/sidecar-restarts.md#keeping-the-sidecars-binary). A process has
// one for each binary.
type EmbeddedBinary struct {
	name string
	data []byte
	libs []Library

	mu      sync.Mutex // held to unpack: canal-query and canal-lake share a binary
	version string     // <name>-<hash>, set by the first Unpack
	// file is the unpacked binary, held open for its lock, which keeps another
	// anfra from deleting it. Always nil on Windows, which needs no lock.
	file *os.File
}

// Library is a shared library a sidecar's binary loads from its own folder, as
// canal loads duckdb.dll on Windows.
type Library struct {
	Name string // its file name: duckdb.dll
	Data []byte
}

// NewEmbeddedBinary is the binary name, whose contents are data: empty, in a
// build from source. libs are unpacked beside it.
func NewEmbeddedBinary(name string, data []byte, libs ...Library) *EmbeddedBinary {
	return &EmbeddedBinary{name: name, data: data, libs: libs}
}

// Unpack makes sure that the binary is in anfra's folder, and returns its path.
// Call it before each start: the file may have been deleted, or replaced, since
// the last (Config.ShouldCheckBinary). It also deletes the versions that other
// anfras unpacked and no longer use.
func (b *EmbeddedBinary) Unpack(ctx context.Context, cfg Config) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	home.RemoveLegacy()

	dir := filepath.Join(home.Dir(), "sidecars")
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: other users may run the binaries, but not replace them
		return "", unpackErr(b.name, err)
	}
	if err := denyOthersWrite(dir); err != nil {
		cfg.Log().WarnContext(ctx, "Sidecars' folder may be writable by other users", logkit.EventKey, eventFolderWritable, "path", dir, "error", err,
			"hint", "another user who can write to this folder could replace a program that anfra runs; make the folder's owner the user anfra runs as")
	}

	if b.version == "" {
		b.version = b.name + "-" + b.hash()
	}
	path, replaced, err := b.unpackInto(ctx, dir, cfg.ShouldCheckBinary)
	if err != nil {
		return "", unpackErr(b.name, err)
	}
	if replaced {
		cfg.Log().WarnContext(ctx, "Sidecar's binary was replaced", logkit.EventKey, eventBinaryReplaced, "name", b.name, "path", path,
			"hint", "the file wasn't the one anfra unpacked, so anfra unpacked it again; find out what changed it")
	}
	pruneBinaries(dir, b.name, b.version)
	return path, nil
}

// hash names the binary's version. It covers libs too, so a new library is a
// new version.
func (b *EmbeddedBinary) hash() string {
	h := sha256.New()
	h.Write(b.data)
	for _, lib := range b.libs {
		h.Write([]byte(lib.Name))
		h.Write(lib.Data)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// hasContents reports whether f holds data, or, unless shouldRead, whether it
// has data's size.
func hasContents(f *os.File, data []byte, shouldRead bool) bool {
	info, err := f.Stat()
	if err != nil || info.Size() != int64(len(data)) {
		return false
	}
	if !shouldRead {
		return true
	}
	buf := make([]byte, 1<<20)
	for off := 0; off < len(data); off += len(buf) {
		want := data[off:min(off+len(buf), len(data))]
		got := buf[:len(want)]
		if _, err := f.ReadAt(got, int64(off)); err != nil || !bytes.Equal(got, want) {
			return false
		}
	}
	return true
}

// unpackErr names the step that failed and where anfra's folder comes from,
// whichever file operation failed: the OS error already names the path, and a
// reader who can't write there (a full disk, a read-only home) may move the
// folder with ANFRA_HOME.
func unpackErr(name string, err error) error {
	return fmt.Errorf("unpack %s into anfra's folder (ANFRA_HOME): %w", name, err)
}

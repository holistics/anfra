package update

import (
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/holistics/anfra/internal/clierr"
)

// unpack is the anfra binary in r's asset, read from src as it downloads:
// gunzipped, on Linux and macOS. Windows' .zip is saved to a temporary file
// first, never held in memory (a release with its sidecars is hundreds of MB),
// since a .zip is read from its end; closing the binary removes the file.
func unpack(r *Release, src io.Reader) (io.ReadCloser, error) {
	if !strings.HasSuffix(r.AssetURL, ".zip") {
		gz, err := gzip.NewReader(src)
		if err != nil {
			return nil, fmt.Errorf("decompress %s: %w", r.Tag, err)
		}
		return gz, nil
	}
	f, err := os.CreateTemp("", "anfra-update-*")
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(f, src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return nil, clierr.Unreachablef(clierr.GitHub, err, "download %s: %v", r.Tag, err)
	}
	exe, err := unpackZip(f.Name())
	if err != nil {
		_ = os.Remove(f.Name())
		return nil, fmt.Errorf("unpack %s: %w", r.Tag, err)
	}
	return readCloser{exe, func() error { err := exe.Close(); _ = os.Remove(f.Name()); return err }}, nil
}

// unpackZip is anfra.exe, at the top of the .zip at path.
func unpackZip(path string) (io.ReadCloser, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	for _, f := range z.File {
		if f.Name == "anfra.exe" {
			exe, err := f.Open()
			if err != nil {
				_ = z.Close()
				return nil, err
			}
			return readCloser{exe, func() error { _ = exe.Close(); return z.Close() }}, nil
		}
	}
	_ = z.Close()
	return nil, errors.New("the release's .zip has no anfra.exe at its top")
}

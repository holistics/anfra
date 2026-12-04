package update

import (
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"strings"
)

// unpack is the anfra binary in the release asset at path, downloaded from
// assetURL: anfra.exe at the top of a .zip (Windows), else gzipped.
func unpack(path, assetURL string) (io.ReadCloser, error) {
	if strings.HasSuffix(assetURL, ".zip") {
		return unpackZip(path)
	}
	f, err := os.Open(path) //nolint:gosec // G304: the download Apply made
	if err != nil {
		return nil, err
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return readCloser{gz, func() error { _ = gz.Close(); return f.Close() }}, nil
}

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

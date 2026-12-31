package templates

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

// CheckTarball refuses tarball, a release of the template in dir of its
// repo, as add refuses it once fetched: over limits.tarball, what untar
// refuses, such as more entries or more bytes unpacked than it allows, or
// files that don't hash to hash, which the index lists for the release.
func CheckTarball(tarball []byte, dir, hash string) error {
	if int64(len(tarball)) > limits.tarball {
		return fmt.Errorf("the tarball is %d bytes, and add refuses one over %d bytes", len(tarball), limits.tarball)
	}
	_, files, err := untar(tarball, dir)
	switch {
	case errors.Is(err, errTooBig):
		return fmt.Errorf("the tarball unpacks to over %d bytes, and add refuses more", limits.unpacked)
	case err != nil:
		return fmt.Errorf("add refuses the tarball: %w", err)
	}
	held, err := Template{Files: files}.FilesHash()
	if err != nil {
		return fmt.Errorf("add refuses the tarball: %w", err)
	}
	if held != hash {
		return fmt.Errorf("add refuses the tarball, because its files hash to %s and the release's to %s", held, hash)
	}
	return nil
}

// releaseTarball is files, the template in dir of its repo, as a release's
// tarball holds them: as git archive writes a repo, with a global header,
// then every folder and file under one top folder.
func releaseTarball(dir string, files map[string][]byte) ([]byte, error) {
	const top = "release/"
	folders := map[string]bool{top: true}
	addFolders := func(p string) {
		for d := path.Dir(p); d != "."; d = path.Dir(d) {
			folders[top+d+"/"] = true
		}
	}
	addFolders(dir + "/x")
	for p := range files {
		addFolders(dir + "/" + p)
	}
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": strings.Repeat("0", 40)}, Format: tar.FormatPAX}); err != nil {
		return nil, err
	}
	for _, d := range slices.Sorted(maps.Keys(folders)) {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: d, Mode: 0o755}); err != nil {
			return nil, err
		}
	}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: top + dir + "/" + p, Mode: 0o644, Size: int64(len(files[p]))}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(files[p]); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

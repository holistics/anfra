package workdir

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/holistics/anfra/shared/repoformat"
)

// A text file's CRLF line breaks read as LF; a lone CR, and a binary file,
// with a zero byte or bytes that aren't UTF-8, stay as they are.
func TestAsPublished(t *testing.T) {
	binary := append([]byte("PNG\x00\r\n"), bytes.Repeat([]byte("x"), 10)...)
	lateNUL := append(bytes.Repeat([]byte("a\r\n"), 3000), 0) // past 8,000 bytes: text, by git's rule
	// A PDF's header marks it binary with bytes that aren't UTF-8, and no zero byte.
	pdf := "%PDF-1.7\r\n%\xe2\xe3\xcf\xd3\r\n1 0 obj\r\n"
	for _, c := range []struct{ name, in, want string }{
		{"crlf", "a\r\nb\r\n", "a\nb\n"},
		{"lf", "a\nb\n", "a\nb\n"},
		{"lone cr", "a\rb\r\n", "a\rb\n"},
		{"mixed", "a\r\nb\n", "a\nb\n"},
		{"binary", string(binary), string(binary)},
		{"binary without a zero byte", pdf, pdf},
		{"nul past 8,000 bytes", string(lateNUL), string(bytes.ReplaceAll(lateNUL, []byte("\r\n"), []byte("\n")))},
		{"empty", "", ""},
	} {
		if got := AsPublished([]byte(c.in)); !bytes.Equal(got, []byte(c.want)) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A folder saved with CRLF hashes as the same folder saved with LF.
func TestReadHashesAsPublished(t *testing.T) {
	if !ReadsCRLFAsLF {
		t.Skip("CRLF reads as LF on Windows only (ReadsCRLFAsLF)")
	}
	lf, crlf := t.TempDir(), t.TempDir()
	for dir, eol := range map[string]string{lf: "\n", crlf: "\r\n"} {
		path := filepath.Join(dir, "models", "a.aml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("Model a {"+eol+"}"+eol), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a, err := Read(lf)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Read(crlf)
	if err != nil {
		t.Fatal(err)
	}
	if a.Files()["models/a.aml"] != b.Files()["models/a.aml"] {
		t.Errorf("LF %s, CRLF %s: want the same blob", a.Files()["models/a.aml"], b.Files()["models/a.aml"])
	}
	content, err := b.ReadBlob(t.Context(), b.Files()["models/a.aml"])
	if err != nil || string(content) != "Model a {\n}\n" {
		t.Errorf("ReadBlob: %q, %v; want the LF content", content, err)
	}
}

// SameText knows the folder's file in the blob an org stores with CRLF line
// breaks, and in its own blob; not in another text, a binary file's, or a path
// the folder doesn't have.
func TestSameText(t *testing.T) {
	if !ReadsCRLFAsLF {
		t.Skip("CRLF reads as LF on Windows only (ReadsCRLFAsLF)")
	}
	dir := t.TempDir()
	files := map[string]string{"models/a.aml": "x\ny\n", "apps/logo.png": "PNG\x00\n1"}
	for p, c := range files {
		path := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, path, content string
		want                bool
	}{
		{"its own blob", "models/a.aml", "x\ny\n", true},
		{"its text with CRLF", "models/a.aml", "x\r\ny\r\n", true},
		{"another text with CRLF", "models/a.aml", "x\r\nY\r\n", false},
		{"a binary file's CRLF", "apps/logo.png", "PNG\x00\r\n1", false},
		{"a path the folder doesn't have", "models/b.aml", "x\ny\n", false},
	} {
		if got := tree.SameText(c.path, repoformat.BlobID([]byte(c.content))); got != c.want {
			t.Errorf("%s: SameText = %v, want %v", c.name, got, c.want)
		}
	}
}

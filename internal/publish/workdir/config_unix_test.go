//go:build unix

package workdir_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/holistics/anfra/internal/publish/workdir"
)

// The settings file edited or deleted between reading what it ignores and
// reading the files refuses the read. A pipe holds the first read until the
// file is replaced.
func TestReadRefusesAConfigThatChanges(t *testing.T) {
	for name, after := range map[string]string{"edited": "ignore: []\n", "deleted": ""} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			config := filepath.Join(dir, ".anfra", "config.yml")
			if err := os.Mkdir(filepath.Dir(config), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "draft.aml"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(config, 0o600); err != nil {
				t.Fatal(err)
			}
			replaced := make(chan error, 1)
			go func() {
				w, err := os.OpenFile(config, os.O_WRONLY, 0) // once the first read has it open
				if err == nil {
					err = os.Remove(config)
				}
				if err == nil && after != "" {
					err = os.WriteFile(config, []byte(after), 0o600)
				}
				_, _ = w.WriteString("ignore: [/draft.aml]\n")
				_ = w.Close()
				replaced <- err
			}()
			_, err := workdir.Read(dir)
			if e := <-replaced; e != nil {
				t.Fatal(e)
			}
			if err == nil || !strings.Contains(err.Error(), ".anfra/config.yml changed while anfra was reading the folder") {
				t.Errorf("err = %v", err)
			}
		})
	}
}

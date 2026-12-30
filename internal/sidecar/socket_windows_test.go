//go:build windows

package sidecar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// checkPrivate fails t unless only this user can open dir: its access list
// gives this user alone access, and takes nothing from the folder above.
func checkPrivate(t *testing.T, dir string) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	// Written by Windows too, which writes some accounts' SIDs short, such as LA
	// for the built-in Administrator.
	want, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		t.Fatal(err)
	}
	if got := sd.String(); got != want.String() {
		t.Errorf("%s's access list = %s, want %s (this user only)", dir, got, want)
	}
}

// With TMP at a folder everyone may open, as C:\Temp can be, the socket's
// folder is still this user's alone.
func TestCreateSocketPathInSharedTemp(t *testing.T) {
	shared := filepath.Join(t.TempDir(), "shared")
	sd, err := windows.SecurityDescriptorFromString("D:(A;OICI;FA;;;WD)") // Everyone: full access, passed down
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(shared, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMP", shared)

	path, err := createSocketPath("canal-query")
	if err != nil {
		t.Fatal(err)
	}
	defer removeSocket(path)
	if !strings.HasPrefix(path, shared) {
		t.Fatalf("socket %s isn't in TMP %s", path, shared)
	}
	checkPrivate(t, filepath.Dir(path))
}

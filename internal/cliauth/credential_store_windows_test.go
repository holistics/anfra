//go:build windows

package cliauth

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func currentUserSID(t *testing.T) string {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return u.User.Sid.String()
}

// setDACL gives path exactly the access list sddl (protected: nothing inherited).
func setDACL(t *testing.T, path, sddl string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
}

// save writes an inventory through the store, with its lock, as login does.
func save(t *testing.T, token string) error {
	t.Helper()
	return withCredentialLock(context.Background(), func(inv *credentialInventory, path string) error {
		inv.Entries["org"] = storedCredential{AccessToken: token}
		return saveCredentialInventory(path, inv)
	})
}

// Saving twice reads the file back and replaces it: the read must not keep it open.
func TestCredentialsSaveTwice(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	if err := save(t, "one"); err != nil {
		t.Fatal(err)
	}
	if err := save(t, "two"); err != nil {
		t.Fatal(err)
	}
}

// The saved file is this user's alone: no mode 600 on Windows, so its access list.
func TestCredentialsSavedPrivate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ANFRA_HOME", home)
	if err := save(t, "one"); err != nil {
		t.Fatal(err)
	}
	assertPrivateFile(t, filepath.Join(home, "credentials.json"))
}

// A file others can read, change, or change the access list of is refused,
// with how to fix it.
func TestCredentialsRefusedWhenShared(t *testing.T) {
	for _, c := range []struct{ name, right string }{
		{"read", "FR"},
		{"write", "FW"},
		{"change its access list", "WD"},
		{"take it over", "WO"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("ANFRA_HOME", home)
			if err := save(t, "one"); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(home, "credentials.json")
			setDACL(t, path, "D:P(A;;FA;;;"+currentUserSID(t)+")(A;;"+c.right+";;;WD)") // + Everyone (WD)
			err := save(t, "two")
			if err == nil || !strings.Contains(err.Error(), "icacls") {
				t.Errorf("got %v, want a refusal that says how to fix it with icacls", err)
			}
		})
	}
}

// The list Windows gives a file in a user's own folder (the user, SYSTEM,
// Administrators) is accepted: SYSTEM and Administrators stand where root does.
func TestCredentialsUsualListAccepted(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ANFRA_HOME", home)
	if err := save(t, "one"); err != nil {
		t.Fatal(err)
	}
	setDACL(t, filepath.Join(home, "credentials.json"), "D:P(A;;FA;;;"+currentUserSID(t)+")(A;;FA;;;SY)(A;;FA;;;BA)")
	if err := save(t, "two"); err != nil {
		t.Fatal(err)
	}
}

// Marking a refresh to recover syncs the folder, which must work on Windows.
func TestSyncCredentialDirectory(t *testing.T) {
	if err := syncCredentialDirectory(filepath.Join(t.TempDir(), "credentials.json")); err != nil {
		t.Fatal(err)
	}
}

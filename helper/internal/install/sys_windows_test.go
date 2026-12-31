//go:build windows

package install

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// HoldDir holds a folder that Windows made (ProgramData is SYSTEM's), and says
// when there is none.
func TestHoldDir(t *testing.T) {
	_, pd, err := osSys{}.ProgramDirs()
	if err != nil {
		t.Fatal(err)
	}
	release, exists, err := osSys{}.HoldDir(pd)
	if err != nil || !exists {
		t.Fatalf("%s: there %v, %v", pd, exists, err)
	}
	release()
	if _, exists, err := (osSys{}).HoldDir(filepath.Join(t.TempDir(), "none")); exists || err != nil {
		t.Errorf("a missing folder: there %v, %v", exists, err)
	}
}

// A folder opened as HoldDir opens it can't be renamed until it is closed, and
// files can be made in it meanwhile (the lock is).
func TestHeldFolderStaysInPlace(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	h, err := openDirShared(dir, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES|windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "helper.lock"), nil, 0o600); err != nil {
		t.Errorf("a file in it: %v", err)
	}
	if err := os.Rename(dir, dir+"2"); err == nil {
		t.Error("it was renamed while held")
	}
	windows.CloseHandle(h)
	if err := os.Rename(dir, dir+"2"); err != nil {
		t.Errorf("after closing it: %v", err)
	}
}

// The account the task runs as is the account itself, not the computer
// (Windows' lookup answers name before domain; reading them the other way
// round made a task for "COMPUTER\COMPUTER", which Windows refused).
func TestLookupAccountNamesTheAccount(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{u.Username, shortName(u.Username)} {
		a, err := osSys{}.LookupAccount(name)
		if err != nil {
			t.Fatalf("LookupAccount(%q): %v", name, err)
		}
		if !strings.EqualFold(a.Name, u.Username) {
			t.Errorf("LookupAccount(%q).Name = %q, want %q", name, a.Name, u.Username)
		}
	}
}

// CurrentSID is this process's own account (H1 compares it with the
// --account's SID before pairing).
func TestCurrentSIDIsThisAccount(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	sid, err := osSys{}.CurrentSID()
	if err != nil || sid == "" {
		t.Fatalf("CurrentSID = %q, %v", sid, err)
	}
	a, err := osSys{}.LookupAccount(u.Username)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(sid, a.SID) || !strings.EqualFold(sid, u.Uid) {
		t.Errorf("CurrentSID %q, account %q, user.Current %q", sid, a.SID, u.Uid)
	}
}

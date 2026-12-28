//go:build !windows

package actions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setOwner(t *testing.T, o owner) {
	t.Helper()
	old := currentOwner
	currentOwner = func() owner { return o }
	t.Cleanup(func() { currentOwner = old })
}

// mine is the real user with a group that isn't a private one.
func sharedGroupOwner() owner {
	return owner{uid: os.Getuid(), gid: os.Getgid(), name: "jo", groupName: "staff"}
}

func privateGroupOwner() owner {
	return owner{uid: os.Getuid(), gid: os.Getgid(), name: "jo", groupName: "jo"}
}

func trustScript(t *testing.T, mode os.FileMode) (dir, file string) {
	t.Helper()
	dir = t.TempDir()
	file = "go.sh"
	p := filepath.Join(dir, file)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return dir, file
}

func ignoredReason(l Listing, file string) string {
	for _, i := range l.Ignored {
		if i.File == file {
			return i.Reason
		}
	}
	return ""
}

func TestListRefusesWorldWritableFolder(t *testing.T) {
	dir, _ := trustScript(t, 0o755)
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	l, err := List(dir, "linux")
	if err != nil {
		t.Fatal(err)
	}
	want := "Other users can change the HOPS actions folder " + dir + ", so the helper won't run anything from it. Make it yours alone (for example: chmod go-w " + dir + "). Then run the script, open the tile's Edit… again, or reload Settings › HOPS helpers: HOPS looks at the folder again each time."
	if l.FolderError != want {
		t.Errorf("FolderError = %q, want %q", l.FolderError, want)
	}
	if len(l.Actions) != 0 {
		t.Errorf("Actions = %v, want none", l.Actions)
	}
}

func TestListRefusesGroupWritableScript(t *testing.T) {
	setOwner(t, sharedGroupOwner())
	dir, file := trustScript(t, 0o775)
	l, _ := List(dir, "linux")
	if l.FolderError != "" {
		t.Skip("an ancestor of the temp folder is group-writable here; fileTrusted is covered directly")
	}
	if got := ignoredReason(l, file); got != ReasonOthersCanChange {
		t.Errorf("reason = %q, Actions = %v", got, l.Actions)
	}
	if len(l.Actions) != 0 {
		t.Errorf("Actions = %v", l.Actions)
	}
}

func TestFileTrustGroupRules(t *testing.T) {
	dir, file := trustScript(t, 0o775)
	p := filepath.Join(dir, file)
	if fileTrusted(p, sharedGroupOwner()) {
		t.Error("group-writable with a shared group was trusted")
	}
	if !fileTrusted(p, privateGroupOwner()) {
		t.Error("group-writable with the user's private group was refused")
	}
	other := privateGroupOwner()
	other.gid++
	if fileTrusted(p, other) {
		t.Error("group-writable with someone else's group was trusted")
	}
}

func TestListAllowsUserPrivateGroupWrite(t *testing.T) {
	setOwner(t, privateGroupOwner())
	dir, file := trustScript(t, 0o775)
	l, _ := List(dir, "linux")
	if l.FolderError != "" || len(l.Actions) != 1 || l.Actions[0].File != file {
		t.Errorf("listing = %+v", l)
	}
}

func TestListRefusesScriptOwnedByOther(t *testing.T) {
	dir, file := trustScript(t, 0o755)
	o := privateGroupOwner()
	o.uid++
	setOwner(t, o)
	l, _ := List(dir, "linux")
	if got := ignoredReason(l, file); got != ReasonOthersCanChange {
		t.Errorf("reason = %q, listing %+v", got, l)
	}
}

func TestListChecksLinkTarget(t *testing.T) {
	dir := t.TempDir()
	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "real.sh")
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "link.sh")); err != nil {
		t.Fatal(err)
	}
	l, _ := List(dir, "linux")
	if got := ignoredReason(l, "link.sh"); got != ReasonOthersCanChange {
		t.Errorf("reason = %q, listing %+v", got, l)
	}
	if msg := FileTrust(filepath.Join(dir, "link.sh"), "linux"); !strings.Contains(msg, "Other users can change") {
		t.Errorf("FileTrust = %q", msg)
	}
}

func TestFolderTrustStickyAncestorOK(t *testing.T) {
	top := t.TempDir()
	if err := os.Chmod(top, os.ModeSticky|0o777); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(top, "actions")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FolderTrust(folder, "linux"); got != "" {
		t.Errorf("FolderTrust = %q, want fine", got)
	}
	// Without the sticky bit the same ancestor is a way in.
	if err := os.Chmod(top, 0o777); err != nil {
		t.Fatal(err)
	}
	if got := FolderTrust(folder, "linux"); got == "" {
		t.Error("a world-writable ancestor without the sticky bit was trusted")
	}
	if got := FolderTrust(folder, "windows"); got != "" {
		t.Errorf("windows: %q", got)
	}
}

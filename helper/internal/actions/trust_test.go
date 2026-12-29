//go:build !windows

package actions

import (
	"os"
	"os/user"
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
	if fileOpenTo(p, sharedGroupOwner()) == nil {
		t.Error("group-writable with a shared group was trusted")
	}
	if fileOpenTo(p, privateGroupOwner()) != nil {
		t.Error("group-writable with the user's private group was refused")
	}
	other := privateGroupOwner()
	other.gid++
	if fileOpenTo(p, other) == nil {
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

const againLater = " Then run the script, open the tile's Edit… again, or reload Settings › HOPS helpers: HOPS looks at the folder again each time."

// Task 8.35: the advice is for what is really in the way. A folder above the HOPS actions folder that others can change is named,
// and the line to type is for that folder.
func TestFolderTrustNamesTheFolderAbove(t *testing.T) {
	top := filepath.Join(t.TempDir(), "my scripts")
	folder := filepath.Join(top, "actions")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(top, 0o777); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(top)
	if err != nil {
		t.Fatal(err)
	}
	want := "Other users can change the HOPS actions folder " + folder + ", so the helper won't run anything from it: others can change " + real +
		", a folder above it. Stop that (for example: chmod go-w '" + real + "')." + againLater
	if got := FolderTrust(folder, "linux"); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	// A link to a script there: the same folder is the cause.
	target := filepath.Join(folder, "real.sh")
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link.sh")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	want = "Other users can change " + link + ", so the helper won't run it: others can change " + real +
		", a folder above it. Stop that (for example: chmod go-w '" + real + "')."
	if got := FileTrust(link, "linux"); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// What belongs to another user stays theirs to change whatever chmod go-w does, so that line isn't given: it says whose it is.
func TestFileTrustSaysWhoseItIs(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	dir, file := trustScript(t, 0o777) // and others may change it too
	setOwner(t, owner{uid: os.Getuid() + 1, gid: os.Getgid(), name: "jo", groupName: "jo"})
	p := filepath.Join(dir, file)
	want := "Other users can change " + p + ", so the helper won't run it: it belongs to " + me.Username +
		". Make it yours (for example: sudo chown jo " + p + "), or keep your scripts in a folder of your own."
	if got := FileTrust(p, "linux"); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// Each cause, in words. A test can't make a folder that belongs to someone else.
func TestTheWordsForEachCause(t *testing.T) {
	const f = "/srv/hops actions"
	folder := "Other users can change the HOPS actions folder " + f + ", so the helper won't run anything from it"
	for _, c := range []struct {
		why  openTo
		want string
	}{
		{openTo{path: f, itself: true}, folder + ". Make it yours alone (for example: chmod go-w '" + f + "')."},
		{openTo{path: f, itself: true, rootOwned: true}, folder + ". Make it yours alone (for example: sudo chmod go-w '" + f + "')."},
		{openTo{path: "/srv", rootOwned: true}, folder + ": others can change /srv, a folder above it. Stop that (for example: sudo chmod go-w /srv)."},
		{openTo{path: f, itself: true, whose: "sam", me: "jo"}, folder + ": it belongs to sam. Make it yours (for example: sudo chown jo '" + f + "'), or keep your scripts in a folder of your own."},
		{openTo{path: "/srv", whose: "sam", me: "jo"}, folder + ": /srv, a folder above it, belongs to sam. Make that folder yours (for example: sudo chown jo /srv), or keep your scripts in a folder of your own."},
		{openTo{path: f, itself: true, unknown: true}, "The HOPS helper can't find out who can change the HOPS actions folder " + f + ", so it won't run anything from it. Check that the account the helper runs as can open it, and every folder above it."},
	} {
		if got := c.why.words("the HOPS actions folder "+f, "anything from it"); got != c.want {
			t.Errorf("%+v:\n got %q\nwant %q", c.why, got, c.want)
		}
	}
}

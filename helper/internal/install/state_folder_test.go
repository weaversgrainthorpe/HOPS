package install

import (
	"errors"
	"os"
	"strings"
	"testing"
)

const (
	winState = `C:\ProgramData\HOPS helper\state`
	winNote  = `C:\ProgramData\HOPS helper\HOPS helper didn't start.txt`
	putRight = "delete that folder in File Explorer (it asks for administrator permission: click Continue). " +
		"Then, in HOPS, open Settings › HOPS helpers, find this computer, click Manage › Update the helper, " +
		"and run the command it gives here, in PowerShell opened as administrator."
	notTheOne = "The HOPS helper didn't start: its log folder " + winState + " isn't the one its install made, so it may not be safe to write there. " +
		"No remote script runs on this computer until it is put right.\nTo put it right, " + putRight
)

// installedWindows is a Windows computer with the helper installed.
func installedWindows(t *testing.T) *fakeSys {
	t.Helper()
	f := windowsBox(t)
	if _, err := Install(firstLine(), f); err != nil {
		t.Fatal(err)
	}
	return f
}

func note(f *fakeSys) string {
	b, _ := os.ReadFile(f.Local(winNote))
	return string(b)
}

// The folder the install made is held until the lock is taken.
func TestHoldStateKeepsTheInstallsFolder(t *testing.T) {
	f := installedWindows(t)
	release, err := HoldState(f, `c:\programdata\HOPS helper\state`) // Windows's names have no case
	if err != nil || f.held != 1 {
		t.Fatalf("err %v, held %d", err, f.held)
	}
	if err := release(); err != nil || f.held != 0 {
		t.Errorf("err %v, held %d", err, f.held)
	}
	if note(f) != "" {
		t.Errorf("note %q", note(f))
	}
}

// Another folder in its place (a link, or one that isn't the administrators')
// stops the start: nothing is written there, and the reason is in the settings
// folder. Its steps are true: they end with a helper that starts, and no note.
func TestHoldStateRefusesAnotherFolder(t *testing.T) {
	for _, link := range []bool{true, false} {
		f := installedWindows(t)
		other := f.Local(`C:\elsewhere`)
		os.MkdirAll(other, 0o755)
		if link {
			os.RemoveAll(f.Local(winState))
			if err := os.Symlink(other, f.Local(winState)); err != nil {
				t.Fatal(err)
			}
		} else {
			f.untrusted[winState] = true
		}
		_, err := HoldState(f, winState)
		if err == nil || err.Error() != notTheOne {
			t.Fatalf("link %v: err %v\nwant %s", link, err, notTheOne)
		}
		if n := note(f); !strings.HasSuffix(n, "Z "+strings.ReplaceAll(notTheOne, "\n", "\r\n")+"\r\nThe HOPS helper removes this file when it next starts.\r\n") {
			t.Errorf("link %v: note %q", link, n)
		}
		for _, dir := range []string{other, f.Local(winState)} {
			if left, _ := os.ReadDir(dir); len(left) != 0 {
				t.Errorf("link %v: written in %s: %v", link, dir, left)
			}
		}

		os.RemoveAll(f.Local(winState))
		delete(f.untrusted, winState)
		if _, err := Install(Options{Version: "3.2.1"}, f); err != nil {
			t.Fatal(err)
		}
		release, err := HoldState(f, winState)
		if err != nil {
			t.Fatal(err)
		}
		if err := release(); err != nil || f.exists(winNote) {
			t.Errorf("link %v: err %v, note %q", link, err, note(f))
		}
	}
}

// "Couldn't check" isn't "not the real one".
func TestHoldStateCouldntCheck(t *testing.T) {
	f := installedWindows(t)
	f.holdErr = errors.New("Access is denied.")
	_, err := HoldState(f, winState)
	want := "The HOPS helper didn't start: it couldn't check that its log folder " + winState + " is the one its install made. " +
		"No remote script runs on this computer until it can.\nRestart this computer: the helper then tries again. " +
		"If HOPS still shows this computer as offline after that, " + putRight + "\nWindows said: Access is denied."
	if err == nil || err.Error() != want {
		t.Fatalf("err %v\nwant %s", err, want)
	}
	if !strings.Contains(note(f), "it couldn't check") {
		t.Errorf("note %q", note(f))
	}
}

// A missing folder is made, as a start always did, and then checked.
func TestHoldStateMakesAMissingFolder(t *testing.T) {
	f := installedWindows(t)
	os.RemoveAll(f.Local(winState))
	release, err := HoldState(f, winState)
	if err != nil || !f.exists(winState) || f.held != 1 {
		t.Fatalf("err %v, there %v, held %d", err, f.exists(winState), f.held)
	}
	release()

	os.RemoveAll(f.Local(winState))
	f.untrusted[winState] = true // what is there once it is made isn't the administrators'
	if _, err := HoldState(f, winState); err == nil || err.Error() != notTheOne {
		t.Errorf("err %v", err)
	}
}

// Without the note, the message says that too.
func TestHoldStateSaysWhenItCantWriteTheNote(t *testing.T) {
	f := installedWindows(t)
	f.untrusted[winState] = true
	os.MkdirAll(f.Local(winNote+`\in the way`), 0o755)
	_, err := HoldState(f, winState)
	if err == nil || !strings.HasPrefix(err.Error(), notTheOne+"\nThis couldn't be written in "+winNote+": ") {
		t.Errorf("err %v", err)
	}
}

// A run by hand with a folder of its own, and every other system, are left
// alone.
func TestHoldStateOnlyTheWindowsService(t *testing.T) {
	f := installedWindows(t)
	f.untrusted[winState], f.untrusted[`C:\Users\jo\try`] = true, true
	if release, err := HoldState(f, `C:\Users\jo\try`); err != nil || release() != nil || f.held != 0 {
		t.Errorf("by hand: %v", err)
	}
	for _, goos := range []string{"linux", "darwin"} {
		f := newFake(t, goos)
		f.untrusted["/var/lib/hops-helper"] = true
		if release, err := HoldState(f, "/var/lib/hops-helper"); err != nil || release() != nil {
			t.Errorf("%s: %v", goos, err)
		}
	}
}

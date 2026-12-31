package install

// The log folder's check at each start on Windows. No build tag: only opening
// the folder (Sys.HoldDir) needs Windows.

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/utcstamp"
)

// stateNote, in the settings folder, says why the helper didn't start: its
// log can't, as it is in the folder that isn't trusted. The account can't
// change the settings folder, which is the one above the log's.
const stateNote = "HOPS helper didn't start.txt"

const (
	stateUntrustedText = "The HOPS helper didn't start: its log folder %s isn't the one its install made, so it may not be safe to write there. " +
		"No remote script runs on this computer until it is put right.\nTo put it right, " + statePutRight
	stateUncheckedText = "The HOPS helper didn't start: it couldn't check that its log folder %s is the one its install made. " +
		"No remote script runs on this computer until it can.\nRestart this computer: the helper then tries again. " +
		"If HOPS still shows this computer as offline after that, " + statePutRight + "\nWindows said: %v"
	// An install makes a missing log folder, and refuses one it can't trust.
	statePutRight = "delete that folder in File Explorer (it asks for administrator permission: click Continue). " +
		"Then, in HOPS, open Settings › HOPS helpers, find this computer, click Manage › Update the helper, " +
		"and run the command it gives here, in PowerShell opened as administrator."
)

// HoldState checks, on Windows, that the installed service's log folder is
// still a real folder of the administrators', as the install checks it
// (Sys.HoldDir), before the helper writes there with the rights it has. It
// is held until release, which the caller calls once the lock in it is taken.
// A missing one is made first, as a start always did.
//
// stateDir tells the service from a run by hand: only the service is given the
// folder the install made. Any other folder is the person's own, and isn't
// checked.
//
// The error is for the person, and is in stateNote too; release removes that.
func HoldState(sys Sys, stateDir string) (release func() error, err error) {
	if sys.GOOS() != "windows" {
		return func() error { return nil }, nil
	}
	lay, err := layoutFor("windows", sys)
	if err != nil {
		return nil, fmt.Errorf(stateUncheckedText, stateDir, err)
	}
	if !strings.EqualFold(stateDir, lay.StateDir) {
		return func() error { return nil }, nil
	}
	note := sys.Local(joinPath("windows", lay.SettingsDir, stateNote))
	letGo, exists, err := sys.HoldDir(lay.StateDir)
	if err == nil && !exists {
		if err = os.MkdirAll(sys.Local(lay.StateDir), 0o700); err == nil {
			letGo, exists, err = sys.HoldDir(lay.StateDir)
		}
		if err == nil && !exists {
			err = errors.New("the folder isn't there")
		}
	}
	if err != nil {
		msg := fmt.Sprintf(stateUncheckedText, lay.StateDir, err)
		if errors.Is(err, ErrUntrusted) {
			msg = fmt.Sprintf(stateUntrustedText, lay.StateDir)
		}
		text := utcstamp.Line(time.Now()) + " " + msg + "\nThe HOPS helper removes this file when it next starts.\n"
		if werr := writeFileAtomic(note, []byte(strings.ReplaceAll(text, "\n", "\r\n")), 0o600); werr != nil {
			msg += fmt.Sprintf("\nThis couldn't be written in %s: %v", joinPath("windows", lay.SettingsDir, stateNote), werr)
		}
		return nil, errors.New(msg)
	}
	return func() error {
		letGo()
		if err := os.Remove(note); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("Couldn't delete %s, which is about an earlier start: this one worked. Delete that file yourself. (%w)", note, err)
		}
		return nil
	}, nil
}

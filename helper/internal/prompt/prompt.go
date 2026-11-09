// Package prompt asks the person at this computer: Allow or Deny a HOPS
// address, choose the HOPS actions folder, and open that folder.
//
// Windows uses native dialogs through syscall (no CGO). Linux uses zenity,
// then kdialog, and where neither works, the helper's own page on
// 127.0.0.1, opened in the browser with xdg-open.
package prompt

import (
	"errors"
	"fmt"
	"os"
)

// Asker is what the local API needs from the person at the computer.
type Asker interface {
	// AskAllow asks whether HOPS at origin may use the helper. A clear
	// answer is (true, nil) or (false, nil); err means nobody could be asked.
	AskAllow(origin string) (bool, error)
	// ChooseFolder shows a folder chooser starting at start. It returns
	// ErrCancelled if the person cancels.
	ChooseFolder(start string) (string, error)
	// OpenFolder opens path in the file manager.
	OpenFolder(path string) error
}

// ErrCancelled is ChooseFolder's result when the person cancels.
var ErrCancelled = errors.New("cancelled")

// Wording shown to the person. Sentence case, UK spelling.
const (
	Title       = "HOPS helper"
	FolderTitle = "Choose the HOPS actions folder"
	AllowLabel  = "Allow"
	DenyLabel   = "Deny"
)

// AllowText is the Allow-to-connect question.
func AllowText(origin string) string {
	return "Allow HOPS at " + origin + " to run the scripts in your HOPS actions folder on this computer?"
}

// checkFolder refuses an unset or missing folder before trying to open it,
// so the person is told why rather than seeing nothing happen.
func checkFolder(path string) error {
	if path == "" {
		return errors.New("No HOPS actions folder is set")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("The HOPS actions folder %s can't be opened: %w", path, err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("The HOPS actions folder %s isn't a folder", path)
	}
	return nil
}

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
	"strings"
	"time"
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

// AnswerTime is how long any dialog or page waits for an answer. Then it is
// closed and the request fails with ErrNoAnswer, so a dialog nobody saw
// (behind a window, on another workspace) never holds the helper up.
const AnswerTime = 2 * time.Minute

// ErrNoAnswer is the result when nobody answered within AnswerTime.
var ErrNoAnswer = errors.New("No answer came within 2 minutes.")

// CouldNotAsk means no way of asking worked: every dialog tool (and the
// helper's page, where there is one) failed to show. It is never read as a
// Deny or a Cancel.
type CouldNotAsk struct {
	What  string   // "the Allow step", "the folder chooser"
	Tried []string // the ways tried, for Public
	Errs  []error  // why each failed
}

func (e *CouldNotAsk) Error() string {
	if len(e.Errs) == 0 {
		return e.Public()
	}
	return e.Public() + " " + errors.Join(e.Errs...).Error()
}

func (e *CouldNotAsk) Unwrap() []error { return e.Errs }

// Public is the wording safe to show to any website: what was tried, with
// no local error text.
func (e *CouldNotAsk) Public() string {
	if len(e.Tried) == 0 {
		return fmt.Sprintf("The HOPS helper couldn't show %s on this computer.", e.What)
	}
	return fmt.Sprintf("The HOPS helper couldn't show %s on this computer (tried %s).", e.What, strings.Join(e.Tried, ", "))
}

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

// ResponsibilityText goes with every Allow question: the scripts are the
// person's, and HOPS takes no part in what they do (Jonathan, 2026-11-09).
const ResponsibilityText = "The scripts in that folder are yours. HOPS only runs them and shows what they print. " +
	"What a script does, and that it is safe, correct and robust, is the responsibility of whoever wrote it."

// AllowMessage is the whole Allow step's text where there is one text
// (zenity, kdialog, the message box): the question, then the responsibility.
func AllowMessage(origin string) string {
	return AllowText(origin) + "\n\n" + ResponsibilityText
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

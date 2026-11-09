//go:build !linux && !windows

package prompt

import (
	"errors"
	"os/exec"
)

// macOS and other systems are not 3.2 targets. This keeps the helper
// building there: the page prompt is the only way to ask.

// New returns a page-only Asker.
func New(pages *Pages) Asker { return otherAsker{pages} }

// PageOpener opens a page prompt in the browser.
func PageOpener(url string) error { return exec.Command(opener(), url).Run() }

// Notify does nothing more: the caller has written msg to standard error.
func Notify(msg string) {}

func opener() string {
	if _, err := exec.LookPath("open"); err == nil {
		return "open"
	}
	return "xdg-open"
}

type otherAsker struct{ pages *Pages }

func (o otherAsker) AskAllow(origin string) (bool, error) {
	if o.pages == nil {
		return false, errors.New("no way to show the Allow step on this computer")
	}
	return o.pages.AskAllow(origin)
}

func (o otherAsker) ChooseFolder(start string) (string, error) {
	if o.pages == nil {
		return "", errors.New("no way to show a folder chooser on this computer")
	}
	return o.pages.ChooseFolder(start)
}

func (o otherAsker) OpenFolder(path string) error {
	if err := checkFolder(path); err != nil {
		return err
	}
	return exec.Command(opener(), path).Run()
}

// Tell does nothing more: the caller has printed msg.
func Tell(msg string) error { return nil }

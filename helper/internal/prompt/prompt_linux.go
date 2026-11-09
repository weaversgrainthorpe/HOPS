//go:build linux

package prompt

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// New returns the Asker for this computer. pages is the fallback page
// prompt, served by the local API under PagePrefix.
func New(pages *Pages) Asker {
	return &linuxAsker{pages: pages, lookPath: exec.LookPath, getenv: os.Getenv}
}

// PageOpener opens a page prompt in the browser.
func PageOpener(url string) error { return runOpener("xdg-open", url) }

type linuxAsker struct {
	pages    *Pages
	lookPath func(string) (string, error)
	getenv   func(string) string
}

// toolResult is how a dialog tool ended: code 0 (yes/OK) or 1 (no/cancel/
// closed), and what it printed.
type toolResult struct {
	code int // 0 or 1; anything else is a failure
	out  string
}

// dialog runs a dialog tool and returns its exit code 0 (yes/OK) or 1
// (no/cancel/closed). Any other end is an error, so the next way is tried.
func (l *linuxAsker) dialog(name string, args ...string) (toolResult, error) {
	path, err := l.lookPath(name)
	if err != nil {
		return toolResult{}, err
	}
	var out, errb bytes.Buffer
	cmd := exec.Command(path, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return toolResult{0, out.String()}, nil
	case errors.As(err, &ee) && ee.ExitCode() == 1:
		return toolResult{1, out.String()}, nil
	default:
		return toolResult{}, fmt.Errorf("%s failed: %v %s", name, err, strings.TrimSpace(errb.String()))
	}
}

// hasDisplay: zenity and kdialog need a graphical session.
func (l *linuxAsker) hasDisplay() bool {
	return l.getenv("DISPLAY") != "" || l.getenv("WAYLAND_DISPLAY") != ""
}

func (l *linuxAsker) AskAllow(origin string) (bool, error) {
	text := AllowText(origin)
	var errs []error
	if l.hasDisplay() {
		for _, try := range []struct {
			name string
			args []string
		}{
			{"zenity", []string{"--question", "--title=" + Title, "--text=" + text, "--ok-label=" + AllowLabel,
				"--cancel-label=" + DenyLabel, "--no-markup", "--width=420"}},
			{"kdialog", []string{"--title", Title, "--yes-label", AllowLabel, "--no-label", DenyLabel, "--yesno", text}},
		} {
			res, err := l.dialog(try.name, try.args...)
			if err == nil {
				return res.code == 0, nil
			}
			if !errors.Is(err, exec.ErrNotFound) {
				errs = append(errs, err)
			}
		}
	}
	if l.pages == nil {
		return false, joinOr(errs, "no way to show the Allow step on this computer")
	}
	ok, err := l.pages.AskAllow(origin)
	if err != nil {
		return false, errors.Join(append(errs, err)...)
	}
	return ok, nil
}

func (l *linuxAsker) ChooseFolder(start string) (string, error) {
	if start == "" {
		start, _ = os.UserHomeDir()
	}
	var errs []error
	if l.hasDisplay() {
		for _, try := range []struct {
			name string
			args []string
		}{
			{"zenity", []string{"--file-selection", "--directory", "--title=" + FolderTitle, "--filename=" + strings.TrimSuffix(start, "/") + "/"}},
			{"kdialog", []string{"--title", FolderTitle, "--getexistingdirectory", start}},
		} {
			res, err := l.dialog(try.name, try.args...)
			if err == nil {
				if res.code == 1 {
					return "", ErrCancelled
				}
				dir := strings.TrimRight(res.out, "\r\n")
				if dir == "" {
					return "", fmt.Errorf("%s gave no folder", try.name)
				}
				return dir, nil
			}
			if !errors.Is(err, exec.ErrNotFound) {
				errs = append(errs, err)
			}
		}
	}
	if l.pages == nil {
		return "", joinOr(errs, "no way to show a folder chooser on this computer")
	}
	dir, err := l.pages.ChooseFolder(start)
	if err != nil && !errors.Is(err, ErrCancelled) {
		return "", errors.Join(append(errs, err)...)
	}
	return dir, err
}

func (l *linuxAsker) OpenFolder(path string) error {
	if err := checkFolder(path); err != nil {
		return err
	}
	opener, err := l.lookPath("xdg-open")
	if err != nil {
		return fmt.Errorf("xdg-open isn't available to open the folder: %w", err)
	}
	return runOpener(opener, path)
}

// runOpener runs an opener like xdg-open and reports a failure with its
// output. xdg-open hands over to the file manager or browser and returns.
func runOpener(opener, arg string) error {
	cmd := exec.Command(opener, arg)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: %w", opener, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s %s failed: %v %s", opener, arg, err, strings.TrimSpace(out.String()))
		}
		return nil
	case <-time.After(15 * time.Second):
		return nil // still running: it opened something and stayed attached
	}
}

func joinOr(errs []error, fallback string) error {
	if len(errs) == 0 {
		return errors.New(fallback)
	}
	return errors.Join(errs...)
}

// Notify does nothing more on Linux: the caller has already written msg to
// standard error, which the terminal or the service log shows.
func Notify(msg string) {}

//go:build linux

package prompt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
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

// Notify does nothing more on Linux: the caller has already written msg to
// standard error, which the terminal or the service log shows.
func Notify(msg string) {}

type linuxAsker struct {
	pages    *Pages
	lookPath func(string) (string, error)
	getenv   func(string) string
	limit    time.Duration // 0 means AnswerTime
}

// toolResult is how a dialog tool ended: code 0 (yes/OK) or 1 (no/cancel/
// closed), and what it printed.
type toolResult struct {
	code int
	out  string
}

// displayErrors are what GTK and Qt print when they can't show a window.
// GTK then exits 1, the same code as Deny or Cancel.
var displayErrors = []string{
	"cannot open display",
	"could not connect to display",
	"failed to open display",
	"unable to open display",
	"could not load the qt platform plugin",
}

// quickExit: an exit 1 this fast, with something on stderr, was no person
// answering.
const quickExit = 300 * time.Millisecond

func (l *linuxAsker) answerTime() time.Duration {
	if l.limit > 0 {
		return l.limit
	}
	return AnswerTime
}

// dialog runs a dialog tool. It returns code 0 (yes/OK) or 1 (no/cancel/
// closed) only when a person answered; a tool that could not show its window
// is an error, so the next way is tried. At the deadline (the time limit of
// the whole chain of ways to ask) the tool is killed and the result is
// ErrNoAnswer.
func (l *linuxAsker) dialog(deadline time.Time, name string, args ...string) (toolResult, error) {
	path, err := l.lookPath(name)
	if err != nil {
		return toolResult{}, err
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	cmd.WaitDelay = time.Second
	start := time.Now()
	err = cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return toolResult{}, ErrNoAnswer
	}
	stderr := strings.TrimSpace(errb.String())
	var ee *exec.ExitError
	switch {
	case err == nil:
		return toolResult{0, out.String()}, nil
	case errors.As(err, &ee) && ee.ExitCode() == 1 && !cantShow(stderr, time.Since(start)):
		return toolResult{1, out.String()}, nil
	default:
		return toolResult{}, fmt.Errorf("%s couldn't show its window: %v %s", name, err, stderr)
	}
}

func cantShow(stderr string, took time.Duration) bool {
	s := strings.ToLower(stderr)
	for _, m := range displayErrors {
		if strings.Contains(s, m) {
			return true
		}
	}
	return took < quickExit && stderr != ""
}

// hasDisplay: zenity and kdialog need a graphical session.
func (l *linuxAsker) hasDisplay() bool {
	return l.getenv("DISPLAY") != "" || l.getenv("WAYLAND_DISPLAY") != ""
}

type tryTool struct {
	name string
	args []string
}

// ask tries each tool in turn, all within one time limit that ends at
// deadline (the page fallback gets only what is left of it). It returns the
// first real answer, or ErrNoAnswer, or a *CouldNotAsk listing every
// failure. A failure is logged as it happens, so it is never silent even
// when a later way works.
func (l *linuxAsker) ask(deadline time.Time, what string, tools []tryTool) (toolResult, string, *CouldNotAsk) {
	cna := &CouldNotAsk{What: what}
	if !l.hasDisplay() {
		cna.Errs = append(cna.Errs, errors.New("no graphical display (DISPLAY and WAYLAND_DISPLAY are unset)"))
		return toolResult{}, "", cna
	}
	for _, t := range tools {
		res, err := l.dialog(deadline, t.name, t.args...)
		if errors.Is(err, exec.ErrNotFound) {
			continue
		}
		cna.Tried = append(cna.Tried, t.name)
		if err == nil || errors.Is(err, ErrNoAnswer) {
			if err != nil {
				return toolResult{}, t.name, &CouldNotAsk{What: what, Errs: []error{ErrNoAnswer}}
			}
			return res, t.name, nil
		}
		log.Printf("HOPS helper: %v; trying the next way to show %s", err, what)
		cna.Errs = append(cna.Errs, err)
	}
	return toolResult{}, "", cna
}

// fromPage falls back to the helper's page, keeping earlier failures.
func fromPage(cna *CouldNotAsk, err error) error {
	if err == nil || errors.Is(err, ErrNoAnswer) || errors.Is(err, ErrCancelled) {
		return err
	}
	cna.Tried = append(cna.Tried, "the helper's page")
	cna.Errs = append(cna.Errs, err)
	return cna
}

func noAnswer(cna *CouldNotAsk) bool {
	return cna != nil && len(cna.Errs) == 1 && errors.Is(cna.Errs[0], ErrNoAnswer)
}

func (l *linuxAsker) AskAllow(origin string) (bool, error) {
	text := AllowMessage(origin)
	deadline := time.Now().Add(l.answerTime())
	res, _, cna := l.ask(deadline, "the Allow step", []tryTool{
		{"zenity", []string{"--question", "--title=" + Title, "--text=" + text, "--ok-label=" + AllowLabel,
			"--cancel-label=" + DenyLabel, "--no-markup", "--width=420"}},
		{"kdialog", []string{"--title", Title, "--yes-label", AllowLabel, "--no-label", DenyLabel, "--yesno", text}},
	})
	if cna == nil {
		return res.code == 0, nil
	}
	if noAnswer(cna) {
		return false, ErrNoAnswer
	}
	if l.pages == nil {
		return false, cna
	}
	ok, err := l.pages.askAllowBy(origin, deadline)
	return ok, fromPage(cna, err)
}

func (l *linuxAsker) ChooseFolder(start string) (string, error) {
	if start == "" {
		start, _ = os.UserHomeDir()
	}
	deadline := time.Now().Add(l.answerTime())
	res, name, cna := l.ask(deadline, "the folder chooser", []tryTool{
		{"zenity", []string{"--file-selection", "--directory", "--title=" + FolderTitle, "--filename=" + strings.TrimSuffix(start, "/") + "/"}},
		{"kdialog", []string{"--title", FolderTitle, "--getexistingdirectory", start}},
	})
	if cna == nil {
		if res.code == 1 {
			return "", ErrCancelled
		}
		dir := strings.TrimRight(res.out, "\r\n")
		if dir == "" {
			return "", fmt.Errorf("%s gave no folder", name)
		}
		return dir, nil
	}
	if noAnswer(cna) {
		return "", ErrNoAnswer
	}
	if l.pages == nil {
		return "", cna
	}
	dir, err := l.pages.chooseFolderBy(start, deadline)
	return dir, fromPage(cna, err)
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

// Tell shows msg as a desktop notification, when notify-send is there. The
// caller has printed msg on the terminal too; an error says why the
// notification didn't show.
func Tell(msg string) error {
	path, err := exec.LookPath("notify-send")
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, Title, msg).CombinedOutput()
	if err != nil {
		return fmt.Errorf("notify-send: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

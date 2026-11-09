package prompt

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeTools makes a folder of fake dialog programs. Each records its
// arguments, one per line, in <name>.args, prints out and exits with code.
func fakeTools(t *testing.T, tools map[string]tool) (dir string) {
	t.Helper()
	dir = t.TempDir()
	for name, b := range tools {
		body := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\000' \"$a\"; done > \"" + filepath.Join(dir, name+".args") +
			"\"\n" + b.pre + "\nprintf '%s' '" + b.out + "'\nprintf '%s' '" + b.stderr + "' >&2\nexit " + strconv.Itoa(b.code) + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func asker(dir string, display bool, pages *Pages) *linuxAsker {
	return &linuxAsker{
		pages: pages,
		lookPath: func(name string) (string, error) {
			p := filepath.Join(dir, name)
			if _, err := os.Stat(p); err != nil {
				return "", exec.ErrNotFound
			}
			return p, nil
		},
		getenv: func(k string) string {
			if display && k == "DISPLAY" {
				return ":0"
			}
			return ""
		},
	}
}

func args(t *testing.T, dir, name string) []string {
	b, err := os.ReadFile(filepath.Join(dir, name+".args"))
	if err != nil {
		t.Fatalf("%s was not run: %v", name, err)
	}
	// NUL-separated, so an argument holding a newline stays whole.
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
}

type tool struct {
	out    string
	code   int
	stderr string
	pre    string // shell run first, e.g. "sleep 1"
}

func TestZenityAllowDeny(t *testing.T) {
	for code, want := range map[int]bool{0: true, 1: false} {
		dir := fakeTools(t, map[string]tool{"zenity": {code: code}})
		ok, err := asker(dir, true, nil).AskAllow("http://hops.lan")
		if err != nil || ok != want {
			t.Errorf("exit %d: %v %v", code, ok, err)
		}
		a := strings.Join(args(t, dir, "zenity"), "|")
		for _, w := range []string{"--question", "--text=" + AllowMessage("http://hops.lan"), "--ok-label=Allow", "--cancel-label=Deny", "--no-markup", "--title=HOPS helper"} {
			if !strings.Contains(a, w) {
				t.Errorf("zenity args %q lack %q", a, w)
			}
		}
	}
}

func TestBrokenZenityFallsBackToKdialog(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"zenity": {code: 255}, "kdialog": {code: 0}})
	ok, err := asker(dir, true, nil).AskAllow("http://hops.lan")
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	a := args(t, dir, "kdialog")
	if strings.Join(a, "|") != "--title|HOPS helper|--yes-label|Allow|--no-label|Deny|--yesno|"+AllowMessage("http://hops.lan") {
		t.Errorf("kdialog args %q", a)
	}
}

func TestNoDialogToolUsesPage(t *testing.T) {
	for _, c := range []struct {
		name    string
		tools   map[string]tool
		display bool
	}{
		{"no tools", map[string]tool{}, true},
		{"no display", map[string]tool{"zenity": {code: 0}}, false},
	} {
		opened := make(chan string, 1)
		p := NewPages(func(u string) error { opened <- u; return nil })
		p.SetBase("http://127.0.0.1:47821")
		dir := fakeTools(t, c.tools)
		go asker(dir, c.display, p).AskAllow("http://hops.lan")
		u := <-opened
		if !strings.HasPrefix(u, "http://127.0.0.1:47821/v1/ui/") {
			t.Errorf("%s: opened %q", c.name, u)
		}
	}
}

func TestAllFailIsAnError(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"zenity": {code: 255}})
	p := NewPages(func(string) error { return errors.New("no browser") })
	p.SetBase("http://127.0.0.1:47821")
	_, err := asker(dir, true, p).AskAllow("http://hops.lan")
	if err == nil || !strings.Contains(err.Error(), "zenity") || !strings.Contains(err.Error(), "no browser") {
		t.Errorf("err = %v", err)
	}
}

func TestZenityChooseFolder(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"zenity": {out: "/home/jo/HOPS actions\n"}})
	got, err := asker(dir, true, nil).ChooseFolder("/home/jo")
	if err != nil || got != "/home/jo/HOPS actions" {
		t.Fatalf("%q %v", got, err)
	}
	a := strings.Join(args(t, dir, "zenity"), "|")
	if !strings.Contains(a, "--file-selection|--directory") || !strings.Contains(a, "--filename=/home/jo/") {
		t.Errorf("args %q", a)
	}

	dir = fakeTools(t, map[string]tool{"zenity": {code: 1}})
	if _, err := asker(dir, true, nil).ChooseFolder("/home/jo"); !errors.Is(err, ErrCancelled) {
		t.Errorf("cancel: %v", err)
	}
}

func TestKdialogChooseFolder(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"kdialog": {out: "/srv/acts\n"}})
	got, err := asker(dir, true, nil).ChooseFolder("/srv")
	if err != nil || got != "/srv/acts" {
		t.Fatalf("%q %v", got, err)
	}
	if a := args(t, dir, "kdialog"); strings.Join(a, "|") != "--title|"+FolderTitle+"|--getexistingdirectory|/srv" {
		t.Errorf("args %q", a)
	}
}

func TestOpenFolder(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"xdg-open": {code: 0}})
	target := t.TempDir()
	if err := asker(dir, true, nil).OpenFolder(target); err != nil {
		t.Fatal(err)
	}
	if a := args(t, dir, "xdg-open"); len(a) != 1 || a[0] != target {
		t.Errorf("args %q", a)
	}
	if err := asker(dir, true, nil).OpenFolder(filepath.Join(target, "gone")); err == nil {
		t.Error("opening a missing folder succeeded")
	}
	broken := fakeTools(t, map[string]tool{"xdg-open": {code: 3}})
	if err := asker(broken, true, nil).OpenFolder(target); err == nil {
		t.Error("a failing xdg-open was not reported")
	}
	if err := asker(t.TempDir(), true, nil).OpenFolder(target); err == nil || !strings.Contains(err.Error(), "xdg-open") {
		t.Errorf("no xdg-open: %v", err)
	}
}

// I3: GTK exits 1 when it can't open the display. That is not a Deny or a
// Cancel: the next way of asking is tried, and the failure is kept.
func TestDisplayFailureIsNotAnAnswer(t *testing.T) {
	for _, stderr := range []string{
		"(zenity:123): Gtk-WARNING **: cannot open display: :0",
		"qt.qpa.xcb: could not connect to display :0",
	} {
		dir := fakeTools(t, map[string]tool{
			"zenity":  {code: 1, stderr: stderr},
			"kdialog": {code: 1, stderr: stderr},
		})
		opened := make(chan string, 1)
		p := NewPages(func(u string) error { opened <- u; return nil })
		p.SetBase("http://127.0.0.1:47821")
		done := make(chan error, 1)
		go func() { _, err := asker(dir, true, p).AskAllow("http://hops.lan"); done <- err }()
		select {
		case <-opened: // fell back to the page
		case err := <-done:
			t.Fatalf("%q read as an answer (err %v), not a failure", stderr, err)
		case <-time.After(5 * time.Second):
			t.Fatal("no fallback")
		}

		// With no page either, the error says what went wrong.
		_, err := asker(dir, true, nil).AskAllow("http://hops.lan")
		var cna *CouldNotAsk
		if !errors.As(err, &cna) || !strings.Contains(err.Error(), "display") || !strings.Contains(cna.Public(), "zenity") {
			t.Errorf("err = %v", err)
		}
		if _, err := asker(dir, true, nil).ChooseFolder("/srv"); err == nil || errors.Is(err, ErrCancelled) {
			t.Errorf("choose: display failure read as cancel: %v", err)
		}
	}
}

// I4: a dialog left unanswered is closed at the time limit and says so,
// rather than holding everything up.
func TestDialogTimeLimit(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"zenity": {pre: "sleep 30"}})
	a := asker(dir, true, nil)
	a.limit = 300 * time.Millisecond
	start := time.Now()
	_, err := a.AskAllow("http://hops.lan")
	if !errors.Is(err, ErrNoAnswer) {
		t.Errorf("err = %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
}

// N1: the whole chain of ways to ask shares one time limit, so a slow
// failing tool can't hand the page a fresh two minutes and outlast the API.
func TestChainSharesOneTimeLimit(t *testing.T) {
	dir := fakeTools(t, map[string]tool{
		"zenity":  {pre: "sleep 0.25", code: 2},
		"kdialog": {pre: "sleep 0.1", code: 2},
	})
	pages := NewPages(func(string) error { return nil })
	pages.SetBase("http://127.0.0.1:47821")
	pages.wait = 3 * time.Second
	a := asker(dir, true, pages)
	a.limit = 500 * time.Millisecond
	start := time.Now()
	_, err := a.AskAllow("http://hops.lan")
	if !errors.Is(err, ErrNoAnswer) {
		t.Errorf("err = %v, want ErrNoAnswer", err)
	}
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Errorf("the chain took %v; the page should get only the time left of the 500ms limit", d)
	}
	start = time.Now()
	_, err = a.ChooseFolder(t.TempDir())
	if !errors.Is(err, ErrNoAnswer) {
		t.Errorf("choose: err = %v, want ErrNoAnswer", err)
	}
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Errorf("choose: the chain took %v", d)
	}
}

// Tell shows the installer's message as a desktop notification too, for a
// download started from a file manager with no terminal to read.
func TestTellUsesNotifySend(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"notify-send": {}})
	t.Setenv("PATH", dir)
	if err := Tell("done"); err != nil {
		t.Fatal(err)
	}
	if a := args(t, dir, "notify-send"); strings.Join(a, "|") != "HOPS helper|done" {
		t.Errorf("notify-send args %q", a)
	}
	broken := fakeTools(t, map[string]tool{"notify-send": {code: 1, stderr: "no bus"}})
	t.Setenv("PATH", broken)
	if err := Tell("done"); err == nil || !strings.Contains(err.Error(), "no bus") {
		t.Errorf("a failing notify-send gave %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := Tell("done"); err != nil {
		t.Errorf("no notify-send should be fine (the terminal has the message): %v", err)
	}
}

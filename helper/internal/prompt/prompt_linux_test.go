package prompt

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeTools makes a folder of fake dialog programs. Each records its
// arguments, one per line, in <name>.args, prints out and exits with code.
func fakeTools(t *testing.T, tools map[string]struct {
	out  string
	code int
}) (dir string) {
	t.Helper()
	dir = t.TempDir()
	for name, b := range tools {
		body := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > \"" + filepath.Join(dir, name+".args") +
			"\"\nprintf '%s' '" + b.out + "'\nexit " + strconv.Itoa(b.code) + "\n"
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
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

type tool = struct {
	out  string
	code int
}

func TestZenityAllowDeny(t *testing.T) {
	for code, want := range map[int]bool{0: true, 1: false} {
		dir := fakeTools(t, map[string]tool{"zenity": {"", code}})
		ok, err := asker(dir, true, nil).AskAllow("http://hops.lan")
		if err != nil || ok != want {
			t.Errorf("exit %d: %v %v", code, ok, err)
		}
		a := strings.Join(args(t, dir, "zenity"), "|")
		for _, w := range []string{"--question", "--text=" + AllowText("http://hops.lan"), "--ok-label=Allow", "--cancel-label=Deny", "--no-markup", "--title=HOPS helper"} {
			if !strings.Contains(a, w) {
				t.Errorf("zenity args %q lack %q", a, w)
			}
		}
	}
}

func TestBrokenZenityFallsBackToKdialog(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"zenity": {"", 255}, "kdialog": {"", 0}})
	ok, err := asker(dir, true, nil).AskAllow("http://hops.lan")
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	a := args(t, dir, "kdialog")
	if strings.Join(a, "|") != "--title|HOPS helper|--yes-label|Allow|--no-label|Deny|--yesno|"+AllowText("http://hops.lan") {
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
		{"no display", map[string]tool{"zenity": {"", 0}}, false},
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
	dir := fakeTools(t, map[string]tool{"zenity": {"", 255}})
	p := NewPages(func(string) error { return errors.New("no browser") })
	p.SetBase("http://127.0.0.1:47821")
	_, err := asker(dir, true, p).AskAllow("http://hops.lan")
	if err == nil || !strings.Contains(err.Error(), "zenity") || !strings.Contains(err.Error(), "no browser") {
		t.Errorf("err = %v", err)
	}
}

func TestZenityChooseFolder(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"zenity": {"/home/jo/HOPS actions\n", 0}})
	got, err := asker(dir, true, nil).ChooseFolder("/home/jo")
	if err != nil || got != "/home/jo/HOPS actions" {
		t.Fatalf("%q %v", got, err)
	}
	a := strings.Join(args(t, dir, "zenity"), "|")
	if !strings.Contains(a, "--file-selection|--directory") || !strings.Contains(a, "--filename=/home/jo/") {
		t.Errorf("args %q", a)
	}

	dir = fakeTools(t, map[string]tool{"zenity": {"", 1}})
	if _, err := asker(dir, true, nil).ChooseFolder("/home/jo"); !errors.Is(err, ErrCancelled) {
		t.Errorf("cancel: %v", err)
	}
}

func TestKdialogChooseFolder(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"kdialog": {"/srv/acts\n", 0}})
	got, err := asker(dir, true, nil).ChooseFolder("/srv")
	if err != nil || got != "/srv/acts" {
		t.Fatalf("%q %v", got, err)
	}
	if a := args(t, dir, "kdialog"); strings.Join(a, "|") != "--title|"+FolderTitle+"|--getexistingdirectory|/srv" {
		t.Errorf("args %q", a)
	}
}

func TestOpenFolder(t *testing.T) {
	dir := fakeTools(t, map[string]tool{"xdg-open": {"", 0}})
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
	broken := fakeTools(t, map[string]tool{"xdg-open": {"", 3}})
	if err := asker(broken, true, nil).OpenFolder(target); err == nil {
		t.Error("a failing xdg-open was not reported")
	}
	if err := asker(t.TempDir(), true, nil).OpenFolder(target); err == nil || !strings.Contains(err.Error(), "xdg-open") {
		t.Errorf("no xdg-open: %v", err)
	}
}

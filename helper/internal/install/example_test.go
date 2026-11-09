package install

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The responsibility wording every example carries (Jonathan, 2026-11-09).
var exampleMustSay = []string{
	"Scripts in this folder are yours.",
	"HOPS only runs them and shows what they print.",
	"is the responsibility of whoever wrote it",
	"safe, correct and robust",
}

func TestExampleScriptPerOS(t *testing.T) {
	win := exampleScript("windows")
	if win.Name != "Example - say hello.bat" {
		t.Errorf("Windows name %q", win.Name)
	}
	if !strings.Contains(win.Body, "\r\n") || strings.Contains(strings.ReplaceAll(win.Body, "\r\n", ""), "\n") {
		t.Error("the Windows example must use CRLF line ends only")
	}
	for _, w := range append([]string{"@echo off", "echo Hello from the HOPS helper on %COMPUTERNAME%.",
		"echo This is an example. Delete it, or copy it to make your own.", "exit /b 0"}, exampleMustSay...) {
		if !strings.Contains(win.Body, w) {
			t.Errorf("Windows example lacks %q:\n%s", w, win.Body)
		}
	}
	lin := exampleScript("linux")
	if lin.Name != "example-say-hello.sh" || lin.Mode != 0o755 {
		t.Errorf("Linux name %q mode %v", lin.Name, lin.Mode)
	}
	if !strings.HasPrefix(lin.Body, "#!/bin/sh\n") || strings.Contains(lin.Body, "\r") {
		t.Errorf("Linux example must start with #!/bin/sh and use LF:\n%s", lin.Body)
	}
	for _, w := range exampleMustSay {
		if !strings.Contains(lin.Body, w) {
			t.Errorf("Linux example lacks %q:\n%s", w, lin.Body)
		}
	}
}

// The Linux example really prints its two lines and exits 0.
func TestLinuxExampleRuns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	p := filepath.Join(t.TempDir(), "example-say-hello.sh")
	ex := exampleScript("linux")
	if err := os.WriteFile(p, []byte(ex.Body), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(p).Output()
	if err != nil {
		t.Fatalf("exit: %v", err)
	}
	host, _ := exec.Command("uname", "-n").Output()
	want := "Hello from the HOPS helper on " + strings.TrimSpace(string(host)) + ".\n" +
		"This is an example. Delete it, or copy it to make your own.\n"
	if string(out) != want {
		t.Errorf("printed %q, want %q", out, want)
	}
}

// prepareFolder makes the folder and writes the example in a new folder
// (or when asked), never over the person's own file; a failed write is
// reported, not fatal. The pending note records it for the next install.
func TestPrepareFolderAndPending(t *testing.T) {
	id := func(p string) string { return p }
	folder := filepath.Join(t.TempDir(), "a", "HOPS actions")
	p := filepath.Join(folder, exampleScript(runtime.GOOS).Name)

	fr, err := prepareFolder(runtime.GOOS, id, folder, false, nil)
	if err != nil || !fr.Made || fr.Example != p || fr.ExampleErr != "" {
		t.Fatalf("%+v %v", fr, err)
	}
	if b, _ := os.ReadFile(p); string(b) != exampleScript(runtime.GOOS).Body {
		t.Errorf("example body %q", b)
	}
	// An existing folder gets none unless asked; the person's file is kept.
	os.Remove(p)
	if fr, _ := prepareFolder(runtime.GOOS, id, folder, false, nil); fr.Made || fr.Example != "" {
		t.Errorf("existing folder: %+v", fr)
	}
	mine := []byte("echo mine\n")
	os.WriteFile(p, mine, 0o644)
	if fr, _ := prepareFolder(runtime.GOOS, id, folder, true, nil); fr.Example != "" {
		t.Errorf("over the person's file: %+v", fr)
	}
	if b, _ := os.ReadFile(p); string(b) != string(mine) {
		t.Errorf("the person's file was touched: %q", b)
	}
	// A failed write is reported in ExampleErr.
	os.Remove(p)
	old := writeExample
	writeExample = func(dir string, ex example) (string, error) { return "", errors.New("sync lock") }
	t.Cleanup(func() { writeExample = old })
	if fr, err := prepareFolder(runtime.GOOS, id, folder, true, nil); err != nil || fr.ExampleErr != "sync lock" {
		t.Errorf("%+v %v", fr, err)
	}
	// A file where the folder should be is an error.
	file := filepath.Join(t.TempDir(), "f")
	os.WriteFile(file, nil, 0o644)
	if _, err := prepareFolder(runtime.GOOS, id, file, false, nil); err == nil {
		t.Error("a file taken for a folder")
	}

	x := examples{goos: runtime.GOOS, local: id, configDir: t.TempDir()}
	w := x.failed(folder, "sync lock")
	if !strings.Contains(w, p) || !strings.Contains(w, "sync lock") {
		t.Errorf("warning %q", w)
	}
	if f, ok := x.pendingExample(); !ok || f != folder {
		t.Errorf("pending = %q %v", f, ok)
	}
	x.dropPending()
	if _, ok := x.pendingExample(); ok {
		t.Error("still pending")
	}
}

// The internal account-folder command does the same and prints JSON.
func TestRunAccountFolder(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "HOPS actions")
	var out, errOut strings.Builder
	if code := RunAccountFolder([]string{"--folder", folder, "--example=false"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	var fr FolderResult
	if err := json.Unmarshal([]byte(out.String()), &fr); err != nil || !fr.Made || fr.Example == "" {
		t.Errorf("%q: %+v %v", out.String(), fr, err)
	}
	if code := RunAccountFolder(nil, &out, &errOut); code != 2 {
		t.Errorf("no folder: exit %d", code)
	}
}

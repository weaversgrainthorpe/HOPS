package install

import (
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

// putExample writes the example, never over the person's own file, and on
// a failed write warns with the file and the error and records the retry.
func TestPutExample(t *testing.T) {
	x := examples{goos: runtime.GOOS, local: func(p string) string { return p },
		configDir: filepath.Join(t.TempDir(), "hops-helper")}
	folder := t.TempDir()
	p := filepath.Join(folder, exampleScript(runtime.GOOS).Name)

	var res Result
	x.putExample(folder, &res)
	if res.Example != p || res.Warning != "" {
		t.Fatalf("Example %q Warning %q", res.Example, res.Warning)
	}
	if b, _ := os.ReadFile(p); string(b) != exampleScript(runtime.GOOS).Body {
		t.Errorf("example body %q", b)
	}

	// A file of that name already there is the person's: kept as it is.
	mine := []byte("echo mine\n")
	os.WriteFile(p, mine, 0o644)
	res = Result{}
	x.putExample(folder, &res)
	if b, _ := os.ReadFile(p); string(b) != string(mine) || res.Example != "" {
		t.Errorf("the person's file was touched: %q (Example %q)", b, res.Example)
	}

	// A failed write warns and is recorded for a retry.
	os.Remove(p)
	old := writeExample
	writeExample = func(dir string, ex example) (string, error) { return "", errors.New("sync lock") }
	t.Cleanup(func() { writeExample = old })
	res = Result{}
	x.putExample(folder, &res)
	if !strings.Contains(res.Warning, p) || !strings.Contains(res.Warning, "sync lock") || res.Example != "" {
		t.Errorf("Warning %q Example %q", res.Warning, res.Example)
	}
	if f, ok := x.pendingExample(); !ok || f != folder {
		t.Errorf("pending = %q %v", f, ok)
	}
	// The retry writes it and drops the record.
	writeExample = old
	res = Result{}
	x.putExample(folder, &res)
	if res.Example != p {
		t.Errorf("retry: Example %q Warning %q", res.Example, res.Warning)
	}
	if _, ok := x.pendingExample(); ok {
		t.Error("the pending record was kept after the retry")
	}
}

package install

import (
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

func examplePath(f *fakeSys) string {
	return filepath.Join(f.folder, exampleScript(runtime.GOOS).Name)
}

// A first install makes the folder and puts the example in it.
func TestFirstInstallAddsTheExample(t *testing.T) {
	in, f := setup(t)
	res, err := in.Install()
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(examplePath(f))
	if err != nil {
		t.Fatalf("no example after a first install: %v", err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o755 {
		t.Errorf("example mode %v, want 0755 (runnable)", st.Mode().Perm())
	}
	if b, _ := os.ReadFile(examplePath(f)); string(b) != exampleScript(runtime.GOOS).Body {
		t.Errorf("example body %q", b)
	}
	if res.Example != examplePath(f) {
		t.Errorf("Result.Example = %q", res.Example)
	}
}

// An upgrade never puts back an example the person deleted.
func TestUpgradeDoesNotRecreateTheExample(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(examplePath(f)); err != nil {
		t.Fatal(err)
	}
	f.version, in.Version = "3.2.1", "3.2.1"
	res, err := in.Install()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(examplePath(f)); err == nil || res.Example != "" {
		t.Errorf("an upgrade made the example again (%q)", res.Example)
	}
}

// A folder that is already there (the person made it, or kept it through an
// uninstall) is theirs: no example is added, and a file of that name is never
// overwritten.
func TestExistingFolderGetsNoExample(t *testing.T) {
	in, f := setup(t)
	if err := os.MkdirAll(f.folder, 0o755); err != nil {
		t.Fatal(err)
	}
	mine := []byte("echo mine\n")
	if err := os.WriteFile(examplePath(f), mine, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := in.Install()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(examplePath(f)); string(b) != string(mine) {
		t.Errorf("the person's file was overwritten: %q", b)
	}
	if res.Example != "" {
		t.Errorf("Result.Example = %q for an existing folder", res.Example)
	}

	// And an empty folder that is already there stays empty.
	in2, f2 := setup(t)
	if err := os.MkdirAll(f2.folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := in2.Install(); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(f2.folder); len(ents) != 0 {
		t.Errorf("an existing empty folder got %d files", len(ents))
	}
}

// A failure writing the example is reported, never skipped silently.
func TestExampleWriteFailureIsReported(t *testing.T) {
	in, _ := setup(t)
	old := writeExample
	writeExample = func(dir string, ex example) (string, error) {
		return "", os.ErrPermission
	}
	t.Cleanup(func() { writeExample = old })
	_, err := in.Install()
	if err == nil || !strings.Contains(err.Error(), "example script") {
		t.Fatalf("err = %v, want it to name the example script", err)
	}
}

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

// A failure writing the example doesn't stop the install: the folder stays,
// the person is warned (naming the file and the error), and the attempt is
// recorded as pending so the next run of the download tries again.
func TestExampleWriteFailureWarnsAndIsRetried(t *testing.T) {
	in, f := setup(t)
	old := writeExample
	writeExample = func(dir string, ex example) (string, error) {
		return "", errors.New("sync lock")
	}
	t.Cleanup(func() { writeExample = old })
	res, err := in.Install()
	if err != nil {
		t.Fatalf("the install failed: %v", err)
	}
	if st, err := os.Stat(f.folder); err != nil || !st.IsDir() {
		t.Fatalf("the folder didn't stay: %v", err)
	}
	if !strings.Contains(res.Warning, examplePath(f)) || !strings.Contains(res.Warning, "sync lock") {
		t.Errorf("Warning = %q, want the file and the error", res.Warning)
	}
	if res.Example != "" {
		t.Errorf("Result.Example = %q after a failed write", res.Example)
	}

	// The next run (an upgrade: the folder is no longer new) writes it.
	writeExample = old
	f.version, in.Version = "3.2.1", "3.2.1"
	res, err = in.Install()
	if err != nil {
		t.Fatal(err)
	}
	if res.Example != examplePath(f) || res.Warning != "" {
		t.Errorf("retry: Example %q Warning %q", res.Example, res.Warning)
	}
	if _, err := os.Stat(examplePath(f)); err != nil {
		t.Fatalf("retry didn't write the example: %v", err)
	}

	// Done: a later run doesn't put back an example the person deleted.
	os.Remove(examplePath(f))
	f.version, in.Version = "3.2.2", "3.2.2"
	if res, err := in.Install(); err != nil || res.Example != "" {
		t.Fatalf("a third run made the example again: %q %v", res.Example, err)
	}
	if _, err := os.Stat(examplePath(f)); err == nil {
		t.Error("the deleted example came back")
	}
}

// A pending example is never written over a file the person has put there
// meanwhile, and the retry is then done with.
func TestPendingExampleNeverOverwrites(t *testing.T) {
	in, f := setup(t)
	old := writeExample
	writeExample = func(dir string, ex example) (string, error) { return "", errors.New("denied") }
	t.Cleanup(func() { writeExample = old })
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	writeExample = old
	mine := []byte("echo mine\n")
	os.WriteFile(examplePath(f), mine, 0o644)
	f.version, in.Version = "3.2.1", "3.2.1"
	res, err := in.Install()
	if err != nil || res.Example != "" || res.Warning != "" {
		t.Fatalf("retry over the person's file: %q %q %v", res.Example, res.Warning, err)
	}
	if b, _ := os.ReadFile(examplePath(f)); string(b) != string(mine) {
		t.Errorf("overwritten: %q", b)
	}
	os.Remove(examplePath(f))
	f.version, in.Version = "3.2.2", "3.2.2"
	if res, _ := in.Install(); res.Example != "" {
		t.Error("the retry wasn't finished with")
	}
}

// Uninstall removes the pending record with the helper's other files.
func TestUninstallRemovesThePendingExampleRecord(t *testing.T) {
	in, f := setup(t)
	old := writeExample
	writeExample = func(dir string, ex example) (string, error) { return "", errors.New("denied") }
	t.Cleanup(func() { writeExample = old })
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.configDir, pendingExampleFile)); err != nil {
		t.Fatalf("no pending record: %v", err)
	}
	if _, err := in.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.configDir, pendingExampleFile)); err == nil {
		t.Error("uninstall left the pending record")
	}
}

// A pending example whose folder the person has since removed is dropped:
// no warning, and the folder isn't made again.
func TestPendingExampleForARemovedFolderIsDropped(t *testing.T) {
	in, f := setup(t)
	old := writeExample
	writeExample = func(dir string, ex example) (string, error) { return "", errors.New("denied") }
	t.Cleanup(func() { writeExample = old })
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	writeExample = old
	os.RemoveAll(f.folder)
	f.version, in.Version = "3.2.1", "3.2.1"
	res, err := in.Install()
	if err != nil || res.Warning != "" || res.Example != "" {
		t.Fatalf("got %q %q %v", res.Example, res.Warning, err)
	}
	if _, err := os.Stat(f.folder); err == nil {
		t.Error("the removed folder was made again")
	}
	if _, err := os.Stat(filepath.Join(f.configDir, pendingExampleFile)); err == nil {
		t.Error("the pending record was kept")
	}
}

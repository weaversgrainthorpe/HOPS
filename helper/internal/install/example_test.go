package install

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The responsibility wording every example carries (Jonathan, 2026-11-09).
var exampleMustSay = []string{
	"Scripts in this folder are yours.",
	"HOPS only runs them and shows what they print.",
	"is the responsibility of whoever wrote it",
	"safe, correct and robust",
}

func starterFileNames(goos string) []string {
	var names []string
	for _, ex := range starterScripts(goos) {
		names = append(names, ex.Name)
	}
	return names
}

// The same four starters on every system, by the same base names; sh
// scripts on Linux and macOS, .bat or .ps1 with CRLF on Windows; each with
// the header, ASCII only.
func TestStarterScriptsPerOS(t *testing.T) {
	want := map[string][]string{
		"linux":   {"example-say-hello.sh", "example-system-info.sh", "example-slow-count.sh", "example-fails.sh"},
		"darwin":  {"example-say-hello.sh", "example-system-info.sh", "example-slow-count.sh", "example-fails.sh"},
		"windows": {"example-say-hello.bat", "example-system-info.ps1", "example-slow-count.ps1", "example-fails.bat"},
	}
	for goos, names := range want {
		if got := starterFileNames(goos); !reflect.DeepEqual(got, names) {
			t.Errorf("%s names %q, want %q", goos, got, names)
		}
		for _, ex := range starterScripts(goos) {
			for i := 0; i < len(ex.Body); i++ {
				if ex.Body[i] > 0x7e || ex.Body[i] < 0x20 && ex.Body[i] != '\n' && ex.Body[i] != '\r' {
					t.Errorf("%s %s: not plain ASCII at %d (%q)", goos, ex.Name, i, ex.Body[i])
					break
				}
			}
			for _, w := range exampleMustSay {
				if !strings.Contains(ex.Body, w) {
					t.Errorf("%s %s lacks %q:\n%s", goos, ex.Name, w, ex.Body)
				}
			}
			if goos == "windows" {
				if ex.Mode != 0o644 || !strings.HasSuffix(ex.Body, "\r\n") ||
					strings.Contains(strings.ReplaceAll(ex.Body, "\r\n", ""), "\n") || strings.Contains(strings.ReplaceAll(ex.Body, "\r\n", ""), "\r") {
					t.Errorf("%s: mode %v, or not CRLF line ends only", ex.Name, ex.Mode)
				}
				first := "# An example HOPS script.\r\n"
				if strings.HasSuffix(ex.Name, ".bat") {
					first = "@echo off\r\nrem An example HOPS script.\r\n"
				}
				if !strings.HasPrefix(ex.Body, first) {
					t.Errorf("%s doesn't start with its header:\n%s", ex.Name, ex.Body)
				}
				continue
			}
			if ex.Mode != 0o755 || !strings.HasPrefix(ex.Body, "#!/bin/sh\n# An example HOPS script.\n") || strings.Contains(ex.Body, "\r") {
				t.Errorf("%s %s: mode %v, or not #!/bin/sh, header and LF:\n%s", goos, ex.Name, ex.Mode, ex.Body)
			}
		}
	}
	win := map[string]string{}
	for _, ex := range starterScripts("windows") {
		win[ex.Name] = ex.Body
	}
	for name, ws := range map[string][]string{
		"example-say-hello.bat":   {"%COMPUTERNAME%", "whoami", "setlocal EnableDelayedExpansion", "running as !ME!.", "exit /b 0"},
		"example-system-info.ps1": {"$env:COMPUTERNAME", "Win32_OperatingSystem", "LastBootUpTime", "$env:SystemDrive", "FreeSpace"},
		"example-slow-count.ps1":  {"$i -le 10", "Start-Sleep -Seconds 1"},
		"example-fails.bat":       {"\r\n>&2 echo Error: this example always fails, to show what a failed run looks like.\r\n", "exit /b 3"},
	} {
		for _, w := range ws {
			if !strings.Contains(win[name], w) {
				t.Errorf("%s lacks %q:\n%s", name, w, win[name])
			}
		}
	}
}

// The sh starters really run (here, on Linux): what each prints, how it
// ends, and that slow-count takes its time.
func TestUnixStartersRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	dir := t.TempDir()
	for _, ex := range starterScripts(runtime.GOOS) {
		if _, err := writeExample(dir, ex); err != nil {
			t.Fatal(err)
		}
	}
	run := func(t *testing.T, name string) (string, string, int, time.Duration) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, filepath.Join(dir, name))
		var out, errOut strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errOut
		start := time.Now()
		err := cmd.Run()
		took := time.Since(start)
		if ctx.Err() != nil {
			t.Fatalf("%s ran past 15 s", name)
		}
		code := 0
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out.String(), errOut.String(), code, took
	}
	host, _ := exec.Command("uname", "-n").Output()
	me, _ := exec.Command("id", "-un").Output()

	t.Run("say-hello", func(t *testing.T) {
		t.Parallel()
		out, errOut, code, _ := run(t, "example-say-hello.sh")
		want := "Hello from the HOPS helper on " + strings.TrimSpace(string(host)) + ", running as " + strings.TrimSpace(string(me)) + ".\n" +
			"This is an example. Delete it, or copy it to make your own.\n"
		if out != want || errOut != "" || code != 0 {
			t.Errorf("printed %q (stderr %q, exit %d), want %q", out, errOut, code, want)
		}
	})
	t.Run("system-info", func(t *testing.T) {
		t.Parallel()
		out, errOut, code, _ := run(t, "example-system-info.sh")
		if code != 0 || errOut != "" {
			t.Errorf("exit %d, stderr %q", code, errOut)
		}
		for _, w := range []string{"Computer: " + strings.TrimSpace(string(host)) + "\n", "System: ", "Uptime: ",
			"Free disk space on the main disk (/):\n", "Avail"} {
			if !strings.Contains(out, w) {
				t.Errorf("lacks %q:\n%s", w, out)
			}
		}
		if strings.Contains(out, "System: \n") || strings.Contains(out, "System:  (") || strings.Contains(out, "Uptime: \n") {
			t.Errorf("no system name or uptime:\n%s", out)
		}
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "Uptime:") && strings.Contains(l, "  ") {
				t.Errorf("loose spaces in %q", l)
			}
		}
	})
	t.Run("slow-count", func(t *testing.T) {
		t.Parallel()
		out, errOut, code, took := run(t, "example-slow-count.sh")
		want := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\nDone.\n"
		if out != want || errOut != "" || code != 0 {
			t.Errorf("printed %q (stderr %q, exit %d), want %q", out, errOut, code, want)
		}
		if took < 8*time.Second {
			t.Errorf("took %v, want about one second a number", took)
		}
	})
	t.Run("fails", func(t *testing.T) {
		t.Parallel()
		out, errOut, code, _ := run(t, "example-fails.sh")
		if code != 3 || !strings.HasPrefix(errOut, "Error: ") || out != "Starting a run that fails on purpose.\n" {
			t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
		}
	})
}

// prepareFolder writes all four starters in a new folder, only the named
// retries in one already there, never over the person's own file; a failed
// write is reported per file, not fatal, and the others are still written.
// The pending note records only the failed ones for the next install.
func TestPrepareFolderAndPending(t *testing.T) {
	id := func(p string) string { return p }
	folder := filepath.Join(t.TempDir(), "a", "HOPS actions")
	path := func(name string) string { return filepath.Join(folder, name) }
	all := starterFileNames(runtime.GOOS)

	fr, err := prepareFolder(runtime.GOOS, id, folder, nil, nil)
	if err != nil || !fr.Made || len(fr.Examples) != 4 || fr.ExampleErrs != nil {
		t.Fatalf("%+v %v", fr, err)
	}
	for i, ex := range starterScripts(runtime.GOOS) {
		if fr.Examples[i] != path(ex.Name) {
			t.Errorf("example %d is %s", i, fr.Examples[i])
		}
		st, err := os.Stat(path(ex.Name))
		if b, _ := os.ReadFile(path(ex.Name)); err != nil || string(b) != ex.Body || runtime.GOOS != "windows" && st.Mode().Perm() != 0o755 {
			t.Errorf("%s: %v %q", ex.Name, err, b)
		}
	}
	// An existing folder gets none unless asked; deleted ones stay deleted.
	for _, n := range all {
		os.Remove(path(n))
	}
	if fr, _ := prepareFolder(runtime.GOOS, id, folder, nil, nil); fr.Made || fr.Examples != nil {
		t.Errorf("existing folder: %+v", fr)
	}
	// A retry writes only the named ones, and never over the person's file.
	mine := []byte("echo mine\n")
	os.WriteFile(path(all[0]), mine, 0o644)
	fr, _ = prepareFolder(runtime.GOOS, id, folder, []string{all[0], all[2], "not-a-starter.sh"}, nil)
	if !reflect.DeepEqual(fr.Examples, []string{path(all[2])}) || fr.ExampleErrs != nil {
		t.Errorf("retry: %+v", fr)
	}
	if b, _ := os.ReadFile(path(all[0])); string(b) != string(mine) {
		t.Errorf("the person's file was touched: %q", b)
	}
	for _, n := range []string{all[1], all[3], "not-a-starter.sh"} {
		if _, err := os.Lstat(path(n)); err == nil {
			t.Errorf("%s written without being asked", n)
		}
	}
	// One failed write is reported; the others are still written.
	os.RemoveAll(folder)
	old := writeExample
	writeExample = func(dir string, ex example) (string, error) {
		if ex.Name == all[1] {
			return "", errors.New("sync lock")
		}
		return old(dir, ex)
	}
	t.Cleanup(func() { writeExample = old })
	fr, err = prepareFolder(runtime.GOOS, id, folder, nil, nil)
	if err != nil || !fr.Made || len(fr.Examples) != 3 || !reflect.DeepEqual(fr.ExampleErrs, []ExampleErr{{Name: all[1], Err: "sync lock"}}) {
		t.Errorf("%+v %v", fr, err)
	}
	writeExample = old
	// A file where the folder should be is an error.
	file := filepath.Join(t.TempDir(), "f")
	os.WriteFile(file, nil, 0o644)
	if _, err := prepareFolder(runtime.GOOS, id, file, nil, nil); err == nil {
		t.Error("a file taken for a folder")
	}

	x := examples{goos: runtime.GOOS, local: id, configDir: t.TempDir()}
	w := x.failed(folder, []ExampleErr{{Name: all[1], Err: "sync lock"}, {Name: all[3], Err: "disk full"}})
	for _, s := range []string{path(all[1]) + " couldn't be written: sync lock.", path(all[3]) + " couldn't be written: disk full.", "Run the install line again"} {
		if !strings.Contains(w, s) {
			t.Errorf("warning %q lacks %q", w, s)
		}
	}
	if f, names, ok, _ := x.pendingExample(); !ok || f != folder || !reflect.DeepEqual(names, []string{all[1], all[3]}) {
		t.Errorf("pending = %q %q %v", f, names, ok)
	}
	x.dropPending()
	if _, _, ok, err := x.pendingExample(); ok || err != nil {
		t.Errorf("still pending, or %v", err)
	}
	// A note naming no files means all of them.
	os.WriteFile(x.record(), []byte(`{"folder":"/f"}`), 0o600)
	if _, names, ok, err := x.pendingExample(); !ok || err != nil || !reflect.DeepEqual(names, all) {
		t.Errorf("pending = %q %v %v", names, ok, err)
	}
	// A note that can't be read is told, not taken for none, and removed.
	for _, bad := range []string{"{not json", `{"names":["a.sh"]}`} {
		os.WriteFile(x.record(), []byte(bad), 0o600)
		_, _, ok, err := x.pendingExample()
		if ok || err == nil || !strings.Contains(err.Error(), x.record()) || !strings.Contains(err.Error(), "none is retried") {
			t.Errorf("%s: %v %v", bad, ok, err)
		}
		if _, err := os.Stat(x.record()); err == nil {
			t.Errorf("%s: the bad note is kept", bad)
		}
	}
}

// The internal account-folder command does the same and prints JSON.
func TestRunAccountFolder(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "HOPS actions")
	var out, errOut strings.Builder
	if code := RunAccountFolder([]string{"--folder", folder, "--retry="}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	var fr FolderResult
	if err := json.Unmarshal([]byte(out.String()), &fr); err != nil || !fr.Made || len(fr.Examples) != 4 {
		t.Errorf("%q: %+v %v", out.String(), fr, err)
	}
	all := starterFileNames(runtime.GOOS)
	os.Remove(filepath.Join(folder, all[0]))
	os.Remove(filepath.Join(folder, all[3]))
	out.Reset()
	if code := RunAccountFolder(accountFolderArgs(folder, []string{all[0], all[3]})[1:], &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	fr = FolderResult{}
	if err := json.Unmarshal([]byte(out.String()), &fr); err != nil || fr.Made ||
		!reflect.DeepEqual(fr.Examples, []string{filepath.Join(folder, all[0]), filepath.Join(folder, all[3])}) {
		t.Errorf("retry %q: %+v %v", out.String(), fr, err)
	}
	// A failed write reaches the parent, by name, through the child's JSON.
	old := writeExample
	writeExample = func(string, example) (string, error) { return "", errors.New("sync lock") }
	t.Cleanup(func() { writeExample = old })
	os.Remove(filepath.Join(folder, all[2]))
	cmd := exec.Command(os.Args[0], "-test.run=^TestAccountFolderChild$")
	cmd.Env = append(os.Environ(), "HOPS_TEST_CHILD_FOLDER="+folder, "HOPS_TEST_CHILD_RETRY="+all[2])
	fr, err := runAccountFolder(cmd)
	if err != nil || !reflect.DeepEqual(fr.ExampleErrs, []ExampleErr{{Name: all[2], Err: "sync lock"}}) || fr.Examples != nil {
		t.Errorf("child: %+v %v", fr, err)
	}
	if code := RunAccountFolder(nil, &out, &errOut); code != 2 {
		t.Errorf("no folder: exit %d", code)
	}
}

// TestAccountFolderChild is the account-folder child of TestRunAccountFolder,
// run in its own process with every example write failing.
func TestAccountFolderChild(t *testing.T) {
	folder := os.Getenv("HOPS_TEST_CHILD_FOLDER")
	if folder == "" {
		t.Skip("only as a child")
	}
	writeExample = func(string, example) (string, error) { return "", errors.New("sync lock") }
	os.Exit(RunAccountFolder(accountFolderArgs(folder, []string{os.Getenv("HOPS_TEST_CHILD_RETRY")})[1:], os.Stdout, os.Stderr))
}

//go:build !windows

package hopsfind

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A unit folder that can't be read is said, never taken for one with no services.
func TestFindDataUnreadableUnitFolder(t *testing.T) {
	looked := func(units string) string {
		return strings.Join(Search{UnitDirs: []string{units}}.DataFolders().Looked, "\n")
	}

	notAFolder := filepath.Join(t.TempDir(), "units")
	if err := os.WriteFile(notAFolder, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := looked(notAFolder); !strings.Contains(got, notAFolder+": couldn't read the folder (not a directory)") {
		t.Errorf("looked: %s", got)
	}

	if os.Geteuid() != 0 { // root can read any folder
		units := t.TempDir()
		if err := os.Chmod(units, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(units, 0o700) })
		if got := looked(units); !strings.Contains(got, units+": couldn't read the folder (permission denied)") {
			t.Errorf("looked: %s", got)
		}
	}
}

// A pipe put where a program or a service file was is never waited on: root's search would hang for ever.
func TestAPipeIsNotWaitedOn(t *testing.T) {
	units := t.TempDir()
	pipe := filepath.Join(units, "hops.service")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if f, err := openAtOnce(pipe); err != nil {
			t.Error(err)
		} else {
			f.Close()
		}
		if hops, err := IsHOPS(pipe); hops || err != nil {
			t.Errorf("IsHOPS: %v, %v", hops, err)
		}
		r := Search{UnitDirs: []string{units}}.Installs("")
		if len(r.Blocked) != 1 || !strings.Contains(r.Blocked[0], pipe+": couldn't read it (not a regular file)") {
			t.Errorf("blocked %q", r.Blocked)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("it waits for the pipe")
	}
}

// A service turned off with "systemctl mask" is a link to /dev/null: nothing to read, and nothing wrong.
func TestInstalls_MaskedService(t *testing.T) {
	c := newComputer(t)
	c.link(os.DevNull, filepath.Join(c.units, "hops.service"))
	r := c.s.Installs("")
	expect(t, r)
	if looked := strings.Join(r.Looked, "\n"); strings.Contains(looked, "hops.service") {
		t.Errorf("looked %q", looked)
	}
}

// Every folder systemd reads services from, in its order: "systemd-analyze unit-paths".
func TestDefaultUnitFolders(t *testing.T) {
	if runtime.GOOS != "linux" {
		return // the others have no systemd
	}
	want := []string{"/etc/systemd/system.control", "/run/systemd/system.control", "/run/systemd/transient", "/run/systemd/generator.early",
		"/etc/systemd/system", "/etc/systemd/system.attached", "/run/systemd/system", "/run/systemd/system.attached", "/run/systemd/generator",
		"/usr/local/lib/systemd/system", "/lib/systemd/system", "/usr/lib/systemd/system", "/run/systemd/generator.late"}
	if got := Default().UnitDirs; !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// A systemd that doesn't answer in time is said so, never as the signal that ended the wait; its list of every service
// gets longer than the rest, as a small computer needs it.
func TestAskSystemctl(t *testing.T) {
	if _, err := askSystemctl("/bin/sh", 0, "-c", "true"); err == nil || err.Error() != "systemd took too long to answer" {
		t.Errorf("no time left: %v", err)
	}
	if out, err := askSystemctl("/bin/sh", time.Minute, "-c", "echo hops.service"); err != nil || string(out) != "hops.service\n" {
		t.Errorf("an answer: %q, %v", out, err)
	}
	if _, err := askSystemctl("/bin/sh", time.Minute, "-c", "exit 1"); err == nil || err.Error() != "exit status 1" {
		t.Errorf("a refusal: %v", err)
	}
	if list, other := systemctlLimit("list-unit-files"), systemctlLimit("cat"); list != 30*time.Second || other != 5*time.Second {
		t.Errorf("limits %v and %v", list, other)
	}
}

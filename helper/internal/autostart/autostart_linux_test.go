package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeSystemctl puts a systemctl on PATH that records each call's arguments
// (one call per line in calls.log) and answers is-active with graphical.
func fakeSystemctl(t *testing.T, graphical string) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls.log")
	script := "#!/bin/sh\necho \"$*\" >> \"" + log + "\"\n" +
		"case \"$*\" in *is-active*) echo " + graphical + "; [ " + graphical + " = active ] || exit 3;; esac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return log
}

func tempHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	return home
}

func calls(t *testing.T, log string) string {
	b, _ := os.ReadFile(log)
	return string(b)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestAutostartLinuxWritesUnitOrDesktop(t *testing.T) {
	exe := "/home/jo smith/.local/bin/hops-helper"

	t.Run("systemd user session", func(t *testing.T) {
		home := tempHome(t)
		log := fakeSystemctl(t, "active")
		unit := filepath.Join(home, ".config/systemd/user/hops-helper.service")
		desktop := filepath.Join(home, ".config/autostart/hops-helper.desktop")
		if err := Enable(exe); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(unit)
		if err != nil {
			t.Fatalf("no unit written: %v", err)
		}
		for _, w := range []string{
			"ExecStart=\"/home/jo smith/.local/bin/hops-helper\"\n",
			"WantedBy=graphical-session.target\n",
			"PartOf=graphical-session.target\n",
			"Restart=on-failure\n",
		} {
			if !strings.Contains(string(b), w) {
				t.Errorf("unit lacks %q:\n%s", w, b)
			}
		}
		if exists(desktop) {
			t.Error("a desktop file was written as well as the unit")
		}
		c := calls(t, log)
		for _, w := range []string{"--user daemon-reload", "--user enable hops-helper.service"} {
			if !strings.Contains(c, w+"\n") {
				t.Errorf("systemctl calls %q lack %q", c, w)
			}
		}
		if err := Start(exe); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(calls(t, log), "--user restart hops-helper.service\n") {
			t.Errorf("Start didn't restart the unit: %q", calls(t, log))
		}
		if h := LogHint(); !strings.Contains(h, "journalctl --user -u hops-helper") {
			t.Errorf("log hint %q", h)
		}
		if err := Disable(); err != nil {
			t.Fatal(err)
		}
		if exists(unit) {
			t.Error("Disable left the unit")
		}
		if !strings.Contains(calls(t, log), "--user disable hops-helper.service\n") {
			t.Errorf("Disable didn't disable the unit: %q", calls(t, log))
		}
	})

	t.Run("no graphical session target: XDG autostart", func(t *testing.T) {
		home := tempHome(t)
		log := fakeSystemctl(t, "inactive")
		unit := filepath.Join(home, ".config/systemd/user/hops-helper.service")
		desktop := filepath.Join(home, ".config/autostart/hops-helper.desktop")
		if err := Enable(exe); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(desktop)
		if err != nil {
			t.Fatalf("no desktop file written: %v", err)
		}
		for _, w := range []string{
			"[Desktop Entry]\n", "Type=Application\n", "Name=HOPS helper\n",
			"Exec=\"/home/jo smith/.local/bin/hops-helper\"\n", "Terminal=false\n",
		} {
			if !strings.Contains(string(b), w) {
				t.Errorf("desktop file lacks %q:\n%s", w, b)
			}
		}
		if exists(unit) {
			t.Error("a unit was written without a graphical session target")
		}
		if c := calls(t, log); strings.Contains(c, "enable") {
			t.Errorf("systemctl enable was called: %q", c)
		}
		if err := Disable(); err != nil {
			t.Fatal(err)
		}
		if exists(desktop) {
			t.Error("Disable left the desktop file")
		}
	})

	t.Run("no systemctl at all", func(t *testing.T) {
		home := tempHome(t)
		t.Setenv("PATH", t.TempDir())
		if err := Enable(exe); err != nil {
			t.Fatal(err)
		}
		if !exists(filepath.Join(home, ".config/autostart/hops-helper.desktop")) {
			t.Error("no desktop file")
		}
	})

	t.Run("switching from a unit to XDG removes the unit", func(t *testing.T) {
		home := tempHome(t)
		fakeSystemctl(t, "active")
		if err := Enable(exe); err != nil {
			t.Fatal(err)
		}
		fakeSystemctl(t, "inactive")
		if err := Enable(exe); err != nil {
			t.Fatal(err)
		}
		if exists(filepath.Join(home, ".config/systemd/user/hops-helper.service")) {
			t.Error("the old unit was left behind")
		}
		if !exists(filepath.Join(home, ".config/autostart/hops-helper.desktop")) {
			t.Error("no desktop file")
		}
	})

	t.Run("XDG_CONFIG_HOME is honoured", func(t *testing.T) {
		tempHome(t)
		cfg := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", cfg)
		fakeSystemctl(t, "inactive")
		if err := Enable(exe); err != nil {
			t.Fatal(err)
		}
		if !exists(filepath.Join(cfg, "autostart/hops-helper.desktop")) {
			t.Error("desktop file not under XDG_CONFIG_HOME")
		}
	})
}

// Start without a unit runs the helper detached, with its output in the
// helper's log file.
func TestStartSpawnsDetached(t *testing.T) {
	home := tempHome(t)
	fakeSystemctl(t, "inactive")
	exe := filepath.Join(t.TempDir(), "fake helper")
	marker := filepath.Join(t.TempDir(), "started")
	script := "#!/bin/sh\necho hello-from-helper\necho \"$$ $(ps -o sid= -p $$)\" > \"" + marker + ".tmp\"; mv \"" + marker + ".tmp\" \"" + marker + "\"\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Start(exe); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !exists(marker) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	b, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal("the helper was not started")
	}
	if f := strings.Fields(string(b)); len(f) != 2 || f[0] != f[1] {
		t.Errorf("pid and session %q: the helper isn't in a session of its own, so closing the terminal would end it", b)
	}
	logPath := filepath.Join(home, ".config/hops-helper/helper.log")
	if h := LogHint(); !strings.Contains(h, logPath) {
		t.Errorf("log hint %q, want %s", h, logPath)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if b, _ := os.ReadFile(logPath); strings.Contains(string(b), "hello-from-helper") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("the helper's output didn't reach %s", logPath)
}

func TestQuoting(t *testing.T) {
	for in, want := range map[string]string{
		`/a b/hops-helper`: `"/a b/hops-helper"`,
		`/a$b/x`:           `"/a$$b/x"`,
		`/a%b/x`:           `"/a%%b/x"`,
		`/a"b\c/x`:         `"/a\"b\\c/x"`,
	} {
		if got := systemdQuote(in); got != want {
			t.Errorf("systemdQuote(%q) = %s, want %s", in, got, want)
		}
	}
	for in, want := range map[string]string{
		`/a b/hops-helper`: `"/a b/hops-helper"`,
		`/a$b/x`:           `"/a\\$b/x"`,
		`/a%b/x`:           `"/a%%b/x"`,
		`/a"b\c/x`:         `"/a\\"b\\\\c/x"`,
		"/a`b/x":           "\"/a\\\\`b/x\"",
	} {
		if got := desktopQuote(in); got != want {
			t.Errorf("desktopQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

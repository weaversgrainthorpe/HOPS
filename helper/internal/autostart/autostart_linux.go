//go:build linux

package autostart

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// configDir is ~/.config (or $XDG_CONFIG_HOME), where systemd --user and
// XDG autostart both look.
func configDir() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("finding your config folder: %w", err)
	}
	return d, nil
}

func paths() (unit, wants, desktop string, err error) {
	cfg, err := configDir()
	if err != nil {
		return "", "", "", err
	}
	user := filepath.Join(cfg, "systemd", "user")
	return filepath.Join(user, unitName),
		filepath.Join(user, "graphical-session.target.wants", unitName),
		filepath.Join(cfg, "autostart", "hops-helper.desktop"), nil
}

// logPath is where a helper started without systemd writes its output.
func logPath() (string, error) {
	cfg, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "hops-helper", "helper.log"), nil
}

// systemctl runs systemctl --user args and returns what it printed.
func systemctl(args ...string) (string, error) {
	path, err := exec.LookPath("systemctl")
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	cmd := exec.Command(path, append([]string{"--user"}, args...)...)
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	if err != nil {
		return out.String(), fmt.Errorf("systemctl --user %s: %v %s", strings.Join(args, " "), err, strings.TrimSpace(out.String()))
	}
	return out.String(), nil
}

// graphicalSession reports whether a systemd --user manager is running this
// desktop session (graphical-session.target is active). Only then does a
// unit start with the session's display; otherwise XDG autostart is used.
func graphicalSession() bool {
	out, err := systemctl("is-active", "graphical-session.target")
	return err == nil && strings.TrimSpace(out) == "active"
}

const unitText = `[Unit]
Description=HOPS helper (runs the scripts in your HOPS actions folder for HOPS)
PartOf=graphical-session.target
After=graphical-session.target
StartLimitIntervalSec=300
StartLimitBurst=5

[Service]
ExecStart=%s
Restart=on-failure
RestartSec=10

[Install]
WantedBy=graphical-session.target
`

const desktopText = `[Desktop Entry]
Type=Application
Name=HOPS helper
Comment=Runs the scripts in your HOPS actions folder for HOPS
Exec=%s
Terminal=false
NoDisplay=true
X-GNOME-Autostart-enabled=true
`

// Enable makes exe start at login, replacing any earlier entry of the
// other kind.
func Enable(exe string) error {
	unit, _, desktop, err := paths()
	if err != nil {
		return err
	}
	if graphicalSession() {
		if err := writeFile(unit, fmt.Sprintf(unitText, systemdQuote(exe))); err != nil {
			return err
		}
		if err := removeIfThere(desktop); err != nil {
			return err
		}
		if _, err := systemctl("daemon-reload"); err != nil {
			return err
		}
		_, err := systemctl("enable", unitName)
		return err
	}
	if err := writeFile(desktop, fmt.Sprintf(desktopText, desktopQuote(exe))); err != nil {
		return err
	}
	return removeUnit()
}

// Disable removes every start-at-login entry. It doesn't stop a running
// helper.
func Disable() error {
	_, _, desktop, err := paths()
	if err != nil {
		return err
	}
	return errors.Join(removeIfThere(desktop), removeUnit())
}

// removeUnit disables and removes the systemd --user unit, if there is
// one. If the user manager can't be reached (say, over SSH with no
// session), the enable link is removed by hand, which is all that
// "disable" does; the manager forgets the unit at its next reload.
func removeUnit() error {
	unit, wants, _, err := paths()
	if err != nil {
		return err
	}
	if _, err := os.Stat(unit); errors.Is(err, os.ErrNotExist) {
		return removeIfThere(wants)
	}
	if _, err := systemctl("disable", unitName); err != nil {
		if rerr := removeIfThere(wants); rerr != nil {
			return errors.Join(err, rerr)
		}
	}
	if err := removeIfThere(unit); err != nil {
		return err
	}
	systemctl("daemon-reload") // best effort: the unit file is already gone
	return nil
}

// Start runs exe now, the way login will: through systemd when it has a
// unit, else as a process of its own (its own session, so closing the
// terminal that installed it doesn't end it), with its output in the
// helper's log file.
func Start(exe string) error {
	unit, _, _, err := paths()
	if err != nil {
		return err
	}
	if _, err := os.Stat(unit); err == nil {
		_, err := systemctl("restart", unitName)
		return err
	}
	lp, err := logPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(lp), 0o700); err != nil {
		return err
	}
	logf, err := os.OpenFile(lp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("opening the helper's log %s: %w", lp, err)
	}
	defer logf.Close()
	cmd := exec.Command(exe)
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.Dir, _ = os.UserHomeDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting %s: %w", exe, err)
	}
	go cmd.Wait() // reap it if it ends while the installer is still here
	return nil
}

// LogHint says where to look when the helper didn't start.
func LogHint() string {
	unit, _, _, err := paths()
	if err == nil {
		if _, serr := os.Stat(unit); serr == nil {
			return "journalctl --user -u hops-helper"
		}
	}
	if lp, err := logPath(); err == nil {
		return lp
	}
	return "the helper's log"
}

func writeFile(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// systemdQuote quotes a path for ExecStart: in double quotes, with \ and "
// escaped, and % and $ doubled so systemd doesn't expand them.
func systemdQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`)
	return `"` + r.Replace(s) + `"`
}

// desktopQuote quotes a path for a .desktop Exec line: the quoting rule
// (\ " ` $ escaped inside double quotes), then the string escape (\ again),
// and % doubled so it isn't a field code.
func desktopQuote(s string) string {
	q := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`).Replace(s)
	q = strings.NewReplacer(`\`, `\\`, `%`, `%%`).Replace(`"` + q + `"`)
	return q
}

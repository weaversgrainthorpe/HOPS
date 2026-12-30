package install

// The systemd service (Linux). No build tag: the unit text and the
// systemctl steps are unit-tested everywhere, with a fake systemctl.

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// systemdUnitPath is where the unit goes on a real system.
const systemdUnitPath = "/etc/systemd/system/" + unitName

// commandRunner runs a program and returns what it printed (both
// streams). A test replaces it.
type commandRunner func(name string, args ...string) ([]byte, error)

// systemd is a Service run by systemctl, with its unit at UnitPath.
type systemd struct {
	UnitPath  string
	Systemctl string // the systemctl program
	Run       commandRunner

	restarts string // NRestarts at the last Running
	seen     bool
}

// systemdQuote quotes a word for a unit's ExecStart= line.
func systemdQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"'\\$%;") {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `$$`, `%`, `%%`)
	return `"` + r.Replace(s) + `"`
}

// unitText is the helper's unit. It restarts only on failure: "run" exits 0
// when HOPS removed the helper, and then it must stay stopped.
func unitText(spec ServiceSpec) string {
	return strings.Join([]string{
		"# The HOPS helper: runs the scripts in this computer's HOPS actions folder",
		"# when a tile in HOPS asks. Written by \"hops-helper install\"; removed by",
		"# \"hops-helper uninstall\". Don't edit it: run the install command from HOPS again.",
		"[Unit]",
		"Description=HOPS helper",
		"Wants=network-online.target",
		"After=network-online.target",
		"",
		"[Service]",
		"Type=simple",
		"User=" + spec.Account,
		"SupplementaryGroups=" + spec.Group,
		// systemd makes /var/lib/<name> for the account; the install
		// never writes into it.
		"StateDirectory=" + path.Base(spec.StatePath),
		"StateDirectoryMode=0700",
		"ExecStart=" + systemdQuote(spec.Binary) + " run --settings " + systemdQuote(spec.SettingsPath) +
			" --state " + systemdQuote(spec.StatePath),
		"Restart=on-failure",
		"RestartSec=5",
		"",
		"[Install]",
		"WantedBy=multi-user.target",
		"",
	}, "\n")
}

func (s *systemd) systemctl(args ...string) error {
	out, err := s.Run(s.Systemctl, args...)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("systemctl %s: %w (%s)", strings.Join(args, " "), err, msg)
		}
		return fmt.Errorf("systemctl %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

func (s *systemd) installed() (bool, error) {
	_, err := os.Stat(s.UnitPath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s *systemd) Install(spec ServiceSpec) error {
	if err := writeFileAtomic(s.UnitPath, []byte(unitText(spec)), 0o644); err != nil {
		return fmt.Errorf("writing the service %s: %w", s.UnitPath, err)
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", unitName}, {"restart", unitName}} {
		if err := s.systemctl(args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *systemd) Stop() error {
	if ok, err := s.installed(); !ok {
		return err
	}
	return s.systemctl("stop", unitName)
}

func (s *systemd) Start() error { return s.systemctl("start", unitName) }

func (s *systemd) Remove() error {
	ok, err := s.installed()
	if !ok {
		return err
	}
	var errs []error
	if err := s.systemctl("disable", "--now", unitName); err != nil {
		errs = append(errs, err)
	}
	if err := os.Remove(s.UnitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, fmt.Errorf("removing the service %s: %w", s.UnitPath, err))
	}
	if err := s.systemctl("daemon-reload"); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Running asks systemctl for the unit's ActiveState and NRestarts:
// "active" is running, unless systemd has restarted it since the last
// look (a helper that keeps failing). Any other state it names is not
// running; an answer that can't be read is an error, never "not running".
func (s *systemd) Running() (bool, error) {
	out, err := s.Run(s.Systemctl, "show", unitName, "--property=ActiveState,NRestarts")
	if err != nil {
		return false, fmt.Errorf("systemctl show %s: %w (%s)", unitName, err, strings.TrimSpace(string(out)))
	}
	props := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			props[k] = v
		}
	}
	n := props["NRestarts"]
	restarted := s.seen && n != s.restarts
	s.restarts, s.seen = n, true
	switch props["ActiveState"] {
	case "active":
		return !restarted, nil
	case "inactive", "failed", "activating", "deactivating", "reloading", "maintenance":
		return false, nil
	}
	return false, fmt.Errorf("systemctl show %s: unexpected answer %q", unitName, strings.TrimSpace(string(out)))
}

// writeFileAtomic writes data to path through a temporary file in the same
// folder, so a crash never leaves half a file.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".hops-helper-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	return nil
}

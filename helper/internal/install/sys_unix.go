//go:build !windows

package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
)

type osSys struct{}

// OS is the real Sys.
func OS() Sys { return osSys{} }

func (osSys) GOOS() string     { return runtime.GOOS }
func (osSys) Privileged() bool { return os.Geteuid() == 0 }

// SudoUser is who ran sudo (SUDO_USER) or doas (DOAS_USER). These say who
// started this process; they are not settings.
func (osSys) SudoUser() string {
	if u := os.Getenv("SUDO_USER"); u != "" {
		return u
	}
	return os.Getenv("DOAS_USER")
}

func (osSys) CurrentAccount() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

// LookupAccount finds name in the account database: Go's own reading of
// /etc/passwd, then getent for accounts from LDAP and the like.
func (osSys) LookupAccount(name string) (Account, error) {
	var uid, gid, home string
	if u, err := user.Lookup(name); err == nil {
		uid, gid, home = u.Uid, u.Gid, u.HomeDir
	} else {
		out, gerr := exec.Command("getent", "passwd", name).Output()
		f := strings.Split(strings.TrimSpace(string(out)), ":")
		if gerr != nil || len(f) < 7 {
			return Account{}, fmt.Errorf("there is no such account on this computer")
		}
		uid, gid, home = f[2], f[3], f[5]
	}
	a := Account{Name: name, Home: home}
	var err1, err2 error
	a.UID, err1 = strconv.Atoi(uid)
	a.GID, err2 = strconv.Atoi(gid)
	if err := errors.Join(err1, err2); err != nil {
		return Account{}, fmt.Errorf("its user or group id isn't a number: %w", err)
	}
	if home == "" {
		return Account{}, errors.New("it has no home folder")
	}
	a.Folder = filepath.Join(home, "HOPS actions")
	return a, nil
}

func (osSys) Self() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

func (osSys) Hostname() (string, error) { return os.Hostname() }

func (osSys) ProgramDirs() (string, string, error) {
	return "", "", errors.New("there are no Program Files here")
}

func (osSys) Local(p string) string { return p }

func (osSys) Chown(p string, a Account) error { return os.Lchown(p, a.UID, a.GID) }

func (osSys) Secure(dir string, a Account) error {
	if err := os.Chown(dir, a.UID, a.GID); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

// Service is systemd, when it is this computer's service manager (its
// systemctl is there and it is running as the init system).
func (osSys) Service() (Service, error) {
	if runtime.GOOS != "linux" {
		return nil, unsupported(runtime.GOOS)
	}
	ctl, err := exec.LookPath("systemctl")
	if err != nil {
		return nil, ErrNoSystemd
	}
	if st, err := os.Stat("/run/systemd/system"); err != nil || !st.IsDir() {
		return nil, ErrNoSystemd
	}
	return &systemd{UnitPath: systemdUnitPath, Systemctl: ctl, Run: runCommand}, nil
}

func (osSys) Pair(hops, code string, hello link.Hello) (string, string, error) {
	return link.Pair(context.Background(), hops, code, hello)
}

func (osSys) Version(binary string) (string, error) { return programVersion(binary) }

func (osSys) RemoveLater(string, string) error {
	return errors.New("removing a program later is only needed on Windows")
}

func (osSys) Sleep(d time.Duration) { time.Sleep(d) }

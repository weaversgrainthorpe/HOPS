//go:build windows

package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/link"
)

type osSys struct{}

// OS is the real Sys.
func OS() Sys { return osSys{} }

func (osSys) GOOS() string { return "windows" }

// Privileged: this process's token has the Administrators group enabled,
// which it has only when elevated (or with UAC off).
func (osSys) Privileged() bool {
	sid, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	ok, err := windows.Token(0).IsMember(sid)
	return err == nil && ok
}

func (osSys) SudoUser() string { return "" }

func (osSys) CurrentAccount() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

// LookupAccount finds a user account (not a group or a built-in service
// account), its profile folder and its Documents folder.
func (osSys) LookupAccount(name string) (Account, error) {
	sid, domain, typ, err := windows.LookupSID("", name)
	if err != nil {
		return Account{}, fmt.Errorf("there is no such account on this computer (%v)", err)
	}
	if typ != windows.SidTypeUser {
		return Account{}, errors.New("it isn't a user account")
	}
	if sid.IsWellKnown(windows.WinLocalSystemSid) || sid.IsWellKnown(windows.WinLocalServiceSid) ||
		sid.IsWellKnown(windows.WinNetworkServiceSid) {
		return Account{}, errors.New("it is a Windows service account, not a person's account")
	}
	acct := shortName(name)
	_, acct2, _, lerr := sid.LookupAccount("")
	if lerr == nil && acct2 != "" {
		acct = acct2
	}
	a := Account{Name: domain + `\` + acct, SID: sid.String()}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\`+a.SID, registry.QUERY_VALUE)
	if err != nil {
		return Account{}, fmt.Errorf("it has no profile on this computer yet (sign in with it once): %v", err)
	}
	home, _, err := k.GetStringValue("ProfileImagePath")
	k.Close()
	if err != nil || home == "" {
		return Account{}, fmt.Errorf("its profile folder can't be found: %v", err)
	}
	a.Home, _ = registry.ExpandString(home)
	if a.Home == "" {
		a.Home = home
	}
	docs, err := documentsOf(sid, a.Home)
	if err != nil {
		return Account{}, err
	}
	a.Folder = joinPath("windows", docs, "HOPS actions")
	return a, nil
}

// documentsOf is the account's real Documents folder (followed if moved to
// OneDrive or another drive): this process's own when it is that account,
// else the one recorded in the account's loaded registry (it is signed in:
// it started the install), else Documents in its profile.
func documentsOf(sid *windows.SID, home string) (string, error) {
	if tu, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil && windows.EqualSid(tu.User.Sid, sid) {
		if d, err := windows.KnownFolderPath(windows.FOLDERID_Documents, windows.KF_FLAG_DEFAULT); err == nil {
			return d, nil
		}
	}
	if k, err := registry.OpenKey(registry.USERS,
		sid.String()+`\Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, registry.QUERY_VALUE); err == nil {
		v, _, verr := k.GetStringValue("Personal")
		k.Close()
		if verr == nil && v != "" {
			return expandProfile(v, home), nil
		}
	}
	return joinPath("windows", home, "Documents"), nil
}

// expandProfile expands %USERPROFILE% (as the account's, not this
// process's) and then other variables.
func expandProfile(v, home string) string {
	const up = "%USERPROFILE%"
	if i := strings.Index(strings.ToUpper(v), up); i >= 0 {
		v = v[:i] + home + v[i+len(up):]
	}
	if e, err := registry.ExpandString(v); err == nil {
		return e
	}
	return v
}

func (osSys) Self() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p, nil
}

func (osSys) Hostname() (string, error) { return os.Hostname() }

func (osSys) ProgramDirs() (string, string, error) {
	pf, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return "", "", fmt.Errorf("finding the Program Files folder: %w", err)
	}
	pd, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return "", "", fmt.Errorf("finding the ProgramData folder: %w", err)
	}
	return pf, pd, nil
}

func (osSys) Local(p string) string { return p }

// TrustedDir: a real folder (not a link or junction) owned by SYSTEM or
// Administrators. ProgramData lets every user make folders, and the
// owner of one can always change who may open it.
func (osSys) TrustedDir(dir string) (bool, error) {
	st, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !st.IsDir() || st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return true, ErrUntrusted
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return true, err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return true, err
	}
	if owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || owner.IsWellKnown(windows.WinLocalSystemSid) {
		return true, nil
	}
	return true, ErrUntrusted
}

func (osSys) ServiceGroup() (int, error) { return 0, nil }
func (osSys) RemoveServiceGroup() error  { return nil }

// applySDDL sets p's owner and protected ACL from sddl (the ACL is passed
// on to what is in it).
func applySDDL(p, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil)
}

// SecureSettings: owned by Administrators; SYSTEM and Administrators full
// control, the account read only; nothing inherited from ProgramData.
func (osSys) SecureSettings(dir string, a Account, _ int) error {
	return applySDDL(dir, settingsSDDL(a.SID))
}

// SecureSettingsFile: the file inherits the folder's ACL.
func (osSys) SecureSettingsFile(string, int) error { return nil }

// PrepareState makes the log folder, which the account may change.
func (osSys) PrepareState(dir string, a Account) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return applySDDL(dir, stateSDDL(a.SID))
}

// AccountFolder makes the folder here, as the administrator: Windows has
// no switching to the account without its password.
func (osSys) AccountFolder(_ string, _ Account, folder string, example bool) (FolderResult, error) {
	return prepareFolder("windows", func(p string) string { return p }, folder, example)
}

// ProtectFolder: owned by Administrators; the account, SYSTEM and
// Administrators only.
func (osSys) ProtectFolder(folder string, a Account) error {
	return applySDDL(folder, folderSDDL(a.SID))
}

func systemDir() (string, error) {
	sys, err := windows.KnownFolderPath(windows.FOLDERID_System, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return "", fmt.Errorf("finding the Windows System folder: %w", err)
	}
	return sys, nil
}

func (osSys) Service() (Service, error) {
	sys, err := systemDir()
	if err != nil {
		return nil, err
	}
	return &schtasks{
		Schtasks:   joinPath("windows", sys, "schtasks.exe"),
		PowerShell: powershellPath(sys),
		TempDir:    os.TempDir(),
		Run:        runCommand,
	}, nil
}

func (osSys) Pair(hops, code string, hello link.Hello) (string, string, error) {
	return link.Pair(context.Background(), hops, code, hello)
}

func (osSys) Version(binary string) (string, error) { return programVersion(binary) }

// createNoWindow keeps the hidden PowerShell from opening a console.
const createNoWindow = 0x08000000

// RemoveLater: a running program can't delete itself on Windows, so a
// hidden Windows PowerShell (from System32, never from PATH) waits for this
// one to exit, deletes it and its folder, and then shows finalMsg, or names
// what it couldn't remove.
func (osSys) RemoveLater(binary, finalMsg string) error {
	sys, err := systemDir()
	if err != nil {
		return err
	}
	cmd := exec.Command(powershellPath(sys), removeLaterArgs(os.Getpid(), binary, finalMsg)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting PowerShell to delete the program after this ends: %w", err)
	}
	return cmd.Process.Release()
}

func (osSys) Sleep(d time.Duration) { time.Sleep(d) }

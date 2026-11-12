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
	"unsafe"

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

// CurrentSID is the SID of this process's token's user (an elevated
// token is the same account's).
func (osSys) CurrentSID() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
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
	acct2, _, _, lerr := sid.LookupAccount("")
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

// Every folder the install secures is either made with its security in
// the same call (CreateDirectory with SECURITY_ATTRIBUTES), or opened by a
// handle that doesn't follow reparse points (links, junctions), checked by
// that handle to be a real folder owned by SYSTEM or Administrators, and
// (where it is to be secured) secured through that same handle. No ACL is
// ever set by path, so nothing swapped in between can redirect it.

// openDir opens dir without following a reparse point, with access.
func openDir(dir string, access uint32) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, access,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
}

// checkDir: by its handle, a real folder (not a reparse point) owned by
// SYSTEM or Administrators; else ErrUntrusted.
func checkDir(h windows.Handle) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return ErrUntrusted
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	if owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || owner.IsWellKnown(windows.WinLocalSystemSid) {
		return nil
	}
	return ErrUntrusted
}

// TrustedDir: a real folder (not a link or junction) owned by SYSTEM or
// Administrators, checked by a handle. ProgramData lets every user make
// folders, and the owner of one can always change who may open it.
func (osSys) TrustedDir(dir string) (bool, error) {
	h, err := openDir(dir, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(h)
	return true, checkDir(h)
}

func (osSys) ServiceGroup() (int, []string, bool, error) { return 0, nil, false, nil }
func (osSys) CreateServiceGroup() (int, error)           { return 0, nil }
func (osSys) RemoveServiceGroup() error                  { return nil }

// makeDir makes dir with the owner and protected ACL of sddl in one call.
// It fails (ERROR_ALREADY_EXISTS) if anything is already there.
func makeDir(dir, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	return windows.CreateDirectory(p, sa)
}

// secureDir makes dir with sddl, or, if it exists, checks it by a handle
// that follows no reparse point and (unless verifyOnly) sets sddl's owner
// and protected ACL through that handle.
func secureDir(dir, sddl string, verifyOnly bool) (created bool, err error) {
	err = makeDir(dir, sddl)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return false, err
	}
	access := uint32(windows.READ_CONTROL | windows.FILE_READ_ATTRIBUTES)
	if !verifyOnly {
		access |= windows.WRITE_DAC | windows.WRITE_OWNER
	}
	h, err := openDir(dir, access)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(h)
	if err := checkDir(h); err != nil || verifyOnly {
		return false, err
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return false, err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return false, err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return false, err
	}
	return false, windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil)
}

// SecureSettings: owned by Administrators; SYSTEM and Administrators full
// control, the account read only; nothing inherited from ProgramData.
func (osSys) SecureSettings(dir string, a Account, _ int) (bool, error) {
	return secureDir(dir, settingsSDDL(a.SID), false)
}

// SecureSettingsFile: the file inherits the folder's ACL.
func (osSys) SecureSettingsFile(string, int) error { return nil }

// PrepareState makes the log folder with its ACL; one already there is
// only checked, never re-permissioned.
func (osSys) PrepareState(dir string, a Account) (bool, error) {
	return secureDir(dir, stateSDDL(a.SID), true)
}

// AccountFolder makes the folder here, as the administrator: Windows has
// no switching to the account without its password. With protect, the
// folder and every missing parent are made one by one, each with its own
// ACL in the same call and checked by a no-follow handle before the next
// (walkCreate); a folder already there is left as the person made it.
func (osSys) AccountFolder(_ string, a Account, folder string, retry []string, protect bool) (FolderResult, error) {
	var makePath func(string) error
	if protect {
		ops := walkOps{
			isDir: realDir,
			make: func(p string, final bool) error {
				if final {
					return makeDir(p, folderSDDL(a.SID))
				}
				return makeDir(p, parentSDDL(a.SID))
			},
		}
		makePath = func(p string) error { return walkCreate(p, ops) }
	}
	return prepareFolder("windows", func(p string) string { return p }, folder, retry, makePath)
}

// realDir: whether p exists, looked at by a handle that follows no
// reparse point; something there that isn't a real folder is an error.
func realDir(p string) (bool, error) {
	h, err := openDir(p, windows.FILE_READ_ATTRIBUTES)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return false, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return true, errors.New("it isn't a plain folder (a file, link or junction)")
	}
	return true, nil
}

// LooseWhy reads p's owner and ACL by a no-follow handle and says who,
// other than SYSTEM, Administrators and the account, may change it (see looseWhy).
func (osSys) LooseWhy(p string, self bool, accountSID string) (string, error) {
	h, err := openDir(p, windows.READ_CONTROL)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	ownerSID := ""
	if o, _, oerr := sd.Owner(); oerr == nil && o != nil {
		ownerSID = o.String()
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return "", err
	}
	if dacl == nil {
		return "Everyone may change it (it has no access list)", nil
	}
	var aces []ace
	for i := uint16(0); i < dacl.AceCount; i++ {
		var e *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, uint32(i), &e); err != nil {
			return "", err
		}
		sid := (*windows.SID)(unsafe.Pointer(&e.SidStart))
		aces = append(aces, ace{SID: sid.String(), Allow: e.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE,
			InheritOnly: e.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0, Mask: uint32(e.Mask)})
	}
	return looseWhy(aces, ownerSID, self, accountSID, sidName), nil
}

// sidName is "DOMAIN\name" for a SID Windows can name, else "".
func sidName(s string) string {
	sid, err := windows.StringToSid(s)
	if err != nil {
		return ""
	}
	acct, dom, _, err := sid.LookupAccount("")
	if err != nil {
		return ""
	}
	if dom != "" {
		return dom + `\` + acct
	}
	return acct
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
		Run:        runCommand,
	}, nil
}

func (osSys) Pair(hops, code string, hello link.Hello) (string, string, error) {
	return link.Pair(context.Background(), hops, code, hello)
}

func (osSys) Unpair(hops, helperID, secret string) error {
	return link.Unpair(context.Background(), hops, helperID, secret)
}

func (osSys) Version(binary string) (string, error) { return programVersion(binary) }

// createNoWindow keeps the hidden PowerShell from opening a console.
const createNoWindow = 0x08000000

// RemoveLater: a running program can't delete itself on Windows, so a
// hidden Windows PowerShell (from System32, never from PATH) waits for this
// one to exit, deletes it and its folder, and then shows finalMsg, or names
// what it couldn't remove.
// StopLeftRuns: nothing; the job ends a helper's scripts with it.
func (osSys) StopLeftRuns(string) (string, error) { return "", nil }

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

// MakeRootDir: macOS only.
func (osSys) MakeRootDir(string) error {
	return errors.New("making a root-owned folder is only needed on macOS")
}

func (osSys) Sleep(d time.Duration) { time.Sleep(d) }

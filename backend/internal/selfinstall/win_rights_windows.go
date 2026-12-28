package selfinstall

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// openItself opens a file or folder to see or set its rights. A link is opened itself, never what it leads to. As in the helper's installer
// (helper/internal/install/sys_windows.go).
func openItself(path string, access uint32) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
}

// AccountName is the name of an account by its number.
func (windowsCalls) AccountName(number string) (string, error) {
	sid, err := windows.StringToSid(number)
	if err != nil {
		return "", err
	}
	name, _, _, err := sid.LookupAccount("")
	return name, err
}

// asOwnerOfAll turns on what an administrator may do and Windows leaves off until a program asks: to see and set the rights of what is
// closed to administrators, and to give something to another account.
var asOwnerOfAll = sync.OnceValue(func() error {
	return switchOn("SeBackupPrivilege", "SeRestorePrivilege", "SeTakeOwnershipPrivilege")
})

// SeeAll is the same for looking at the programs of Windows itself and of other accounts.
func (windowsCalls) SeeAll() error { return switchOn("SeDebugPrivilege") }

func switchOn(rights ...string) error {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	for _, name := range rights {
		key, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return err
		}
		set := windows.Tokenprivileges{PrivilegeCount: 1}
		set.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
		if err := windows.LookupPrivilegeValue(nil, key, &set.Privileges[0].Luid); err != nil {
			return err
		}
		if err := windows.AdjustTokenPrivileges(token, false, &set, 0, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

func (windowsCalls) Rights(path string) (string, error) {
	if err := asOwnerOfAll(); err != nil {
		return "", err
	}
	h, err := openItself(path, windows.READ_CONTROL)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	is, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	return is.String(), nil // "" when it can't be written, which readRights refuses
}

// SetRights sets the rights of this 1 file or folder, just as the text says them. Windows's usual call for it also changes everything in a
// folder, and might follow a link in it.
func (windowsCalls) SetRights(path, text string) error {
	if err := asOwnerOfAll(); err != nil {
		return err
	}
	to, err := windows.SecurityDescriptorFromString(text)
	if err != nil {
		return err
	}
	h, err := openItself(path, windows.WRITE_DAC|windows.WRITE_OWNER)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.SetKernelObjectSecurity(h, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION, to)
}

func (windowsCalls) MakeFolder(dir, text string) error {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	if text == "" {
		return windows.CreateDirectory(p, nil)
	}
	with, err := windows.SecurityDescriptorFromString(text)
	if err != nil {
		return err
	}
	set := &windows.SecurityAttributes{SecurityDescriptor: with}
	set.Length = uint32(unsafe.Sizeof(*set))
	return windows.CreateDirectory(p, set)
}

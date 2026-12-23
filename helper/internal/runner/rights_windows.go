//go:build windows

package runner

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The rights a script runs with. The helper's startup task asks Windows to run
// it with the account's ordinary rights (S4U, LeastPrivilege), but for an
// account that is an administrator Windows gives such a task the full ones
// (seen on Windows 11, Task 5.A8h). So the helper gives each script the
// account's ordinary rights itself: the token User Account Control would have
// made. A script never starts with more: if that token can't be made, it isn't run.

// luaToken (CreateRestrictedToken's LUA_TOKEN): Administrators and the other
// powerful groups only count against the account, and all the privileges an
// ordinary account hasn't got are gone.
const luaToken = 0x4

var procCreateRestrictedToken = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")

// elevated: the token has full administrator rights.
func elevated(t windows.Token) (bool, error) {
	var e, n uint32
	if err := windows.GetTokenInformation(t, windows.TokenElevation, (*byte)(unsafe.Pointer(&e)), uint32(unsafe.Sizeof(e)), &n); err != nil {
		return false, fmt.Errorf("reading its rights: %w", err)
	}
	return e != 0, nil
}

// ordinaryToken is a token with the account's ordinary rights to start a
// script with, or 0 when this process has only those itself. The caller
// closes it.
func ordinaryToken() (windows.Token, error) {
	var self windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(),
		windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE|windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_ADJUST_DEFAULT, &self); err != nil {
		return 0, fmt.Errorf("opening the helper's own token: %w", err)
	}
	defer self.Close()
	full, err := elevated(self)
	if err != nil {
		return 0, err
	}
	if !full {
		return 0, nil
	}
	var tok windows.Token
	if ok, _, err := procCreateRestrictedToken.Call(uintptr(self), luaToken, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&tok))); ok == 0 {
		return 0, fmt.Errorf("CreateRestrictedToken: %w", err)
	}
	if err := makeOrdinary(self, tok); err != nil {
		tok.Close()
		return 0, err
	}
	return tok, nil
}

// makeOrdinary finishes a filtered token: medium integrity, and what the
// script makes belongs to the account (the helper's own things belong to
// Administrators, which the script no longer is).
func makeOrdinary(self, tok windows.Token) error {
	medium, err := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	if err != nil {
		return fmt.Errorf("the medium integrity level: %w", err)
	}
	label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: medium, Attributes: windows.SE_GROUP_INTEGRITY}}
	if err := windows.SetTokenInformation(tok, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size()); err != nil {
		return fmt.Errorf("setting medium integrity: %w", err)
	}
	runtime.KeepAlive(medium)

	user, err := self.GetTokenUser()
	if err != nil {
		return fmt.Errorf("finding the account: %w", err)
	}
	owner := struct{ Owner *windows.SID }{user.User.Sid}
	if err := windows.SetTokenInformation(tok, windows.TokenOwner, (*byte)(unsafe.Pointer(&owner)), uint32(unsafe.Sizeof(owner))); err != nil {
		return fmt.Errorf("making the account the owner of what it makes: %w", err)
	}
	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return fmt.Errorf("the SYSTEM account: %w", err)
	}
	var entries []windows.EXPLICIT_ACCESS
	for _, sid := range []*windows.SID{user.User.Sid, system} {
		entries = append(entries, windows.EXPLICIT_ACCESS{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Trustee:           windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeValue: windows.TrusteeValueFromSID(sid)},
		})
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return fmt.Errorf("the account's default access: %w", err)
	}
	dacl := struct{ DefaultDacl *windows.ACL }{acl}
	if err := windows.SetTokenInformation(tok, windows.TokenDefaultDacl, (*byte)(unsafe.Pointer(&dacl)), uint32(unsafe.Sizeof(dacl))); err != nil {
		return fmt.Errorf("setting the account's default access: %w", err)
	}
	runtime.KeepAlive(user)
	runtime.KeepAlive(system)
	runtime.KeepAlive(acl)

	full, err := elevated(tok)
	if err != nil {
		return err
	}
	if full {
		return errors.New("Windows still gives it administrator rights")
	}
	return nil
}

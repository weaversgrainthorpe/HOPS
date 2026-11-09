//go:build windows

package install

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const elevatedText = "The HOPS helper installs for your own account, so it isn't run as administrator. Run it again normally: double-click it, without \"Run as administrator\"."

// uninstallRefusesElevated: on Windows uninstall is never refused (it only
// removes this account's own entries and files).
const uninstallRefusesElevated = false

// elevated: "Run as administrator" while UAC is on (see refuseElevationType).
func elevated() bool {
	var typ uint32
	var n uint32
	err := windows.GetTokenInformation(windows.GetCurrentProcessToken(), windows.TokenElevationType,
		(*byte)(unsafe.Pointer(&typ)), uint32(unsafe.Sizeof(typ)), &n)
	return err == nil && refuseElevationType(typ)
}

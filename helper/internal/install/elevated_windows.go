//go:build windows

package install

import "golang.org/x/sys/windows"

const elevatedText = "The HOPS helper installs for your own account, so it isn't run as administrator. Run it again normally: double-click it, without \"Run as administrator\"."

// elevated: running with an elevated (administrator) token.
func elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

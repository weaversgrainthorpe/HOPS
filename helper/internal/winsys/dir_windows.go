//go:build windows

package winsys

import "golang.org/x/sys/windows"

// Dir is the system folder (C:\Windows\System32), as Windows itself says.
func Dir() (string, error) { return windows.GetSystemDirectory() }

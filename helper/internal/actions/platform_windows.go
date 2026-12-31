//go:build windows

package actions

import (
	"os/exec"
	"syscall"
)

// applyCmdLine gives a .bat or .cmd its hand-built command line (line), since
// cmd.exe does not unescape arguments the way Go escapes them; "" is left to Go.
func applyCmdLine(cmd *exec.Cmd, line string) {
	if line == "" {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CmdLine = line
}

// isHiddenAttr reports the Windows hidden attribute.
func isHiddenAttr(path, goos string) bool {
	if goos != "windows" {
		return false
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		return false
	}
	return attrs&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}

// FolderTrust: Windows keeps its own file permissions; nothing is checked.
func FolderTrust(folder, goos string) string { return "" }

// FileTrust: as FolderTrust.
func FileTrust(path, goos string) string { return "" }

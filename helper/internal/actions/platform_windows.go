//go:build windows

package actions

import (
	"os/exec"
	"strings"
	"syscall"
)

// applyPlatform gives a .bat or .cmd its hand-built command line, since
// cmd.exe does not unescape arguments the way Go escapes them.
func applyPlatform(cmd *exec.Cmd, args []string, goos string) {
	if goos != "windows" || len(args) == 0 || !strings.EqualFold(args[0], "cmd") {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CmdLine = windowsCmdLine(args[len(args)-1])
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

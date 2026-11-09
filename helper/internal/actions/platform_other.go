//go:build !windows

package actions

import "os/exec"

// applyPlatform needs nothing outside Windows.
func applyPlatform(cmd *exec.Cmd, args []string, goos string) {}

// isHiddenAttr: outside Windows, hidden means a leading dot only.
func isHiddenAttr(path, goos string) bool { return false }

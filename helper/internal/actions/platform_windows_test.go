//go:build windows

package actions

import (
	"strings"
	"testing"
)

// On Windows itself: a .bat is started by cmd's full place, with the command
// line built by hand; a .ps1 by PowerShell's, with Go's own quoting.
func TestCommandOnWindows(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	cmd, err := Command(Action{Name: "back up & go", File: "back up & go.bat"}, dir, "windows")
	if err != nil || cmd.Err != nil {
		t.Fatal(err, cmd)
	}
	if !strings.HasSuffix(strings.ToLower(cmd.Path), `\system32\cmd.exe`) || cmd.SysProcAttr == nil ||
		cmd.SysProcAttr.CmdLine != `cmd /d /s /c ""`+dir+`\back up & go.bat""` {
		t.Errorf("%s %+v", cmd.Path, cmd.SysProcAttr)
	}
	cmd, err = Command(Action{Name: "up date", File: "up date.ps1"}, dir, "windows")
	if err != nil || cmd.Err != nil {
		t.Fatal(err, cmd)
	}
	if !strings.HasSuffix(strings.ToLower(cmd.Path), `\system32\windowspowershell\v1.0\powershell.exe`) || cmd.SysProcAttr != nil {
		t.Errorf("%s %+v", cmd.Path, cmd.SysProcAttr)
	}
}

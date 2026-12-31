package winsys

import "testing"

func TestProgramsAreInTheSystemFolder(t *testing.T) {
	for _, dir := range []string{`C:\Windows\System32`, `C:\Windows\System32\`} {
		for got, want := range map[string]string{
			Cmd(dir):        `C:\Windows\System32\cmd.exe`,
			Schtasks(dir):   `C:\Windows\System32\schtasks.exe`,
			PowerShell(dir): `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`,
		} {
			if got != want {
				t.Errorf("%s, want %s", got, want)
			}
		}
	}
}

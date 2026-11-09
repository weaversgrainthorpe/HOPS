package install

import (
	"encoding/base64"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestWindowsTargetPath(t *testing.T) {
	got := windowsTarget(`C:\Users\Jo Smith\AppData\Local`)
	if want := `C:\Users\Jo Smith\AppData\Local\Programs\HOPS helper\hops-helper.exe`; got != want {
		t.Errorf("windowsTarget = %s, want %s", got, want)
	}
}

func TestWindowsUninstallEntry(t *testing.T) {
	target := `C:\Users\Jo Smith\AppData\Local\Programs\HOPS helper\hops-helper.exe`
	vals := uninstallEntry(target, "3.2.0", 9*1024*1024+1)
	got := map[string]regValue{}
	for _, v := range vals {
		got[v.Name] = v
	}
	wantStr := map[string]string{
		"DisplayName":     "HOPS helper",
		"DisplayVersion":  "3.2.0",
		"Publisher":       "HOPS",
		"UninstallString": `"` + target + `" --uninstall`,
		"InstallLocation": `C:\Users\Jo Smith\AppData\Local\Programs\HOPS helper`,
		"DisplayIcon":     target,
	}
	for k, w := range wantStr {
		if v, ok := got[k]; !ok || v.IsDWord || v.Str != w {
			t.Errorf("%s = %+v, want %q", k, v, w)
		}
	}
	for k, w := range map[string]uint32{"NoModify": 1, "NoRepair": 1, "EstimatedSize": 9217} {
		if v, ok := got[k]; !ok || !v.IsDWord || v.DWord != w {
			t.Errorf("%s = %+v, want %d", k, v, w)
		}
	}
	if uninstallKey != `Software\Microsoft\Windows\CurrentVersion\Uninstall\HOPS helper` {
		t.Errorf("key %s", uninstallKey)
	}
}

func decodeScript(t *testing.T, args []string) string {
	t.Helper()
	if len(args) < 2 || args[len(args)-2] != "-EncodedCommand" {
		t.Fatalf("args %q", args)
	}
	raw, err := base64.StdEncoding.DecodeString(args[len(args)-1])
	if err != nil || len(raw)%2 != 0 {
		t.Fatalf("not base64 UTF-16: %v", err)
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
	}
	for _, w := range []string{"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden"} {
		if !strings.Contains(strings.Join(args, " "), w) {
			t.Errorf("args %q lack %s", args, w)
		}
	}
	return string(utf16.Decode(u))
}

// The installed copy can't delete itself while it runs, so uninstall hands
// that, and the final message, to a hidden PowerShell.
func TestRemoveLaterCommand(t *testing.T) {
	target := `C:\Users\Jo O'Brien\AppData\Local\Programs\HOPS helper\hops-helper.exe`
	ok := UninstalledText + `C:\Users\Jo O'Brien\Documents\HOPS actions`
	script := decodeScript(t, removeLaterArgs(4242, target, ok))
	for _, w := range []string{
		"Wait-Process -Id 4242",
		`$t = 'C:\Users\Jo O''Brien\AppData\Local\Programs\HOPS helper\hops-helper.exe'`,
		`$d = 'C:\Users\Jo O''Brien\AppData\Local\Programs\HOPS helper'`,
		"for ($i = 0; $i -lt 60; $i++)",
		"Start-Sleep -Milliseconds 500",
		`$msg = 'The HOPS helper is uninstalled. Your HOPS actions folder was kept: C:\Users\Jo O''Brien\Documents\HOPS actions'`,
		// every leftover, one per line
		"$left = @(Get-ChildItem -LiteralPath $d -Force",
		"($left -join \"`n\")",
		`$msg = 'The HOPS helper couldn''t remove all of its files. Please delete these yourself:'`,
		"$extra = ''",
		// a pop-up, or Notepad where COM is blocked
		"New-Object -ComObject WScript.Shell",
		"Set-Content -LiteralPath $f -Value $msg",
		"Start-Process -FilePath 'notepad.exe'",
	} {
		if !strings.Contains(script, w) {
			t.Errorf("script lacks %q:\n%s", w, script)
		}
	}
	if strings.Contains(script, "-Recurse") {
		t.Error("the folder is removed recursively; the person's files could go")
	}
	// Earlier failures go into the leftover message too.
	failed := UninstallFailedText + "turning off start at login: access denied"
	script = decodeScript(t, removeLaterArgs(1, target, failed))
	if !strings.Contains(script, "$extra = 'The HOPS helper couldn''t be fully uninstalled: turning off start at login: access denied'") {
		t.Errorf("the earlier failure isn't carried:\n%s", script)
	}
}

func TestPowershellPathIsFixed(t *testing.T) {
	if got := powershellPath(`C:\Windows\System32`); got != `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe` {
		t.Errorf("powershellPath = %s", got)
	}
}

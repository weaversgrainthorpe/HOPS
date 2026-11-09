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

// The installed copy can't delete itself while it runs, so uninstall hands
// that to a hidden PowerShell that waits for it to exit.
func TestRemoveLaterCommand(t *testing.T) {
	target := `C:\Users\Jo O'Brien\AppData\Local\Programs\HOPS helper\hops-helper.exe`
	args := removeLaterArgs(4242, target, "The HOPS helper is uninstalled. Your HOPS actions folder was kept: C:\\Users\\Jo O'Brien\\Documents\\HOPS actions")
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
	script := string(utf16.Decode(u))
	for _, w := range []string{
		"Wait-Process -Id 4242",
		`$t = 'C:\Users\Jo O''Brien\AppData\Local\Programs\HOPS helper\hops-helper.exe'`,
		`$d = 'C:\Users\Jo O''Brien\AppData\Local\Programs\HOPS helper'`,
		"for ($i = 0; $i -lt 60; $i++)",
		"Start-Sleep -Milliseconds 500",
		`Popup('The HOPS helper is uninstalled. Your HOPS actions folder was kept: C:\Users\Jo O''Brien\Documents\HOPS actions'`,
		`Popup('The HOPS helper couldn''t remove all of its files. Please delete this folder yourself: C:\Users\Jo O''Brien\AppData\Local\Programs\HOPS helper'`,
	} {
		if !strings.Contains(script, w) {
			t.Errorf("script lacks %q:\n%s", w, script)
		}
	}
	for _, w := range []string{"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden"} {
		if !strings.Contains(strings.Join(args, " "), w) {
			t.Errorf("args %q lack %s", args, w)
		}
	}
}

func TestPowershellPathIsFixed(t *testing.T) {
	if got := powershellPath(`C:\Windows\System32`); got != `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe` {
		t.Errorf("powershellPath = %s", got)
	}
}

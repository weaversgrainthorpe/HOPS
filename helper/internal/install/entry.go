package install

// The Windows parts that are plain values, with no build tag so they are
// unit-tested on Linux: the install path, the "Apps & features" entry and
// the command that removes the installed copy after it exits.

import (
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf16"
)

// windowsTarget is %LOCALAPPDATA%\Programs\HOPS helper\hops-helper.exe.
func windowsTarget(localAppData string) string {
	return strings.TrimRight(localAppData, `\`) + `\Programs\HOPS helper\hops-helper.exe`
}

// windowsDir is the folder of a Windows path.
func windowsDir(p string) string {
	if i := strings.LastIndexByte(p, '\\'); i > 0 {
		return p[:i]
	}
	return p
}

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\HOPS helper`

type regValue struct {
	Name    string
	Str     string
	DWord   uint32
	IsDWord bool
}

// uninstallEntry is the per-user "Apps & features" entry: its Uninstall
// button runs the installed copy with --uninstall.
func uninstallEntry(target, version string, size int64) []regValue {
	return []regValue{
		{Name: "DisplayName", Str: "HOPS helper"},
		{Name: "DisplayVersion", Str: version},
		{Name: "Publisher", Str: "HOPS"},
		{Name: "UninstallString", Str: `"` + target + `" --uninstall`},
		{Name: "InstallLocation", Str: windowsDir(target)},
		{Name: "DisplayIcon", Str: target},
		{Name: "NoModify", DWord: 1, IsDWord: true},
		{Name: "NoRepair", DWord: 1, IsDWord: true},
		{Name: "EstimatedSize", DWord: uint32((size + 1023) / 1024), IsDWord: true},
	}
}

// psQuote is a PowerShell single-quoted literal.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// LeftoverText starts the message shown when the installed copy couldn't
// be removed; the folder's path follows.
const LeftoverText = "The HOPS helper couldn't remove all of its files. Please delete this folder yourself: "

// removeLaterArgs are PowerShell's arguments to wait for process pid (the
// installed copy, uninstalling itself) to exit, then delete it and its
// folder, retrying for 30 s (an antivirus scan or the search indexer may
// hold the file for a moment). Then it shows finalMsg, or, if anything is
// left, LeftoverText with the folder's path: it never says "uninstalled"
// while files remain. The folder is removed without -Recurse, so only the
// helper's own files go; a stray file of the person's is named, not
// deleted. The script goes base64 UTF-16 in -EncodedCommand, so no
// quoting of the command line can go wrong.
func removeLaterArgs(pid int, target, finalMsg string) []string {
	dir := windowsDir(target)
	script := fmt.Sprintf(`Wait-Process -Id %d -ErrorAction SilentlyContinue
$t = %s; $d = %s; $ok = $false
for ($i = 0; $i -lt 60; $i++) {
  try {
    if (Test-Path -LiteralPath $t) { Remove-Item -LiteralPath $t -Force -ErrorAction Stop }
    Get-ChildItem -LiteralPath $d -Filter '.hops-helper-*.new' -Force -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
    if (Test-Path -LiteralPath $d) { Remove-Item -LiteralPath $d -Force -ErrorAction Stop }
    $ok = $true; break
  } catch { Start-Sleep -Milliseconds 500 }
}
$sh = New-Object -ComObject WScript.Shell
if ($ok) { [void]$sh.Popup(%s, 0, 'HOPS helper', 64 + 4096) }
else { [void]$sh.Popup(%s, 0, 'HOPS helper', 48 + 4096) }
`, pid, psQuote(target), psQuote(dir), psQuote(finalMsg), psQuote(LeftoverText+dir))
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	return []string{"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden",
		"-EncodedCommand", base64.StdEncoding.EncodeToString(b)}
}

// powershellPath is Windows PowerShell under the System folder, never
// found through PATH.
func powershellPath(system string) string {
	return strings.TrimRight(system, `\`) + `\WindowsPowerShell\v1.0\powershell.exe`
}

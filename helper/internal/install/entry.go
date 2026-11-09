package install

// The Windows parts that are plain values, with no build tag so they are
// unit-tested on Linux: the install path, the "Apps & features" entry and
// the command that removes the installed copy after it exits.

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// cleanInstallFolder removes the helper's stray temp copies
// (.hops-helper-*.new, from an install that was stopped mid-copy) from the
// Windows install folder, then the folder if that leaves it empty. Anything
// else is the person's: it is kept, and the error names it.
func cleanInstallFolder(dir string) error {
	removeTempCopies(dir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return os.Remove(dir)
	}
	var left []string
	for _, e := range entries {
		left = append(left, filepath.Join(dir, e.Name()))
	}
	return fmt.Errorf("these are left, for you to delete: %s", strings.Join(left, ", "))
}

// removeTempCopies removes .hops-helper-*.new files from dir.
func removeTempCopies(dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, ".hops-helper-*.new"))
	for _, m := range matches {
		os.Remove(m)
	}
}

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
// be fully removed; every path left follows, one per line.
const LeftoverText = "The HOPS helper couldn't remove all of its files. Please delete these yourself:"

// removeLaterArgs are PowerShell's arguments to wait for process pid (the
// installed copy, uninstalling itself) to exit, then delete it, its stray
// temp copies and its folder, retrying for 30 s (an antivirus scan or the
// search indexer may hold the file for a moment). Then it shows finalMsg,
// or, if anything is left, LeftoverText with every path left (and
// finalMsg too when that reports earlier failures): it never says
// "uninstalled" while files remain. The folder is removed without
// -Recurse, so a file of the person's is named, never deleted.
//
// The message is a WScript.Shell pop-up; where COM is blocked (PowerShell
// Constrained Language Mode on a managed PC) it is written to a text file
// in %TEMP% and opened in Notepad instead, so it is never lost.
//
// The script goes base64 UTF-16 in -EncodedCommand, so no quoting of the
// command line can go wrong.
func removeLaterArgs(pid int, target, finalMsg string) []string {
	dir := windowsDir(target)
	extra := ""
	if strings.HasPrefix(finalMsg, UninstallFailedText) {
		extra = finalMsg
	}
	script := fmt.Sprintf(`Wait-Process -Id %d -ErrorAction SilentlyContinue
$t = %s; $d = %s; $done = $false
for ($i = 0; $i -lt 60; $i++) {
  try {
    if (Test-Path -LiteralPath $t) { Remove-Item -LiteralPath $t -Force -ErrorAction Stop }
    Get-ChildItem -LiteralPath $d -Filter '.hops-helper-*.new' -Force -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
    if (Test-Path -LiteralPath $d) { Remove-Item -LiteralPath $d -Force -ErrorAction Stop }
    $done = $true; break
  } catch { Start-Sleep -Milliseconds 500 }
}
if ($done) {
  $msg = %s; $icon = 64
} else {
  $left = @(Get-ChildItem -LiteralPath $d -Force -ErrorAction SilentlyContinue | ForEach-Object { $_.FullName })
  if ($left.Count -eq 0) { $left = @($d) }
  $msg = %s + "`+"`n"+`" + ($left -join "`+"`n"+`")
  $extra = %s
  if ($extra) { $msg += "`+"`n`n"+`" + $extra }
  $icon = 48
}
try {
  $sh = New-Object -ComObject WScript.Shell
  [void]$sh.Popup($msg, 0, 'HOPS helper', $icon + 4096)
} catch {
  $f = Join-Path $env:TEMP 'HOPS helper uninstall.txt'
  Set-Content -LiteralPath $f -Value $msg
  Start-Process -FilePath 'notepad.exe' -ArgumentList ('"' + $f + '"')
}
`, pid, psQuote(target), psQuote(dir), psQuote(finalMsg), psQuote(LeftoverText), psQuote(extra))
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

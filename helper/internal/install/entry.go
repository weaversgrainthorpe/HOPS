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

// removeLaterArgs are PowerShell's arguments to wait for process pid (the
// installed copy, uninstalling itself) to exit, then delete it and its
// folder. The script goes base64 UTF-16 in -EncodedCommand, so no quoting
// of the command line can go wrong.
func removeLaterArgs(pid int, target string) []string {
	script := fmt.Sprintf("Wait-Process -Id %d -ErrorAction SilentlyContinue; Start-Sleep -Milliseconds 500; "+
		"Remove-Item -LiteralPath %s -Force; Remove-Item -LiteralPath %s",
		pid, psQuote(target), psQuote(windowsDir(target)))
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	return []string{"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden",
		"-EncodedCommand", base64.StdEncoding.EncodeToString(b)}
}

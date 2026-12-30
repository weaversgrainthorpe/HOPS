package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// example is one of the harmless starter scripts a first install puts in
// the new HOPS actions folder, so there is something to try at once.
type example struct {
	Name string
	Body string
	Mode os.FileMode
}

// The comment every example starts with: whose the scripts are, and who is
// responsible for them (Jonathan, 2026-11-09; last two lines reworded 2026-11-12).
var exampleHeader = []string{
	"An example HOPS script.",
	"",
	"Scripts in this folder are yours. HOPS only runs them and shows what they print.",
	"What a script does, and that it is safe, correct and robust,",
	"is the responsibility of whoever wrote it.",
	"",
	"The HOPS helper made this file when it set up this folder. It won't put it",
	"back if you delete it, so you can delete it, or copy it to make your own.",
}

// starterNames are the starters' base names, the same on every system
// (Jonathan, 2026-11-11). None of them changes anything on the computer.
var starterNames = []string{"example-say-hello", "example-system-info", "example-slow-count", "example-fails"}

// unixStarters: what each starter runs after its header, as POSIX sh that
// works on Debian and macOS.
var unixStarters = map[string][]string{
	"example-say-hello": {
		`echo "Hello from the HOPS helper on $(uname -n), running as $(id -un)."`,
		`echo "This is an example. Delete it, or copy it to make your own."`,
		"exit 0",
	},
	"example-system-info": {
		`status=0`,
		`echo "Computer: $(uname -n)"`,
		`if command -v sw_vers >/dev/null 2>&1; then`,
		`  echo "System: $(sw_vers -productName) $(sw_vers -productVersion) ($(uname -s) $(uname -r))"`,
		`elif name=$(sed -n 's/^PRETTY_NAME=//p' /etc/os-release 2>/dev/null | tr -d "\"'") && [ -n "$name" ]; then`,
		`  echo "System: $name ($(uname -s) $(uname -r))"`,
		`else`,
		`  echo "System: $(uname -s) $(uname -r)"`,
		`fi`,
		`if up=$(uptime -p 2>/dev/null); then`,
		`  echo "Uptime: ${up#up }"`,
		`elif up=$(uptime); then`,
		`  echo "Uptime: $up" | tr -s ' '`,
		`else`,
		`  status=1`,
		`fi`,
		`echo "Free disk space on the main disk (/):"`,
		`df -h / || status=1`,
		`exit $status`,
	},
	"example-slow-count": {
		`i=1`,
		`while [ "$i" -le 10 ]; do`,
		`  echo "$i"`,
		`  if [ "$i" -lt 10 ]; then sleep 1; fi`,
		`  i=$((i + 1))`,
		`done`,
		`echo "Done."`,
		`exit 0`,
	},
	"example-fails": {
		`echo "Starting a run that fails on purpose."`,
		`echo "Error: this example always fails, to show what a failed run looks like." >&2`,
		`exit 3`,
	},
}

// windowsStarter is a starter's extension and body (after its header) on
// Windows: .bat where cmd does it simply, .ps1 where it needs PowerShell.
type windowsStarter struct {
	ext  string
	body []string
}

var windowsStarters = map[string]windowsStarter{
	"example-say-hello": {".bat", []string{
		"setlocal",
		`for /f "delims=" %%u in ('whoami') do set "ME=%%u"`,
		"setlocal EnableDelayedExpansion",
		"echo Hello from the HOPS helper on %COMPUTERNAME%, running as !ME!.",
		"echo This is an example. Delete it, or copy it to make your own.",
		"exit /b 0",
	}},
	"example-system-info": {".ps1", []string{
		"$ErrorActionPreference = 'Stop'",
		"$os = Get-CimInstance Win32_OperatingSystem",
		`"Computer: $env:COMPUTERNAME"`,
		`"System: $($os.Caption) $($os.Version)"`,
		"$up = (Get-Date) - $os.LastBootUpTime",
		`"Uptime: {0} days, {1} hours, {2} minutes" -f $up.Days, $up.Hours, $up.Minutes`,
		`$disk = Get-CimInstance Win32_LogicalDisk -Filter "DeviceID='$env:SystemDrive'"`,
		`"Free disk space on the system drive ({0}): {1:N1} GB of {2:N1} GB" -f $env:SystemDrive, ($disk.FreeSpace / 1GB), ($disk.Size / 1GB)`,
	}},
	"example-slow-count": {".ps1", []string{
		"for ($i = 1; $i -le 10; $i++) {",
		"    Write-Output $i",
		"    if ($i -lt 10) { Start-Sleep -Seconds 1 }",
		"}",
		`Write-Output "Done."`,
	}},
	"example-fails": {".bat", []string{
		"echo Starting a run that fails on purpose.",
		">&2 echo Error: this example always fails, to show what a failed run looks like.",
		"exit /b 3",
	}},
}

// starterScripts are the four starters for goos, in starterNames order:
// on Windows .bat or .ps1 with CRLF line ends, elsewhere executable sh
// scripts.
func starterScripts(goos string) []example {
	var out []example
	for _, n := range starterNames {
		out = append(out, starterScript(goos, n))
	}
	return out
}

func starterScript(goos, name string) example {
	if goos == "windows" {
		w := windowsStarters[name]
		var lines []string
		comment := "# "
		if w.ext == ".bat" {
			lines, comment = []string{"@echo off"}, "rem "
		}
		for _, h := range exampleHeader {
			lines = append(lines, strings.TrimRight(comment+h, " "))
		}
		lines = append(append(lines, ""), w.body...)
		return example{Name: name + w.ext, Body: strings.Join(lines, "\r\n") + "\r\n", Mode: 0o644}
	}
	lines := []string{"#!/bin/sh"}
	for _, h := range exampleHeader {
		lines = append(lines, strings.TrimRight("# "+h, " "))
	}
	lines = append(append(lines, ""), unixStarters[name]...)
	return example{Name: name + ".sh", Body: strings.Join(lines, "\n") + "\n", Mode: 0o755}
}

// writeExample puts ex in dir and returns its path. It never replaces a
// file that is already there (the person's own). A test replaces it.
var writeExample = func(dir string, ex example) (string, error) {
	p := filepath.Join(dir, ex.Name)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, ex.Mode)
	if err != nil {
		return "", err
	}
	_, werr := f.WriteString(ex.Body)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(p)
		return "", err
	}
	// The umask may have taken the execute bits away; the example must run.
	if err := os.Chmod(p, ex.Mode); err != nil {
		os.Remove(p)
		return "", err
	}
	return p, nil
}

// missingExamplesText names the examples that couldn't be written, and why.
// Nothing is kept to try them again: they are only something to try.
func missingExamplesText(goos, folder string, errs []ExampleErr) string {
	var lines []string
	for _, e := range errs {
		lines = append(lines, fmt.Sprintf("The example script %s couldn't be written (%s).", joinPath(goos, folder, e.Name), e.Err))
	}
	them := "it"
	if len(errs) > 1 {
		them = "them"
	}
	return strings.Join(lines, "\n") + " You don't need " + them + " to use HOPS."
}

// prepareFolder makes the HOPS actions folder (with any missing parents)
// and, when the folder is new, puts the starter scripts in it (one
// already there is the person's). It runs as the account (see
// Sys.AccountFolder), so it can only make and write what the account itself
// may. Each failed example write is reported in ExampleErrs; the folder and
// the other examples are still made.
//
// makePath makes the folder with any missing parents (nil: os.MkdirAll);
// on Windows it can make each with an ACL of its own (see walkCreate).
func prepareFolder(goos string, local func(string) string, folder string, makePath func(string) error) (FolderResult, error) {
	var fr FolderResult
	lf := local(folder)
	if makePath == nil {
		makePath = func(p string) error { return os.MkdirAll(p, 0o755) }
	}
	if _, err := os.Stat(lf); errors.Is(err, os.ErrNotExist) {
		if err := makePath(lf); err != nil {
			return fr, err
		}
		fr.Made = true
	} else if err != nil {
		return fr, err
	}
	if st, err := os.Stat(lf); err != nil {
		return fr, err
	} else if !st.IsDir() {
		return fr, errors.New("it isn't a folder")
	}
	if !fr.Made {
		return fr, nil
	}
	for _, ex := range starterScripts(goos) {
		if _, err := writeExample(lf, ex); err != nil {
			fr.ExampleErrs = append(fr.ExampleErrs, ExampleErr{Name: ex.Name, Err: err.Error()})
			continue
		}
		fr.Examples = append(fr.Examples, joinPath(goos, folder, ex.Name))
	}
	return fr, nil
}

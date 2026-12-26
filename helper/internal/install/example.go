package install

import (
	"encoding/json"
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

// pendingExampleFile, in the helper's own settings folder, records the
// examples whose write failed, so the next install (the update line) tries
// those again (only those: one the person deleted stays deleted), and only
// when it keeps the HOPS actions folder settings.json held (an install
// naming another folder drops it: a new folder gets every starter). It
// goes with the helper's other files on uninstall, so after that a kept
// folder is the person's and gets no example.
const pendingExampleFile = "example.pending"

// pendingRecord is the note: the file names only. The folder is the one
// in settings.json, never a second copy here.
type pendingRecord struct {
	Names []string `json:"names"`
}

// examples keeps the pending-example note, in the helper's settings
// folder (written only by the install, as the administrator). Paths are the
// target's own; local turns one into where it is on this disk (itself,
// except in tests).
type examples struct {
	goos      string
	local     func(string) string
	configDir string // the helper's own settings folder
}

func (x examples) record() string { return x.local(joinPath(x.goos, x.configDir, pendingExampleFile)) }

// pendingExample is the file names of the examples still to be written. A
// note that is there but can't be read, or names none, is an error (the
// retry is lost, and the person is told); it is removed so it doesn't warn
// on every update.
func (x examples) pendingExample() ([]string, bool, error) {
	b, err := os.ReadFile(x.record())
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	var r pendingRecord
	if err == nil {
		if err = json.Unmarshal(b, &r); err == nil && len(r.Names) == 0 {
			err = errors.New("it names no example script")
		}
	}
	if err != nil {
		x.dropPending()
		return nil, false, fmt.Errorf("The note of example scripts still to write, %s, can't be read (%v), so none is retried.", x.record(), err)
	}
	return r.Names, true, nil
}

// dropPending forgets a pending example.
func (x examples) dropPending() { os.Remove(x.record()) }

// missingExamplesText names the examples that couldn't be written and
// won't be retried (a failed first install took the retry note away).
func missingExamplesText(goos, folder string, errs []ExampleErr) string {
	var lines []string
	for _, e := range errs {
		lines = append(lines, fmt.Sprintf("The example script %s couldn't be written either: %s.", joinPath(goos, folder, e.Name), e.Err))
	}
	return strings.Join(lines, " ")
}

// failed is the warning for examples that couldn't be written; the
// attempt is recorded so the next install (the update line) tries those
// again.
func (x examples) failed(folder string, errs []ExampleErr) string {
	var lines, names []string
	for _, e := range errs {
		lines = append(lines, fmt.Sprintf("The example script %s couldn't be written: %s.", joinPath(x.goos, folder, e.Name), e.Err))
		names = append(names, e.Name)
	}
	w := strings.Join(lines, "\n") + " Run the install command again to try again."
	b, _ := json.Marshal(pendingRecord{Names: names})
	if err := writeFileAtomic(x.record(), b, 0o600); err != nil {
		w += fmt.Sprintf(" (The retry couldn't be recorded either: %v.)", err)
	}
	return w
}

// prepareFolder makes the HOPS actions folder (with any missing parents)
// and, when the folder is new, puts the starter scripts in it; in a folder
// already there, only those named in retry (an earlier failed write). It
// never writes over a file of that name already there (the person's). It
// runs as the account (see Sys.AccountFolder), so it can only make and
// write what the account itself may. Each failed example write is reported
// in ExampleErrs; the folder and the other examples are still made.
//
// makePath makes the folder with any missing parents (nil: os.MkdirAll);
// on Windows it can make each with an ACL of its own (see walkCreate).
func prepareFolder(goos string, local func(string) string, folder string, retry []string, makePath func(string) error) (FolderResult, error) {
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
	want := map[string]bool{}
	for _, n := range retry {
		want[n] = true
	}
	for _, ex := range starterScripts(goos) {
		if !fr.Made && !want[ex.Name] {
			continue
		}
		p := joinPath(goos, folder, ex.Name)
		if _, err := os.Lstat(local(p)); err == nil {
			continue
		}
		if _, err := writeExample(lf, ex); err != nil {
			fr.ExampleErrs = append(fr.ExampleErrs, ExampleErr{Name: ex.Name, Err: err.Error()})
			continue
		}
		fr.Examples = append(fr.Examples, p)
	}
	return fr, nil
}

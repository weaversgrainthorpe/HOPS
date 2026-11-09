package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// example is the harmless script a first install puts in the new HOPS
// actions folder, so there is something to try at once.
type example struct {
	Name string
	Body string
	Mode os.FileMode
}

// The comment every example starts with: whose the scripts are, and who is
// responsible for them (Jonathan, 2026-11-09).
var exampleHeader = []string{
	"An example HOPS script.",
	"",
	"Scripts in this folder are yours. HOPS only runs them and shows what they print.",
	"What a script does, and that it is safe, correct and robust,",
	"is the responsibility of whoever wrote it.",
	"",
	"The HOPS helper made this file when it was first installed. It never makes it",
	"again, so you can delete it, or copy it to make your own.",
}

// exampleScript is the example for goos: a .bat on Windows, an executable
// sh script elsewhere. Both print two lines and exit 0.
func exampleScript(goos string) example {
	if goos == "windows" {
		lines := []string{"@echo off"}
		for _, h := range exampleHeader {
			lines = append(lines, strings.TrimRight("rem "+h, " "))
		}
		lines = append(lines, "",
			"echo Hello from the HOPS helper on %COMPUTERNAME%.",
			"echo This is an example. Delete it, or copy it to make your own.",
			"exit /b 0")
		return example{Name: "Example - say hello.bat", Body: strings.Join(lines, "\r\n") + "\r\n", Mode: 0o644}
	}
	lines := []string{"#!/bin/sh"}
	for _, h := range exampleHeader {
		lines = append(lines, strings.TrimRight("# "+h, " "))
	}
	lines = append(lines, "",
		`echo "Hello from the HOPS helper on $(uname -n)."`,
		`echo "This is an example. Delete it, or copy it to make your own."`,
		"exit 0")
	return example{Name: "example-say-hello.sh", Body: strings.Join(lines, "\n") + "\n", Mode: 0o755}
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

// pendingExampleFile, in the helper's own folder, records an example whose
// write failed, so the next run of the download tries again. It goes with
// the helper's other files on uninstall, so after that a kept folder is the
// person's and gets no example.
const pendingExampleFile = "example.pending"

type pendingRecord struct {
	Folder string `json:"folder"`
}

// pendingExample is the folder of an example still to be written.
func (in *Installer) pendingExample() (string, bool) {
	b, err := os.ReadFile(filepath.Join(in.ConfigDir, pendingExampleFile))
	if err != nil {
		return "", false
	}
	var r pendingRecord
	if json.Unmarshal(b, &r) != nil || r.Folder == "" {
		return "", false
	}
	return r.Folder, true
}

// putExample writes the example into folder. A file of that name already
// there is the person's and is kept. If the write fails the install still
// goes on: res.Warning names the file and the error, and the attempt is
// recorded as pending for the next run.
func (in *Installer) putExample(folder string, res *Result) {
	ex := exampleScript(runtime.GOOS)
	p := filepath.Join(folder, ex.Name)
	rec := filepath.Join(in.ConfigDir, pendingExampleFile)
	if _, err := os.Lstat(p); err == nil {
		os.Remove(rec)
		return
	}
	written, err := writeExample(folder, ex)
	if err == nil {
		res.Example = written
		if rerr := os.Remove(rec); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			res.Warning = fmt.Sprintf("The example script was written, but its retry note %s couldn't be removed: %v.", rec, rerr)
		}
		return
	}
	res.Warning = fmt.Sprintf("The example script %s couldn't be written: %v. Run the download again to try again.", p, err)
	b, _ := json.Marshal(pendingRecord{Folder: folder})
	if merr := os.MkdirAll(in.ConfigDir, 0o700); merr != nil {
		res.Warning += fmt.Sprintf(" (Its retry couldn't be recorded either: %v.)", merr)
	} else if werr := os.WriteFile(rec, b, 0o600); werr != nil {
		res.Warning += fmt.Sprintf(" (Its retry couldn't be recorded either: %v.)", werr)
	}
}

package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// pendingExampleFile, in the helper's own settings folder, records an
// example whose write failed, so the next install (the update line) tries
// again. It goes with the helper's other files on uninstall, so after that
// a kept folder is the person's and gets no example.
const pendingExampleFile = "example.pending"

type pendingRecord struct {
	Folder string `json:"folder"`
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

// pendingExample is the folder of an example still to be written.
func (x examples) pendingExample() (string, bool) {
	b, err := os.ReadFile(x.record())
	if err != nil {
		return "", false
	}
	var r pendingRecord
	if json.Unmarshal(b, &r) != nil || r.Folder == "" {
		return "", false
	}
	return r.Folder, true
}

// dropPending forgets a pending example.
func (x examples) dropPending() { os.Remove(x.record()) }

// failed is the warning for an example that couldn't be written; the
// attempt is recorded so the next install (the update line) tries again.
func (x examples) failed(folder, why string) string {
	p := joinPath(x.goos, folder, exampleScript(x.goos).Name)
	w := fmt.Sprintf("The example script %s couldn't be written: %s. Run the install line again to try again.", p, why)
	b, _ := json.Marshal(pendingRecord{Folder: folder})
	if err := writeFileAtomic(x.record(), b, 0o600); err != nil {
		w += fmt.Sprintf(" (Its retry couldn't be recorded either: %v.)", err)
	}
	return w
}

// prepareFolder makes the HOPS actions folder (with any missing parents)
// and, when the folder is new or example is set, puts the example script
// in it, never over a file of that name already there (the person's). It
// runs as the account (see Sys.AccountFolder), so it can only make and
// write what the account itself may. A failed example write is reported
// in ExampleErr; the folder is still made.
//
// mkdir makes the folder itself once its parents exist (nil: os.Mkdir);
// on Windows it can make it with an ACL of its own in the same step.
func prepareFolder(goos string, local func(string) string, folder string, example bool, mkdir func(string) error) (FolderResult, error) {
	var fr FolderResult
	lf := local(folder)
	if mkdir == nil {
		mkdir = func(p string) error { return os.Mkdir(p, 0o755) }
	}
	if _, err := os.Stat(lf); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(lf), 0o755); err != nil {
			return fr, err
		}
		if err := mkdir(lf); err != nil {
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
	if !fr.Made && !example {
		return fr, nil
	}
	ex := exampleScript(goos)
	p := joinPath(goos, folder, ex.Name)
	if _, err := os.Lstat(local(p)); err == nil {
		return fr, nil
	}
	if _, err := writeExample(lf, ex); err != nil {
		fr.ExampleErr = err.Error()
		return fr, nil
	}
	fr.Example = p
	return fr, nil
}

package install

import (
	"errors"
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

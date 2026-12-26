package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// askMacProcess asks macOS for a running program's file and arguments, and lsof (part of macOS) for the folder it
// runs in. macOS tells only of the account's own programs, or of all of them with sudo.
func askMacProcess(pid int) (macProcess, bool) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return macProcess{}, false
	}
	var p macProcess
	var ok bool
	if p.exe, p.argv, ok = parseProcArgs2(raw); !ok {
		return macProcess{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output() // #nosec G204 -- fixed arguments and a number
	if err != nil {
		return p, true // the search says "couldn't tell its data folder" when it needed the folder
	}
	for line := range strings.Lines(string(out)) {
		if dir, isName := strings.CutPrefix(strings.TrimRight(line, "\n"), "n"); isName && filepath.IsAbs(dir) {
			p.dir = dir
		}
	}
	if p.exe != "" && !filepath.IsAbs(p.exe) { // the file as it was typed, taken from the folder it runs in
		if p.dir == "" {
			p.exe = ""
		} else {
			p.exe = filepath.Join(p.dir, p.exe)
		}
	}
	return p, true
}

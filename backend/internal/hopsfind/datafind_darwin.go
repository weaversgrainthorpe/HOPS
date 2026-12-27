package hopsfind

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
func askMacProcess(pid int) (MacProcess, bool) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return MacProcess{}, false
	}
	var p MacProcess
	var ok bool
	if p.Exe, p.Argv, ok = parseProcArgs2(raw); !ok {
		return MacProcess{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output() // #nosec G204 -- fixed arguments and a number
	if err != nil {
		return p, true // the search says "couldn't tell its data folder" when it needed the folder
	}
	for line := range strings.Lines(string(out)) {
		if dir, isName := strings.CutPrefix(strings.TrimRight(line, "\n"), "n"); isName && filepath.IsAbs(dir) {
			p.Dir = dir
		}
	}
	if p.Exe != "" && !filepath.IsAbs(p.Exe) { // the file as it was typed, taken from the folder it runs in
		if p.Dir == "" {
			p.Exe = ""
		} else {
			p.Exe = filepath.Join(p.Dir, p.Exe)
		}
	}
	return p, true
}

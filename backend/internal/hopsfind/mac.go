package hopsfind

import (
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// mac is a Mac to look for HOPS on: what its own tools (all part of macOS) answer, read here and in launchd.go, so that it
// is tested on every system. Asking them is all that is left for a Mac itself (datafind_darwin.go).
type mac struct {
	library string // the folder with the computer's own launchd jobs: /Library

	// run is what a tool prints. When it fails, that is everything it printed, and err says no more than that it failed; a
	// tool that couldn't be run at all, or took too long, has printed nothing.
	run  func(tool string, args ...string) ([]byte, error)
	args func(pid int) ([]byte, error) // macOS's answer to kern.procargs2, see parseProcArgs2
}

// macProgramDirs are where launchd looks for a program that a job gives with no folder.
var macProgramDirs = []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}

// toldWhy is why a tool failed: what it printed, or else err.
func toldWhy(printed []byte, err error) error {
	for line := range strings.Lines(string(printed)) {
		if line = strings.TrimSpace(line); line != "" && line != "Bad request." { // launchctl's first line, before the reason
			return errors.New(line)
		}
	}
	return err
}

// ---- running programs ----

// running is Search.Running on a Mac. ps lists the programs, but not where each file is, nor the arguments as they were
// given: it shows them with a space in between. macOS itself tells both, and lsof the folder each runs in.
func (m mac) running() ([]Proc, []string, error) {
	list, listErr := m.programs()
	for i := range list {
		list[i].Exe, list[i].Args, list[i].Err = m.startedWith(list[i].PID)
	}
	folders, foldersErr := m.folders()
	unsure := false
	for i := range list {
		p := &list[i]
		p.Dir = folders[p.PID]
		p.placeIn(p.Dir, foldersErr)
		unsure = unsure || p.Err != nil
	}
	if unsure { // most often it has ended since, as ps itself has
		still, _ := m.programs() // when it fails there is nothing in it, and each stays a line of its own
		if len(still) > 0 {
			list = slices.DeleteFunc(list, func(p Proc) bool {
				return p.Err != nil && !slices.ContainsFunc(still, func(s Proc) bool { return s.PID == p.PID })
			})
		}
	}
	return list, nil, listErr
}

// programs is every running program by ps, with what could be read when it isn't whole. (-o once for each: with several
// in one, what follows a = may be taken for a heading.)
func (m mac) programs() ([]Proc, error) {
	out, err := m.run("/bin/ps", "-axww", "-o", "pid=", "-o", "ppid=", "-o", "stat=", "-o", "user=", "-o", "comm=")
	if err != nil {
		return nil, toldWhy(out, err)
	}
	var list []Proc
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		pid, parent, numbers := 0, 0, errors.New("too short")
		if len(f) >= 4 {
			var pidErr, parentErr error
			pid, pidErr = strconv.Atoi(f[0])
			parent, parentErr = strconv.Atoi(f[1])
			numbers = errors.Join(pidErr, parentErr)
		}
		if numbers != nil {
			err = errors.New(Textf("ps answered with a line that can't be read: %s", strconv.Quote(strings.TrimSpace(line))))
			continue
		}
		if pid == 0 || strings.HasPrefix(f[2], "Z") {
			continue // macOS itself, or one that has ended
		}
		list = append(list, Proc{PID: pid, Parent: parent, User: f[3], Name: strings.Join(f[4:], " ")})
	}
	return list, err
}

// startedWith is a program's file, as it was typed, and its arguments. The file may be known when they aren't: a program
// can write over them.
func (m mac) startedWith(pid int) (exe string, args []string, err error) {
	raw, err := m.args(pid)
	if err != nil {
		return "", nil, fmt.Errorf("macOS didn't tell how it was started: %w", err)
	}
	exe, argv, ok := parseProcArgs2(raw)
	if ok {
		return exe, argv[1:], nil
	}
	if len(raw) > 4 {
		exe, _, _ = strings.Cut(string(raw[4:]), "\x00")
	}
	return exe, nil, errors.New("what macOS tells of how it was started can't be read")
}

// placeIn fills in the folder a program runs in where the file or the data folder it was started with needs it. Without
// it, a data folder is never guessed at.
func (p *Proc) placeIn(dir string, dirErr error) {
	typed := p.Exe != "" && !filepath.IsAbs(p.Exe)
	given, _ := readArgs(p.Args)
	data := given["data"]
	switch {
	case dir != "" && typed:
		p.Exe = filepath.Join(dir, p.Exe)
	case dir == "" && (typed || p.Err == nil && data != "" && !filepath.IsAbs(data)):
		p.Err = errors.New("macOS didn't tell the folder it runs in")
		if dirErr != nil {
			p.Err = fmt.Errorf("%w: %w", p.Err, dirErr)
		}
		if typed {
			p.Exe = ""
		}
	}
}

// folders is the folder each program runs in, by lsof: one call for all, as each takes long.
func (m mac) folders() (map[int]string, error) {
	out, err := m.run("/usr/sbin/lsof", "-d", "cwd", "-Fn")
	folders := foldersOf(out)
	if err != nil && len(folders) == 0 { // it also says that it failed when it left only one out
		return nil, toldWhy(out, err)
	}
	return folders, nil
}

// foldersOf reads "lsof -Fn": a line p and its number for each program, then one n and the folder.
func foldersOf(answer []byte) map[int]string {
	folders := map[int]string{}
	pid := 0
	for line := range strings.Lines(string(answer)) {
		line = strings.TrimRight(line, "\n")
		if number, ok := strings.CutPrefix(line, "p"); ok {
			pid, _ = strconv.Atoi(number) // 0 is no program's
		}
		if dir, ok := strings.CutPrefix(line, "n"); ok && filepath.IsAbs(dir) {
			folders[pid] = spelledByte.ReplaceAllStringFunc(dir, func(s string) string {
				b, _ := hex.DecodeString(s[2:]) // the pattern lets nothing else through
				return string(b)
			})
		}
	}
	return folders
}

// spelledByte is how lsof writes a byte of a letter that isn't plain English (é is \xc3\xa9).
var spelledByte = regexp.MustCompile(`\\x[0-9a-f]{2}`)

// ---- folders macOS keeps private ----

// macIsHOPS is IsHOPS on a Mac.
func macIsHOPS(program string) (bool, error) {
	hops, err := IsHOPS(program)
	return hops, macReason(err)
}

// macReason is err, or for a folder that macOS keeps even from root (Documents, Desktop, Downloads) where to allow it.
func macReason(err error) error {
	if errors.Is(err, syscall.EPERM) {
		return errors.New("macOS keeps it private until Terminal is turned on in System Settings › Privacy & Security › Full Disk Access; over SSH, " +
			`until "Allow full disk access for remote users" is on, in System Settings › General › Sharing, with the i beside Remote Login`)
	}
	return err
}

//go:build !windows

package selfinstall

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The tools of the system, as Linux and a Mac have them.

// tools are what a Sys has done by the system's own programs. The tests replace the fields.
type tools struct {
	tool  func(name string) (string, error) // the full path of one of the system's tools
	run   func(limit time.Duration, program string, args ...string) (out, said string, err error)
	note  func(string)    // for the installer's log
	noted map[string]bool // what it was told
}

func theTools(note func(string)) tools {
	return tools{tool: systemTool, run: runTool, note: note, noted: map[string]bool{}}
}

// toolDirs are the only folders a tool that root runs is taken from: never PATH, which sudo may keep from the account
// that typed the command.
var toolDirs = []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"}

// systemTool is the full path of name in toolDirs, or a *noToolError.
func systemTool(name string) (string, error) {
	for _, d := range toolDirs {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return p, nil
		}
	}
	return "", &noToolError{name}
}

type noToolError struct{ name string }

func (e *noToolError) Error() string {
	return "this computer has no program " + named(e.name) + " in " + strings.Join(toolDirs, ", ")
}

func isMissing(err error) bool {
	var none *noToolError
	return errors.As(err, &none)
}

// toolError is a tool that failed.
type toolError struct {
	line  string // the command
	said  string // on its error output, on one line; "" when it said nothing
	code  int    // its exit code, -1 when it didn't get as far
	cause error
}

func (e *toolError) Error() string {
	if e.said != "" {
		return e.line + ": " + e.cause.Error() + " (" + e.said + ")"
	}
	return e.line + ": " + e.cause.Error()
}
func (e *toolError) Unwrap() error { return e.cause }

// failed is couldnt for what a tool did: its reason is in the tool's own words.
func failed(what string, err error) error {
	reason := ""
	var tool *toolError
	var words *problem
	switch {
	case errors.As(err, &words), isMissing(err):
		reason = err.Error()
	case errors.As(err, &tool) && tool.said != "":
		reason = "this computer's reason is " + named(tool.said)
	default:
		reason = why(err)
	}
	return &problem{"couldn't " + what + ": " + reason, err}
}

const (
	askLimit    = 30 * time.Second // for a tool that only looks, or makes a small change
	changeLimit = 5 * time.Minute  // to start or stop a service: systemd's own limit is 90 seconds, unless its file says more
)

// runTool runs a tool and gives what it printed, and apart from that what it said on its error output, on one line: that is
// in the error too. It gets no environment of the person's, and speaks English.
func runTool(limit time.Duration, program string, args ...string) (out, said string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...) // #nosec G204 -- a tool of the system's by its full path, never through a shell
	cmd.Env = []string{"PATH=" + strings.Join(toolDirs, ":"), "LC_ALL=C.UTF-8"}
	cmd.Dir = "/"
	cmd.WaitDelay = time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl+C in the terminal is for this program, which says what it means
	var printed, aside bytes.Buffer
	cmd.Stdout, cmd.Stderr = &printed, &aside
	err = cmd.Run()
	out, said = printed.String(), strings.Join(strings.Fields(aside.String()), " ")
	if err == nil {
		return out, said, nil
	}
	e := &toolError{line: strings.Join(append([]string{program}, args...), " "), said: said, code: -1, cause: err}
	if ctx.Err() != nil {
		e.cause, e.said = errors.Join(ctx.Err(), err), "it took longer than "+hopstime.DurationWords(limit)
	} else if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		e.code = exit.ExitCode()
	}
	return out, said, e
}

// use runs a tool by its name. What it says besides its answer goes to note, once: many are asked again and again.
func (s *tools) use(limit time.Duration, name string, args ...string) (string, error) {
	path, err := s.tool(name)
	if err != nil {
		return "", err
	}
	out, said, err := s.run(limit, path, args...)
	if err == nil && said != "" {
		line := strings.Join(append([]string{name}, args...), " ") + " said: " + named(said)
		if !s.noted[line] {
			s.noted[line] = true
			s.note(line)
		}
	}
	return out, err
}

func exitCode(err error) int {
	var tool *toolError
	if errors.As(err, &tool) {
		return tool.code
	}
	return -1
}

// ---- running programs ----

const (
	watchFor  = 10 * time.Second // that nothing starts it again
	endLimit  = time.Minute      // to end after it was asked to: it may be finishing a backup
	logLines  = 200              // the most that is shown of a log
	mostOfLog = 64 << 10
)

// process is a running program that is held on to, so that a signal can't reach another one that gets its number.
type process interface {
	Signal(os.Signal) error // os.ErrProcessDone when it has ended
	Release() error
}

// openProcess holds on to a process: by a pidfd, or on a Linux without them (before 5.3) by its number alone.
func openProcess(pid int) (process, error) { return os.FindProcess(pid) }

func couldntDo(what string, err error) error {
	return &problem{"couldn't " + what + ": " + why(err), err}
}

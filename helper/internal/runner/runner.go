// Package runner runs actions and keeps their output for live and late
// viewers.
//
// Each run keeps the last capBytes of output, where each line costs its bytes,
// its newline and a fixed 48-byte overhead, so memory stays bounded even for
// millions of empty lines. With 1 KiB lines a 1 MiB cap keeps about 977 KiB
// of text; with 1-byte lines about 21,000 lines. What is dropped is reported
// once, at the start of a replay, as "… earlier output trimmed (N KB)". Ended
// runs are kept for 10 minutes so a reloaded page can still show how a run
// ended.
package runner

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/actions"
	"github.com/weaversgrainthorpe/HOPS/helper/internal/words"
)

// Run statuses (end.status), as in the Fixed decisions.
const (
	StatusFinished      = "finished"
	StatusFailed        = "failed"
	StatusStopped       = "stopped"
	StatusTimedOut      = "timed-out"
	StatusCouldNotStart = "could-not-start"
	StatusMissingAction = "missing-action"
)

// StateRunning is RunInfo.State for an active run; an ended run's State is
// its end status.
const StateRunning = "running"

const (
	maxLine    = 64 << 10         // a longer line is split
	keepEnded  = 10 * time.Minute // ended runs stay listed this long
	killGrace  = 3 * time.Second  // SIGTERM, then SIGKILL after this
	waitDelay  = 2 * time.Second  // after the script exits, how long a leftover child may hold its output open
	liveBuffer = 256              // events queued per live subscriber before it is cut off

	// eventOverhead is what each kept line costs against the cap beyond its
	// output bytes: the Event value and the string header. Counting it means
	// the cap bounds memory too, even for millions of empty lines.
	eventOverhead = 48
)

// ErrUnknownRun is returned for a run ID the runner does not have.
var ErrUnknownRun = errors.New("no such run")

// Event is one item of a run's output stream. Seq numbers a run's lines and
// its end from 1, in order: a subscriber that reconnects skips what it
// already has by Seq.
//
// The one exception is the trimmed note at the start of a replay. It is not a
// line of its own: it borrows the Seq of the last dropped line (the one just
// before the first kept line), so a subscriber that already saw that line
// skips the note, and one that did not sees it as the marker of a gap. Its KB
// figure is everything dropped since the run began, not just what that
// subscriber missed, so a client should present it as "some output is
// missing here", not as an exact count of what it lost.
type Event struct {
	Seq  uint64   `json:"seq"`
	Kind string   `json:"kind"` // out | err | end
	Line string   `json:"line,omitempty"`
	End  *EndInfo `json:"end,omitempty"`
}

// leftRunningWords begin a stopped run's reason when some of its processes
// couldn't be stopped. HOPS tells a signed-out viewer by them that something
// may still be running, and has its own copy (backend/internal/helpers/runs.go),
// which a test there holds to these: they come first in the reason.
const leftRunningWords = "Some of the script's processes couldn't be stopped"

// EndInfo is how a run ended.
type EndInfo struct {
	Status     string `json:"status"`
	ExitCode   *int   `json:"exitCode,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Reason     string `json:"reason,omitempty"`
}

// RunInfo describes an active run, or one that ended in the last 10 minutes.
type RunInfo struct {
	RunID     string    `json:"runId"`
	Action    string    `json:"action"`
	StartedAt time.Time `json:"startedAt"`
	State     string    `json:"state"`
	End       *EndInfo  `json:"end,omitempty"`
}

// DefaultMaxRunning is how many scripts the helper runs at once.
const DefaultMaxRunning = 16

// ErrTooManyRuns is Start's answer when MaxRunning runs are already going.
var ErrTooManyRuns = errors.New("this computer is already running 16 scripts for HOPS. Wait for one to finish, then try again")

// Runner starts runs and holds their output.
type Runner struct {
	// MaxRunning is how many runs may be going at once (DefaultMaxRunning
	// from New; 0 or less means the default).
	MaxRunning int

	// Logf writes the helper's log: the OS's own error when a run can't
	// start (the run's reason says it in plain words). Nil is log.Printf.
	Logf func(format string, args ...any)

	// LogPath is where the helper's log is on this computer (its state
	// folder's helper.log): a run's reason names it, so the admin knows
	// where to look. Set by the program at start.
	LogPath string

	// consoleText (Windows) reads text in the console's character set; nil
	// elsewhere.
	consoleText func(string) (string, error)

	capBytes int
	goos     string
	now      func() time.Time // injectable for tests

	// beforeLaunch, when set by a test, runs after the run is counted and
	// before the process starts. Nil in the product.
	beforeLaunch func(runID string)

	mu   sync.Mutex
	runs map[string]*run
}

type subscriber struct {
	ch chan Event
}

type run struct {
	id, action string
	started    time.Time

	// Guarded by Runner.mu.
	events     []Event // out/err events; events[head:] are kept
	head       int
	cost       int    // cap cost of events[head:]: output bytes plus overhead
	dropped    int64  // output bytes (newlines included) trimmed from the front
	seq        uint64 // the last Seq given out
	subs       map[*subscriber]struct{}
	end        *EndInfo
	ended      time.Time
	exited     bool   // the process has exited; a stop now is too late
	stopReason string // StatusStopped or StatusTimedOut once a stop was asked for
	killDone   chan struct{}
	killErr    error // why some processes could not be stopped
	tree       *procTree
	timer      *time.Timer
	// startDetail is the OS's own error when it couldn't start, for the
	// helper's log only (set by launch).
	startDetail string
}

// New returns a runner that keeps the last capBytes of each run's output.
// Each kept line costs its bytes, its newline and a fixed overhead.
func New(capBytes int) *Runner {
	return &Runner{
		MaxRunning:  DefaultMaxRunning,
		consoleText: consoleText,
		capBytes:    capBytes,
		goos:        runtime.GOOS,
		now:         time.Now,
		runs:        map[string]*run{},
	}
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Start runs a from folder. (HOPS keeps to one run per tile; each run it asks
// for is a new one here.)
//
// A run that can't start still gets an ID: it ends at once with
// missing-action (no such file now, or a.File empty because no action has
// that name) or could-not-start (with the reason), so the caller shows the
// outcome the same way as any other end. err is only for a bad request (a file
// name that is not a plain name in the folder) and ErrTooManyRuns.
// stopAfter 0 means no time limit.
//
// The run is counted under the lock, but the file checks and the process
// start happen outside it, so a slow start never stalls other runs.
func (r *Runner) Start(a actions.Action, folder string, stopAfter time.Duration) (runID string, err error) {
	if a.File != "" {
		if err := actions.CheckFile(a.File); err != nil {
			return "", err
		}
	}
	id, err := newID()
	if err != nil {
		return "", fmt.Errorf("making a run ID: %w", err)
	}
	name := a.Name
	if name == "" {
		name = a.File
	}

	r.mu.Lock()
	r.pruneLocked()
	limit := r.MaxRunning
	if limit <= 0 {
		limit = DefaultMaxRunning
	}
	running := 0
	for _, ru := range r.runs {
		if ru.end == nil {
			running++
		}
	}
	if running >= limit {
		r.mu.Unlock()
		return "", ErrTooManyRuns
	}
	ru := &run{id: id, action: name, started: r.now(), subs: map[*subscriber]struct{}{}}
	r.runs[id] = ru
	r.mu.Unlock()

	if r.beforeLaunch != nil {
		r.beforeLaunch(id)
	}
	cmd, outW, errW, tree, status, reason := r.launch(ru, a, folder)
	if tree == nil && ru.startDetail != "" {
		r.logf("%q couldn't start (run %s): %s (%s)", name, id, reason, ru.startDetail)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if tree == nil {
		r.finishLocked(ru, &EndInfo{Status: status, Reason: reason})
		return id, nil
	}
	ru.tree = tree
	if stopAfter > 0 {
		ru.timer = time.AfterFunc(stopAfter, func() { r.kill(ru, StatusTimedOut) })
	}
	if ru.stopReason != "" { // stopped while it was starting
		r.startKillLocked(ru)
	}
	go r.wait(ru, a.File, cmd, outW, errW)
	return id, nil
}

// launch checks the file and starts the process. On failure tree is nil and
// status and reason say why.
func (r *Runner) launch(ru *run, a actions.Action, folder string) (cmd *exec.Cmd, outW, errW *lineWriter, tree *procTree, status, reason string) {
	fail := func(s, why string) (*exec.Cmd, *lineWriter, *lineWriter, *procTree, string, string) {
		return nil, nil, nil, nil, s, why
	}
	if fi, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
		return fail(StatusMissingAction, actions.FolderMissingWords(folder))
	} else if err != nil {
		ru.startDetail = actions.OSErrText(err)
		return fail(StatusCouldNotStart, actions.FolderUnreadableWords(folder, r.goos, err))
	} else if !fi.IsDir() {
		return fail(StatusCouldNotStart, actions.FolderIsAFileWords(folder))
	}
	if why := actions.FolderTrust(folder, r.goos); why != "" {
		return fail(StatusCouldNotStart, why)
	}
	if a.File == "" {
		// Not found may only mean the folder can't be listed (macOS lets
		// a service see that a folder is there but not read it).
		if err := readable(folder); err != nil {
			ru.startDetail = actions.OSErrText(err)
			return fail(StatusCouldNotStart, actions.FolderUnreadableWords(folder, r.goos, err))
		}
		return fail(StatusMissingAction, "That computer's HOPS actions folder has no script called "+words.Quoted(a.Name)+".")
	}
	path := filepath.Join(folder, a.File)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fail(StatusMissingAction, fmt.Sprintf("The script %s is no longer in the HOPS actions folder (%s).", a.File, folder))
	}
	if err != nil {
		ru.startDetail = actions.OSErrText(err)
		return fail(StatusCouldNotStart, actions.FileUnreadableWords(a.File, folder, r.goos, err))
	}
	if info.IsDir() {
		return fail(StatusCouldNotStart, fmt.Sprintf("%s is a folder, not a script.", a.File))
	}
	if why := actions.FileTrust(path, r.goos); why != "" {
		return fail(StatusCouldNotStart, why)
	}
	cmd, err = actions.Command(a, folder, r.goos)
	if err != nil {
		var ue *actions.UnreadableError
		if errors.As(err, &ue) {
			ru.startDetail = ue.Detail
		}
		return fail(StatusCouldNotStart, err.Error())
	}
	if cmd.Err != nil {
		ru.startDetail = cmd.Err.Error()
		var ee *exec.Error
		if errors.As(cmd.Err, &ee) {
			return fail(StatusCouldNotStart, fmt.Sprintf("The HOPS helper couldn't find the program %s on that computer, which it needs to run %s. Check that %s is installed there.", ee.Name, a.File, ee.Name))
		}
		return fail(StatusCouldNotStart, r.cantStartWords(a.File))
	}
	outW = newLineWriter(func(s string) { r.emit(ru, "out", r.lineText(s)) })
	errW = newLineWriter(func(s string) { r.emit(ru, "err", r.lineText(s)) })
	start := func(cmd *exec.Cmd) (*procTree, error) {
		cmd.Stdout, cmd.Stderr = outW, errW
		cmd.WaitDelay = waitDelay
		prepare(cmd)
		return startTree(cmd)
	}
	tree, err = start(cmd)
	if errors.Is(err, syscall.ENOEXEC) {
		// No #! line: a shell runs such a script with sh, so it works by hand.
		sh := actions.ShCommand(a, folder, r.goos)
		if sh == nil {
			ru.startDetail = err.Error()
			return fail(StatusCouldNotStart, noFirstLineWords(a.File))
		}
		cmd = sh
		tree, err = start(cmd)
	}
	if err != nil {
		ru.startDetail = err.Error()
		if r.goos == "windows" && errors.Is(err, errorElevationRequired) {
			return fail(StatusCouldNotStart, needsAdminWords(a.File))
		}
		return fail(StatusCouldNotStart, r.cantStartWords(a.File))
	}
	return cmd, outW, errW, tree, "", ""
}

// LogWords is where the admin finds the OS's own error a run's reason
// leaves out: "the HOPS helper's log, <LogPath> on that computer,", put
// before "says why.". Without a LogPath (a test's runner) it names only
// the file.
func (r *Runner) LogWords() string {
	if r.LogPath == "" {
		return "the HOPS helper's log (helper.log) on that computer"
	}
	return "the HOPS helper's log, " + r.LogPath + " on that computer,"
}

// errorElevationRequired is Windows' ERROR_ELEVATION_REQUIRED: the program
// itself says it runs only as administrator.
const errorElevationRequired = syscall.Errno(740)

// needsAdminWords: a program that runs only as administrator can't run from a
// tile, as scripts get the account's ordinary rights (running it by hand would
// work, after Windows' question, so cantStartWords would mislead).
func needsAdminWords(file string) string {
	return fmt.Sprintf("%s runs only as administrator, so it wasn't run: scripts on that computer run with the account's ordinary rights. Use a script that doesn't need administrator rights.", file)
}

// cantStartWords is the reason for a script the OS wouldn't start.
func (r *Runner) cantStartWords(file string) string {
	return fmt.Sprintf("The HOPS helper couldn't start %s. Check that it runs when you start it by hand on that computer; %s says why.", file, r.LogWords())
}

// noFirstLineWords: an executable file the system can't start, as it has no
// #! line and isn't a program for this computer. (A .sh, and a Mac's
// .command, run with sh.)
func noFirstLineWords(file string) string {
	what := "If it is a script, its first line must say which program runs it (#!/bin/sh for a shell script). If it is a program, use the one made for that computer."
	switch strings.ToLower(filepath.Ext(file)) {
	case ".py":
		what = "Add #!/usr/bin/env python3 as its first line, then run it again."
	case ".command": // on Linux
		what = "Add #!/bin/sh as its first line, then run it again."
	}
	return fmt.Sprintf("The HOPS helper couldn't start %s: that computer can't tell which program runs it. %s", file, what)
}

// leftProgramWords: the script ended, but a program it started still held its
// output open after waitDelay, when the helper stops reading it.
func leftProgramWords(goos, file string) string {
	how := "<program> > /dev/null 2>&1 &"
	switch {
	case goos == "windows" && strings.EqualFold(filepath.Ext(file), ".ps1"):
		how = "Start-Process <program>"
	case goos == "windows":
		how = `start "" /b <program> > nul 2>&1` // the "" is the window's title, which a quoted path would be taken for
	}
	return "The script left a program running. What that program prints isn't read any more, which can stop it. In the script, send what it prints elsewhere (for example: " + how + ")."
}

// readable reports why folder's list of files can't be read, nil if it can.
func readable(folder string) error {
	f, err := os.Open(folder)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Readdirnames(1); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// logf writes the helper's log (Logf, else log.Printf).
func (r *Runner) logf(format string, args ...any) {
	if r.Logf != nil {
		r.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// wait collects the process's end and turns it into the run's end event.
func (r *Runner) wait(ru *run, file string, cmd *exec.Cmd, outW, errW *lineWriter) {
	werr := cmd.Wait()
	outW.Flush()
	errW.Flush()

	r.mu.Lock()
	ru.exited = true
	if ru.timer != nil {
		ru.timer.Stop()
	}
	done := ru.killDone
	r.mu.Unlock()
	if done != nil {
		<-done // the end means the whole tree is gone, or says it isn't
	}

	end := &EndInfo{}
	r.mu.Lock()
	stopReason, killErr := ru.stopReason, ru.killErr
	r.mu.Unlock()
	switch code := exitCode(cmd); {
	case stopReason != "":
		end.Status = stopReason
		if killErr != nil {
			r.logf("Couldn't stop all of run %s's processes (%q): %v", ru.id, ru.action, killErr)
			end.Reason = leftRunningWords + ", so they may still be running on that computer. Check that computer and stop them there; " + r.LogWords() + " says why."
		}
	case cmd.ProcessState == nil:
		r.logf("Couldn't read how run %s (%q) ended: %v", ru.id, ru.action, werr)
		end.Status, end.Reason = StatusFailed, "The HOPS helper couldn't tell how the script ended, so HOPS can't say whether it worked. Check on that computer whether it did its job; "+r.LogWords()+" says why."
	case code == 0:
		end.Status, end.ExitCode = StatusFinished, &code
	case code < 0:
		r.logf("Run %s (%q) was ended from outside: %s", ru.id, ru.action, cmd.ProcessState.String())
		end.Status, end.Reason = StatusFailed, "The script was ended before it finished (for example, it crashed, that computer ran out of memory, or someone there stopped it). Check on that computer whether it did its job; "+r.LogWords()+" says what ended it."
	default:
		end.Status, end.ExitCode = StatusFailed, &code
	}
	// HOPS shows the reason of every end: whole sentences, with the system's
	// own error in the log only.
	addNote := func(note string) {
		if end.Reason != "" {
			end.Reason += " "
		}
		end.Reason += note
	}
	if stopReason == "" && errors.Is(werr, exec.ErrWaitDelay) {
		addNote(leftProgramWords(r.goos, file))
	}
	if err := ru.tree.close(stopReason == ""); err != nil {
		r.logf("Couldn't release run %s's processes (%q): %v", ru.id, ru.action, err)
		addNote("The HOPS helper couldn't finish tidying up after this run, so a program the script left open on that computer may close when the helper next stops or restarts; " + r.LogWords() + " says why.")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.finishLocked(ru, end)
}

func exitCode(cmd *exec.Cmd) int {
	if cmd.ProcessState == nil {
		return -1
	}
	return cmd.ProcessState.ExitCode()
}

// kill asks for ru's whole process tree to stop, once. A run that is still
// starting is stopped as soon as its process exists.
func (r *Runner) kill(ru *run, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ru.end != nil || ru.exited || ru.stopReason != "" {
		return
	}
	ru.stopReason = reason
	if ru.tree != nil {
		r.startKillLocked(ru)
	}
}

func (r *Runner) startKillLocked(ru *run) {
	done := make(chan struct{})
	ru.killDone = done
	tree := ru.tree
	go func() {
		err := tree.stop(killGrace)
		r.mu.Lock()
		ru.killErr = err
		r.mu.Unlock()
		close(done)
	}()
}

// Stop stops a run and its whole process tree: politely first, then by force
// after 3 seconds. Stopping a run that has ended is not an error.
func (r *Runner) Stop(runID string) error {
	r.mu.Lock()
	ru := r.runs[runID]
	r.mu.Unlock()
	if ru == nil {
		return ErrUnknownRun
	}
	r.kill(ru, StatusStopped)
	return nil
}

// StopAll stops every active run and its whole process tree, as Stop does,
// and waits up to d for them to end. It returns the actions of the runs
// that were stopped, and of those still running after d. The helper calls
// it as it quits where nothing else would end its scripts (macOS: launchd
// ends only the helper's own process group, and each script has its own).
func (r *Runner) StopAll(d time.Duration) (stopped, left []string) {
	r.mu.Lock()
	var runs []*run
	for _, ru := range r.runs {
		if ru.end == nil {
			runs = append(runs, ru)
		}
	}
	r.mu.Unlock()
	for _, ru := range runs {
		r.kill(ru, StatusStopped)
	}
	deadline := time.Now().Add(d)
	for {
		left = left[:0]
		stopped = stopped[:0]
		r.mu.Lock()
		for _, ru := range runs {
			if ru.end == nil {
				left = append(left, ru.action)
			} else {
				stopped = append(stopped, ru.action)
			}
		}
		r.mu.Unlock()
		if len(left) == 0 || !time.Now().Before(deadline) {
			sort.Strings(stopped)
			sort.Strings(left)
			return stopped, left
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// lineText is a printed line as HOPS shows it. Windows PowerShell and
// Windows' own tools print in the console's old character set: a line that
// isn't UTF-8 is read as that. One that can't be read stays as it is.
func (r *Runner) lineText(s string) string {
	if r.consoleText == nil || utf8.ValidString(s) {
		return s
	}
	if text, err := r.consoleText(s); err == nil {
		return text
	}
	return s
}

// emit adds one output line, trims the front to the cap and sends it live.
func (r *Runner) emit(ru *run, kind, line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ru.seq++
	ev := Event{Seq: ru.seq, Kind: kind, Line: line}
	ru.events = append(ru.events, ev)
	ru.cost += len(line) + 1 + eventOverhead
	for ru.cost > r.capBytes && ru.head < len(ru.events) {
		n := len(ru.events[ru.head].Line) + 1
		ru.events[ru.head] = Event{}
		ru.head++
		ru.cost -= n + eventOverhead
		ru.dropped += int64(n)
	}
	if ru.head > 1024 && ru.head > len(ru.events)/2 {
		ru.events = append([]Event(nil), ru.events[ru.head:]...)
		ru.head = 0
	}
	for s := range ru.subs {
		select {
		case s.ch <- ev:
		default:
			// Too far behind: cut it off rather than block the script or
			// drop lines unseen. It can subscribe again and resume by Seq.
			delete(ru.subs, s)
			close(s.ch)
		}
	}
}

// finishLocked records the end and ends live streams.
func (r *Runner) finishLocked(ru *run, end *EndInfo) {
	now := r.now()
	end.DurationMs = now.Sub(ru.started).Milliseconds()
	ru.end = end
	ru.ended = now
	ru.seq++
	ev := Event{Seq: ru.seq, Kind: "end", End: end}
	for s := range ru.subs {
		select {
		case s.ch <- ev:
		default: // cut off; a new subscription replays the end
		}
		close(s.ch)
	}
	ru.subs = nil
}

// trimNote is the one line that reports trimmed output, the size with commas
// (12,345), as HOPS writes it in its own copy of the line.
func trimNote(dropped int64) string {
	kb := strconv.FormatInt((dropped+1023)/1024, 10)
	for i := len(kb) - 3; i > 0; i -= 3 {
		kb = kb[:i] + "," + kb[i:]
	}
	return "… earlier output trimmed (" + kb + " KB)"
}

// Subscribe returns what is kept of the run (a trimmed note first if any was
// dropped, and the end event if it has ended) and a channel of what comes
// next. The channel closes after the end event, on cancel, or without an end
// event if the subscriber falls too far behind; subscribe again and skip
// events by Seq to catch up. ok is false for an unknown or expired run.
func (r *Runner) Subscribe(runID string) (replay []Event, live <-chan Event, cancel func(), ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	ru := r.runs[runID]
	if ru == nil {
		return nil, nil, nil, false
	}
	kept := ru.events[ru.head:]
	replay = make([]Event, 0, len(kept)+2)
	if ru.dropped > 0 {
		before := ru.seq // everything so far was dropped
		if len(kept) > 0 {
			before = kept[0].Seq - 1
		} else if ru.end != nil {
			before = ru.seq - 1 // the end event holds the last Seq
		}
		replay = append(replay, Event{Seq: before, Kind: "out", Line: trimNote(ru.dropped)})
	}
	replay = append(replay, kept...)
	ch := make(chan Event, liveBuffer)
	if ru.end != nil {
		replay = append(replay, Event{Seq: ru.seq, Kind: "end", End: ru.end})
		close(ch)
		return replay, ch, func() {}, true
	}
	s := &subscriber{ch: ch}
	ru.subs[s] = struct{}{}
	cancel = func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, on := ru.subs[s]; on {
			delete(ru.subs, s)
			close(s.ch)
		}
	}
	return replay, ch, cancel, true
}

// Runs lists active runs and runs that ended in the last 10 minutes, oldest
// first.
func (r *Runner) Runs() []RunInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	out := make([]RunInfo, 0, len(r.runs))
	for _, ru := range r.runs {
		ri := RunInfo{RunID: ru.id, Action: ru.action, StartedAt: ru.started.UTC(), State: StateRunning}
		if ru.end != nil {
			ri.State = ru.end.Status
			e := *ru.end
			ri.End = &e
		}
		out = append(out, ri)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.Before(out[j].StartedAt)
		}
		return out[i].RunID < out[j].RunID
	})
	return out
}

func (r *Runner) pruneLocked() {
	now := r.now()
	for id, ru := range r.runs {
		if ru.end != nil && now.Sub(ru.ended) > keepEnded {
			delete(r.runs, id)
		}
	}
}

// lineWriter splits a byte stream into lines at \n, drops a \r before it,
// and splits a line longer than maxLine, never inside a UTF-8 character.
type lineWriter struct {
	mu   sync.Mutex
	buf  []byte
	emit func(string)
}

func newLineWriter(emit func(string)) *lineWriter {
	return &lineWriter{emit: emit}
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		chunk := p
		if i >= 0 {
			chunk = p[:i]
		}
		w.buf = append(w.buf, chunk...)
		for len(w.buf) > maxLine {
			w.cut()
		}
		if i < 0 {
			break
		}
		w.emit(strings.TrimSuffix(string(w.buf), "\r"))
		w.buf = w.buf[:0]
		p = p[i+1:]
	}
	return n, nil
}

// cut emits the first maxLine bytes, backing off to a character boundary.
func (w *lineWriter) cut() {
	k := maxLine
	for k > maxLine-utf8.UTFMax && !utf8.RuneStart(w.buf[k]) {
		k--
	}
	if !utf8.RuneStart(w.buf[k]) {
		k = maxLine // not UTF-8 anyway
	}
	w.emit(string(w.buf[:k]))
	w.buf = append(w.buf[:0], w.buf[k:]...)
}

// Flush emits a last line that had no newline.
func (w *lineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) > 0 {
		w.emit(strings.TrimSuffix(string(w.buf), "\r"))
		w.buf = w.buf[:0]
	}
}

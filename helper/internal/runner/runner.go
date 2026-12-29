// Package runner runs actions and keeps their output for live and late
// viewers.
//
// Each run keeps the last capBytes of output, where each line costs its bytes,
// its newline and a fixed 48-byte overhead, so memory stays bounded even for
// millions of empty lines. With 1 KiB lines a 1 MiB cap keeps about 977 KiB
// of text; with 1-byte lines about 21,000 lines. What is dropped is reported
// once, at the start of a replay, as "… earlier output trimmed (N KB)". Only
// one run per tile key is active at a time. Ended runs are kept for 10
// minutes so a reloaded page can still show how a run ended.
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
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/actions"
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
	TileKey   string    `json:"tileKey"`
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

	capBytes int
	goos     string
	now      func() time.Time // injectable for tests

	// beforeLaunch, when set by a test, runs after the tile is reserved and
	// before the process starts. Nil in the product.
	beforeLaunch func(runID string)

	// ledger and procs (macOS): each run is recorded before it goes on,
	// so a helper killed outright can be cleaned up after. Nil elsewhere.
	ledger *Ledger
	procs  ProcTable

	mu     sync.Mutex
	runs   map[string]*run
	active map[string]*run // tile key -> its active run
}

type subscriber struct {
	ch chan Event
}

type run struct {
	id, tileKey, action string
	started             time.Time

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
		MaxRunning: DefaultMaxRunning,
		capBytes:   capBytes,
		goos:       runtime.GOOS,
		now:        time.Now,
		runs:       map[string]*run{},
		active:     map[string]*run{},
	}
}

// UseLedger has the runner record each run in l (looked up in procs)
// before letting it go on, and drop the record once it is over. A run that
// can't be recorded is stopped at once and ends could-not-start. Call it
// before the first Start.
func (r *Runner) UseLedger(l *Ledger, procs ProcTable) {
	r.ledger, r.procs = l, procs
}

// record writes the run's Record: the script's start time and user from
// the kernel's entry for it (there even if it has already exited, as it
// isn't reaped yet), the helper's own session (which the script inherits),
// and the computer's boot time.
func (r *Runner) record(ru *run, pid int) error {
	p, ok, err := r.procs.Proc(pid)
	if err == nil && !ok {
		err = errors.New("the kernel has no entry for the script's process")
	}
	if err != nil {
		return fmt.Errorf("reading the script's process: %w", err)
	}
	sid, err := r.procs.Session()
	if err != nil {
		return fmt.Errorf("reading the helper's session: %w", err)
	}
	boot, err := r.procs.Boot()
	if err != nil {
		return fmt.Errorf("reading when this computer started: %w", err)
	}
	return r.ledger.Put(Record{RunID: ru.id, Action: ru.action, Pgid: pid, LeaderStart: p.Start, Sid: sid, UID: p.UID, Boot: boot})
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Start runs a from folder for tileKey. If tileKey already has an active run,
// that run's ID is returned with existing true and nothing new starts.
//
// A run that can't start still gets an ID: it ends at once with
// missing-action (no such file now, or a.File empty because no action has
// that name) or could-not-start (with the reason), so the caller shows the
// outcome the same way as any other end. err is only for a bad request: an
// empty tile key or a file name that is not a plain name in the folder.
// stopAfter 0 means no time limit.
//
// The tile is reserved under the lock, but the file checks and the process
// start happen outside it, so a slow start never stalls other runs.
func (r *Runner) Start(tileKey string, a actions.Action, folder string, stopAfter time.Duration) (runID string, existing bool, err error) {
	if tileKey == "" {
		return "", false, errors.New("no tile key")
	}
	if a.File != "" {
		if err := actions.CheckFile(a.File); err != nil {
			return "", false, err
		}
	}
	id, err := newID()
	if err != nil {
		return "", false, fmt.Errorf("making a run ID: %w", err)
	}
	name := a.Name
	if name == "" {
		name = a.File
	}

	r.mu.Lock()
	r.pruneLocked()
	if ex := r.active[tileKey]; ex != nil {
		r.mu.Unlock()
		return ex.id, true, nil
	}
	limit := r.MaxRunning
	if limit <= 0 {
		limit = DefaultMaxRunning
	}
	if len(r.active) >= limit {
		r.mu.Unlock()
		return "", false, ErrTooManyRuns
	}
	ru := &run{id: id, tileKey: tileKey, action: name, started: r.now(), subs: map[*subscriber]struct{}{}}
	r.runs[id] = ru
	r.active[tileKey] = ru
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
		return id, false, nil
	}
	ru.tree = tree
	if stopAfter > 0 {
		ru.timer = time.AfterFunc(stopAfter, func() { r.kill(ru, StatusTimedOut) })
	}
	if ru.stopReason != "" { // stopped while it was starting
		r.startKillLocked(ru)
	}
	go r.wait(ru, cmd, outW, errW)
	return id, false, nil
}

// launch checks the file and starts the process. On failure tree is nil and
// status and reason say why.
func (r *Runner) launch(ru *run, a actions.Action, folder string) (cmd *exec.Cmd, outW, errW *lineWriter, tree *procTree, status, reason string) {
	fail := func(s, why string) (*exec.Cmd, *lineWriter, *lineWriter, *procTree, string, string) {
		return nil, nil, nil, nil, s, why
	}
	if folder == "" {
		return fail(StatusCouldNotStart, "No HOPS actions folder is set.")
	}
	if !filepath.IsAbs(folder) {
		return fail(StatusCouldNotStart, fmt.Sprintf("The HOPS actions folder %q isn't a full path.", folder))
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
		return fail(StatusMissingAction, fmt.Sprintf("This computer's HOPS actions folder has no script called %q.", a.Name))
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
	outW = newLineWriter(func(s string) { r.emit(ru, "out", s) })
	errW = newLineWriter(func(s string) { r.emit(ru, "err", s) })
	cmd.Stdout, cmd.Stderr = outW, errW
	cmd.WaitDelay = waitDelay
	prepare(cmd)
	tree, err = startTree(cmd)
	if err != nil {
		ru.startDetail = err.Error()
		if r.goos == "windows" && errors.Is(err, errorElevationRequired) {
			return fail(StatusCouldNotStart, needsAdminWords(a.File))
		}
		return fail(StatusCouldNotStart, r.cantStartWords(a.File))
	}
	if r.ledger != nil {
		if err := r.record(ru, cmd.Process.Pid); err != nil {
			// Fail closed: a run with no record could outlive a helper
			// that is killed, with nothing left to stop it. The script is
			// reaped while it is stopped, as wait does for any stop: an
			// unreaped script still counts as its group's member, so the
			// stop would wrongly say it is still running.
			reaped := make(chan struct{})
			go func() { cmd.Wait(); close(reaped) }()
			serr := tree.stop(killGrace)
			<-reaped
			outW.Flush()
			errW.Flush()
			ru.startDetail = "couldn't record it: " + err.Error()
			if serr != nil {
				ru.startDetail += "; couldn't stop it: " + serr.Error()
				return fail(StatusCouldNotStart, "The HOPS helper couldn't record this run, and couldn't stop the script either, so it may still be running on that computer. Check that computer and stop it there; "+r.LogWords()+" says why.")
			}
			return fail(StatusCouldNotStart, "The HOPS helper couldn't record this run, so it stopped the script at once. Try again; if it keeps happening, "+r.LogWords()+" says why.")
		}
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
func (r *Runner) wait(ru *run, cmd *exec.Cmd, outW, errW *lineWriter) {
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
	if err := ru.tree.close(stopReason == ""); err != nil {
		r.logf("Couldn't release run %s's processes (%q): %v", ru.id, ru.action, err)
		addNote("The HOPS helper couldn't finish tidying up after this run, so a program the script left open on that computer may close when the helper next stops or restarts; " + r.LogWords() + " says why.")
	}
	if r.ledger != nil {
		if err := r.ledger.Remove(ru.id); err != nil {
			r.logf("Couldn't take run %s (%q) out of the record of running scripts; the next start of the helper checks it: %v", ru.id, ru.action, err)
			addNote("The HOPS helper couldn't clear its own note of this run. There's nothing to do: it checks the note again the next time it starts; " + r.LogWords() + " says why.")
		}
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
	for _, ru := range r.active {
		runs = append(runs, ru)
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

// finishLocked records the end, frees the tile and ends live streams.
func (r *Runner) finishLocked(ru *run, end *EndInfo) {
	now := r.now()
	end.DurationMs = now.Sub(ru.started).Milliseconds()
	ru.end = end
	ru.ended = now
	if r.active[ru.tileKey] == ru {
		delete(r.active, ru.tileKey)
	}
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

// trimNote is the one line that reports trimmed output.
func trimNote(dropped int64) string {
	return fmt.Sprintf("… earlier output trimmed (%d KB)", (dropped+1023)/1024)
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
		ri := RunInfo{RunID: ru.id, TileKey: ru.tileKey, Action: ru.action, StartedAt: ru.started.UTC(), State: StateRunning}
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

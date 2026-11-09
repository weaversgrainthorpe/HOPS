// Package runner runs actions and keeps their output for live and late
// viewers.
//
// Each run keeps the last capBytes of output; what is dropped is reported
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
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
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
)

// ErrUnknownRun is returned for a run ID the runner does not have.
var ErrUnknownRun = errors.New("no such run")

// Event is one item of a run's output stream.
type Event struct {
	Kind string   `json:"kind"` // out | err | end
	Line string   `json:"line,omitempty"`
	End  *EndInfo `json:"end,omitempty"`
}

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

// Runner starts runs and holds their output.
type Runner struct {
	capBytes int
	goos     string
	now      func() time.Time // injectable for tests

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
	bytes      int   // bytes of Line in events[head:]
	dropped    int64 // bytes trimmed from the front
	subs       map[*subscriber]struct{}
	end        *EndInfo
	ended      time.Time
	exited     bool   // the process has exited; a stop now is too late
	stopReason string // StatusStopped or StatusTimedOut once a kill began
	killDone   chan struct{}
	tree       *procTree
	timer      *time.Timer
}

// New returns a runner that keeps the last capBytes of each run's output.
func New(capBytes int) *Runner {
	return &Runner{
		capBytes: capBytes,
		goos:     runtime.GOOS,
		now:      time.Now,
		runs:     map[string]*run{},
		active:   map[string]*run{},
	}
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

	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	if ex := r.active[tileKey]; ex != nil {
		return ex.id, true, nil
	}
	name := a.Name
	if name == "" {
		name = a.File
	}
	ru := &run{id: id, tileKey: tileKey, action: name, started: r.now(), subs: map[*subscriber]struct{}{}}
	r.runs[id] = ru

	fail := func(status, reason string) (string, bool, error) {
		r.finishLocked(ru, &EndInfo{Status: status, Reason: reason})
		return id, false, nil
	}

	if a.File == "" {
		return fail(StatusMissingAction, fmt.Sprintf("There is no action called %q in the HOPS actions folder.", a.Name))
	}
	path := filepath.Join(folder, a.File)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fail(StatusMissingAction, fmt.Sprintf("%s is no longer in the HOPS actions folder (%s).", a.File, folder))
	}
	if err != nil {
		return fail(StatusCouldNotStart, fmt.Sprintf("%s can't be read: %s", a.File, errText(err)))
	}
	if info.IsDir() {
		return fail(StatusCouldNotStart, fmt.Sprintf("%s is a folder, not a script.", a.File))
	}
	cmd, err := actions.Command(a, folder, r.goos)
	if err != nil {
		return fail(StatusCouldNotStart, err.Error())
	}
	if cmd.Err != nil {
		return fail(StatusCouldNotStart, cmd.Err.Error())
	}
	outW := newLineWriter(func(s string) { r.emit(ru, "out", s) })
	errW := newLineWriter(func(s string) { r.emit(ru, "err", s) })
	cmd.Stdout, cmd.Stderr = outW, errW
	cmd.WaitDelay = waitDelay
	prepare(cmd)
	tree, err := startTree(cmd)
	if err != nil {
		return fail(StatusCouldNotStart, err.Error())
	}
	ru.tree = tree
	r.active[tileKey] = ru
	if stopAfter > 0 {
		ru.timer = time.AfterFunc(stopAfter, func() { r.kill(ru, StatusTimedOut) })
	}
	go r.wait(ru, cmd, outW, errW)
	return id, false, nil
}

func errText(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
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
		<-done // the end means the whole tree is gone
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	end := &EndInfo{}
	switch code := exitCode(cmd, werr); {
	case ru.stopReason != "":
		end.Status = ru.stopReason
	case cmd.ProcessState == nil:
		end.Status, end.Reason = StatusFailed, fmt.Sprintf("the script's end couldn't be read: %v", werr)
	case code == 0:
		end.Status, end.ExitCode = StatusFinished, &code
	case code < 0:
		end.Status, end.Reason = StatusFailed, fmt.Sprintf("ended by %s", cmd.ProcessState.String())
	default:
		end.Status, end.ExitCode = StatusFailed, &code
	}
	ru.tree.close(end.Status == StatusFinished || end.Status == StatusFailed)
	r.finishLocked(ru, end)
}

func exitCode(cmd *exec.Cmd, werr error) int {
	if cmd.ProcessState == nil {
		return -1
	}
	return cmd.ProcessState.ExitCode()
}

// kill begins stopping ru's whole process tree, once.
func (r *Runner) kill(ru *run, reason string) {
	r.mu.Lock()
	if ru.end != nil || ru.exited || ru.stopReason != "" || ru.tree == nil {
		r.mu.Unlock()
		return
	}
	ru.stopReason = reason
	done := make(chan struct{})
	ru.killDone = done
	tree := ru.tree
	r.mu.Unlock()
	go func() {
		tree.stop(killGrace)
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

// emit adds one output line, trims the front to the cap and sends it live.
func (r *Runner) emit(ru *run, kind, line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ev := Event{Kind: kind, Line: line}
	ru.events = append(ru.events, ev)
	ru.bytes += len(line)
	for ru.bytes > r.capBytes && ru.head < len(ru.events) {
		n := len(ru.events[ru.head].Line)
		ru.events[ru.head] = Event{}
		ru.head++
		ru.bytes -= n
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
			// drop lines unseen. It can subscribe again for the replay.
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
	ev := Event{Kind: "end", End: end}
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
// event if the subscriber falls too far behind; subscribe again to catch up
// from the replay. ok is false for an unknown or expired run.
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
		replay = append(replay, Event{Kind: "out", Line: trimNote(ru.dropped)})
	}
	replay = append(replay, kept...)
	ch := make(chan Event, liveBuffer)
	if ru.end != nil {
		replay = append(replay, Event{Kind: "end", End: ru.end})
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
		ri := RunInfo{RunID: ru.id, TileKey: ru.tileKey, Action: ru.action, StartedAt: ru.started, State: StateRunning}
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

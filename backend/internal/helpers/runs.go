package helpers

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// Run statuses HOPS adds to the helper's own (finished, failed, stopped,
// timed-out, could-not-start, missing-action).
const (
	// StatusLost: the helper no longer has the run (it restarted, which stops
	// a running script; on a Mac that isn't sure, so there it is
	// StatusNoAnswer).
	StatusLost = "lost"
	// StatusNoAnswer: HOPS can't tell what the script did, as a stop got no
	// answer, nothing ever came back from the run, the helper's link went away
	// during it and didn't come back, a Mac's helper restarted, or the computer
	// was removed: the script may still be running (the browser says "Lost
	// contact", never "Ended early").
	StatusNoAnswer = "no-answer"
	// StateRunning is RunInfo.State for a run that hasn't ended.
	StateRunning = "running"
)

// helperStatuses are the end statuses a helper gives (its runner's Status constants: helper/internal/runner/runner.go).
// The helper is a program of its own, so this is a copy; a test holds the two the same.
var helperStatuses = []string{"finished", "failed", "stopped", "timed-out", "could-not-start", "missing-action"}

// Error codes Start, Stop and Subscribe return (as *Error). The browser
// wording for each lives with the API (script_runs.go).
const (
	CodeOffline     = "computer-offline"
	CodeUninstalled = "helper-uninstalled"
	CodeUnknown     = "computer-unknown"
	CodeSignIn      = "sign-in-needed"
	CodeBusy        = "busy-output"
	CodeRateLimited = "rate-limited"
	CodeOutdated    = "helper-outdated"
	CodeNoRun       = "run-unknown"
	CodeTooMany     = "too-many-viewers"
)

// Error is a refusal with its code and the computer's name (for the
// wording).
type Error struct {
	Code     string
	Computer string
}

func (e *Error) Error() string { return e.Code }

// Limits (each Runs value has its own copy, so tests can shrink them).
const (
	DefaultRunCap   = 1 << 20          // output kept per run
	DefaultTotalCap = 8 << 20          // across all runs
	DefaultKeep     = 10 * time.Minute // an ended run is kept this long
	DefaultStopLost = 2 * time.Minute  // a stop with no event after it this long: lost
	// eventOverhead is what each kept line costs beyond its bytes and
	// newline, as in the helper's runner: memory stays bounded even for
	// millions of empty lines.
	eventOverhead = 48
	maxLine       = 64 << 10 // the helper splits longer lines; HOPS cuts any that aren't
	subQueue      = 256      // events queued per viewer before it is cut off (it resumes)
	maxSubs       = 64       // viewers per run
	// unknownLogEvery: output a helper sends that HOPS can't place is
	// logged as one summary line per helper at most this often.
	unknownLogEvery = time.Minute
)

// MaxStopAfterMinutes is the longest time limit a tile may set (7 days, as
// the tile check allows); a larger stored value is held to it.
const MaxStopAfterMinutes = 10080

// EndInfo is how a run ended (the helper's runner.EndInfo, plus HOPS's own
// statuses).
type EndInfo struct {
	Status     string `json:"status"`
	ExitCode   *int   `json:"exitCode,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Reason     string `json:"reason,omitempty"`
}

// viewerCantStart is a could-not-start run's reason for a signed-out viewer. The helper's own reason can name the
// computer's HOPS actions folder (its path holds the account's name) and the helper's log file: those are for the
// admin alone (Task 5.A5b, pen test B6).
const viewerCantStart = "Something on that computer kept the script from starting. The admin of this HOPS sees why on this tile when signed in."

// viewerLeftRunning is a stopped run's reason for a signed-out viewer when the helper couldn't stop everything the
// script started (Task 8.40; owner, 2026-12-29). The helper's own reason names its log file.
const viewerLeftRunning = "Some of what the script started may still be running. The admin of this HOPS sees why on this tile when signed in."

// leftRunningWords begin the helper's reason when a stop, by a click or by the time limit, couldn't end everything the
// script started. A stop's other reasons are the helper's own housekeeping, and come after it or alone. The helper has
// its own copy (helper/internal/runner/runner.go), as it is a program of its own; a test holds the two the same.
const leftRunningWords = "Some of the script's processes couldn't be stopped"

// shownTo is the end as by may see it: a signed-out viewer gets HOPS's own reasons (they name only the tile's
// computer, which the viewer already sees), viewerCantStart for a run that couldn't start, and viewerLeftRunning for
// a stop that left something running; any other reason the helper gave is left out (it is the admin's: it can hold the
// folder's or the log's path). A signed-in caller gets it whole, and the page shows it for every end.
func (e *EndInfo) shownTo(by Caller) *EndInfo {
	if e == nil || by.SignedIn {
		return e
	}
	c := *e
	switch c.Status {
	case StatusLost, StatusNoAnswer:
	case "could-not-start":
		c.Reason = viewerCantStart
	case "stopped", "timed-out":
		if strings.HasPrefix(c.Reason, leftRunningWords) {
			c.Reason = viewerLeftRunning
		} else {
			c.Reason = ""
		}
	default:
		c.Reason = ""
	}
	return &c
}

// Event is one item of a run's output: out, err, end, or (only in a
// replay) trimmed, which marks output dropped before the kept lines. Seq
// numbers a run's events; a trimmed event borrows the Seq of the last
// dropped line.
type Event struct {
	Seq          uint64
	Kind         string
	Line         string
	End          *EndInfo
	DroppedBytes int64 // trimmed only
}

// ReportEvent is one event of a helper's report.
type ReportEvent struct {
	RunID string   `json:"runId"`
	Seq   uint64   `json:"seq"`
	Kind  string   `json:"kind"`
	Line  string   `json:"line,omitempty"`
	End   *EndInfo `json:"end,omitempty"`
}

// TileRef is the tile a run is for, as read from the dashboard.
type TileRef struct {
	DashboardID      string
	TileID           string
	Computer         string // the helper id
	Action           string
	StopAfterMinutes int64 // 0: no limit
	SignedInOnly     bool
	// ShowOutput is the tile's "Show what the script prints". Off: a
	// signed-out viewer is sent only the run's end, never its output.
	ShowOutput bool
}

// Caller is who asks.
type Caller struct {
	SignedIn bool
	// Admit is asked only when a new run would start (not when the tile's
	// run is already going); false refuses it as rate-limited.
	Admit func() bool
}

// RunInfo describes a run that is going, or that ended in the last 10
// minutes.
type RunInfo struct {
	RunID        string    `json:"runId"`
	TileID       string    `json:"tileId"`
	Action       string    `json:"action"`
	Computer     string    `json:"computer"`
	ComputerName string    `json:"computerName"`
	StartedAt    time.Time `json:"startedAt"`
	State        string    `json:"state"`
	End          *EndInfo  `json:"end,omitempty"`
}

// sub is one viewer. queued over-counts the line bytes waiting in ch: it
// is reset only when ch is found empty, so it never under-counts.
type sub struct {
	ch     chan Event
	queued int
	// endOnly: a signed-out viewer of a run whose tile hides its output;
	// it is sent the end and nothing else.
	endOnly bool
	// by: who is watching, for the end's reason (EndInfo.shownTo).
	by Caller
}

type run struct {
	id, helperID, computerName  string
	computerOS                  string // Computer.OS as the run started
	dashboardID, tileID, action string
	signedInOnly                bool
	showOutput                  bool
	started                     time.Time
	queuedGen                   uint64 // the link generation its run command was queued on

	events     []Event // out/err; events[head:] are kept
	head       int
	cost       int
	dropped    int64  // bytes trimmed from the front
	droppedSeq uint64 // the Seq of the last trimmed line
	lastSeq    uint64
	end        *EndInfo
	endSeq     uint64
	ended      time.Time
	subs       map[*sub]struct{}
	stopTimer  *time.Timer
}

// Runs brokers script runs to helpers, by tile, and holds their output in
// memory (never in SQLite: a restart forgets them).
type Runs struct {
	RunCap   int
	TotalCap int
	Keep     time.Duration
	StopLost time.Duration
	Now      func() time.Time

	computers Computers
	reg       *Registry
	tilesNow  TilesNow

	mu              sync.Mutex
	tilesGen        uint64 // counts TilesChanged
	runs            map[string]*run
	byTile          map[string]*run
	unknownByHelper map[string]*unknownTally // output dropped since the last summary line, by helper
}

// unknownTally counts one helper's events HOPS couldn't place since the
// last summary line about them.
type unknownTally struct {
	count   int
	why     string    // the first held event's reason
	since   time.Time // when the first held event came
	lastLog time.Time
}

// TilesNow reads a dashboard's remote script tiles as they are set now, by tile id: none for a dashboard HOPS doesn't have
// or that is Admin only.
type TilesNow func(dashboardID string) (map[string]TileRef, error)

// NewRuns returns a broker that looks computers up in computers, reads the
// tiles through tilesNow and sends commands through reg. It also takes reg's
// OnGone.
func NewRuns(computers Computers, reg *Registry, tilesNow TilesNow) *Runs {
	r := &Runs{
		RunCap: DefaultRunCap, TotalCap: DefaultTotalCap, Keep: DefaultKeep, StopLost: DefaultStopLost,
		Now: time.Now, computers: computers, reg: reg, tilesNow: tilesNow,
		runs: map[string]*run{}, byTile: map[string]*run{}, unknownByHelper: map[string]*unknownTally{},
	}
	reg.OnGone = r.helperGone
	return r
}

func tileKey(dash, tile string) string { return dash + "\x00" + tile }

func lostReason(computer string) string {
	return fmt.Sprintf("The helper on \"%s\" restarted, which stops a running script, so this run ended early.", computer)
}

// macRestartReason: on a Mac nothing but the helper ends its scripts, so one that was killed or crashed leaves its script
// running (systemd and Windows end it). HOPS can't tell that from an update or a restart of the Mac.
func macRestartReason(computer string) string {
	return fmt.Sprintf("The helper on \"%s\" restarted during this run, so HOPS can't tell whether the script finished. It may still be running: look on that computer.", computer)
}

// nothingBackReason: the helper doesn't have the run, and no event of it ever came. The link may have dropped as HOPS sent
// it, or the helper restarted while a script that prints nothing ran, so it says neither.
func nothingBackReason(computer string) string {
	return fmt.Sprintf("\"%s\" sent nothing back during this run, so HOPS can't tell whether the script started. Look on that computer.", computer)
}

// noStopAnswerReason: Stop got no answer in StopLost. Why isn't known (the computer may have dropped off the network, and
// then the script runs on), so it says neither that the helper restarted nor that the script stopped.
func noStopAnswerReason(computer string) string {
	return fmt.Sprintf("\"%s\" didn't answer Stop, so HOPS can't tell whether the script stopped. Look on that computer.", computer)
}

func offlineReason(computer, action string) string {
	return fmt.Sprintf("\"%s\" stopped answering while \"%s\" ran, so HOPS can't tell whether the script finished. Look on that computer.", computer, action)
}

func removedReason(computer string) string {
	return fmt.Sprintf("\"%s\" was removed from HOPS during this run, so HOPS can't tell whether the script finished. Look on that computer.", computer)
}

// What a remote script tile's dot says about its computer (ComputerStates).
const (
	StateOnline      = "online"      // its helper has a live link
	StateOffline     = "offline"     // set up here, but not connected now
	StateUnknown     = "unknown"     // the tile names a computer that isn't set up on this HOPS
	StateOutdated    = "outdated"    // connected or not, its helper is too old to run anything
	StateUninstalled = "uninstalled" // its helper told HOPS it was uninstalled, and it isn't connected
)

// ComputerState is one remote script tile's computer as its dot shows it.
type ComputerState struct {
	State string `json:"state"`
	// Computer is the id the stored tile names, so a page editing the tile
	// can tell when this answer is about a computer it no longer uses.
	Computer     string `json:"computer"` // always sent, "" when the tile names none
	ComputerName string `json:"computerName,omitempty"`
}

// ComputerStates says, for each tile the caller could run, whether its
// computer is connected now: the helper's live link, never a probe. A
// signed-in-only tile is left out for a signed-out caller, so nothing of its
// computer shows to them. Keyed by tile id; one read of the helpers table
// however many tiles there are. The states follow Check's rules (an
// outdated helper is outdated whether linked or not).
func (r *Runs) ComputerStates(tiles []TileRef, by Caller) (map[string]ComputerState, error) {
	out := make(map[string]ComputerState, len(tiles))
	if len(tiles) == 0 {
		return out, nil
	}
	list, err := r.computers.Computers()
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Computer, len(list))
	for _, h := range list {
		byID[h.ID] = h
	}
	for _, t := range tiles {
		if t.SignedInOnly && !by.SignedIn {
			continue
		}
		h, ok := byID[t.Computer]
		switch {
		case !ok || t.Computer == "":
			out[t.TileID] = ComputerState{State: StateUnknown, Computer: t.Computer}
		case r.uninstalled(h):
			out[t.TileID] = ComputerState{State: StateUninstalled, Computer: t.Computer, ComputerName: h.Name}
		case h.Protocol != 0 && h.Protocol != ProtocolVersion:
			out[t.TileID] = ComputerState{State: StateOutdated, Computer: t.Computer, ComputerName: h.Name}
		case r.reg.Online(h.ID):
			out[t.TileID] = ComputerState{State: StateOnline, Computer: t.Computer, ComputerName: h.Name}
		default:
			out[t.TileID] = ComputerState{State: StateOffline, Computer: t.Computer, ComputerName: h.Name}
		}
	}
	return out, nil
}

// uninstalled: h's helper told HOPS it was uninstalled and hasn't come back. Asked before its version: an
// uninstalled helper is never "too old" or "switched off" (Task 5.B1b, W3).
func (r *Runs) uninstalled(h Computer) bool { return h.Uninstalled && !r.reg.Online(h.ID) }

// Check says whether the tile could run now, without starting anything:
// the computer's name, or the refusal Start would give (sign-in-needed,
// computer-unknown, helper-uninstalled, helper-outdated, computer-offline). The browser asks it
// before a "Run '<name>' on <computer>?" question, so the question names
// the computer and a click on an offline one isn't asked about first.
func (r *Runs) Check(tile TileRef, by Caller) (computerName string, err error) {
	if tile.SignedInOnly && !by.SignedIn {
		return "", &Error{Code: CodeSignIn}
	}
	h, err := r.computers.Computer(tile.Computer)
	if errors.Is(err, ErrNotFound) || tile.Computer == "" {
		return "", &Error{Code: CodeUnknown}
	}
	if err != nil {
		return "", err
	}
	if r.uninstalled(h) {
		return "", &Error{Code: CodeUninstalled, Computer: h.Name}
	}
	if h.Protocol != 0 && h.Protocol != ProtocolVersion {
		return "", &Error{Code: CodeOutdated, Computer: h.Name}
	}
	if !r.reg.Online(h.ID) {
		return "", &Error{Code: CodeOffline, Computer: h.Name}
	}
	return h.Name, nil
}

// Start runs the tile's action on the tile's computer. If the tile's run is
// still going, that run is returned with existing true and nothing new
// starts. A refusal is an *Error: sign-in-needed, rate-limited,
// computer-unknown, helper-uninstalled, helper-outdated, computer-offline (never a wait) or
// busy-output.
func (r *Runs) Start(tile TileRef, by Caller) (runID string, existing bool, err error) {
	if tile.SignedInOnly && !by.SignedIn {
		return "", false, &Error{Code: CodeSignIn}
	}
	key := tileKey(tile.DashboardID, tile.TileID)
	r.mu.Lock()
	r.pruneLocked()
	if ex := r.byTile[key]; ex != nil && ex.end == nil {
		r.mu.Unlock()
		return ex.id, true, nil
	}
	r.mu.Unlock()

	if by.Admit != nil && !by.Admit() {
		return "", false, &Error{Code: CodeRateLimited}
	}
	h, err := r.computers.Computer(tile.Computer)
	if errors.Is(err, ErrNotFound) || tile.Computer == "" {
		return "", false, &Error{Code: CodeUnknown}
	}
	if err != nil {
		return "", false, err
	}
	if r.uninstalled(h) {
		return "", false, &Error{Code: CodeUninstalled, Computer: h.Name}
	}
	if h.Protocol != 0 && h.Protocol != ProtocolVersion {
		return "", false, &Error{Code: CodeOutdated, Computer: h.Name}
	}
	if !r.reg.Online(h.ID) {
		return "", false, &Error{Code: CodeOffline, Computer: h.Name}
	}
	id, err := NewID()
	if err != nil {
		return "", false, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	if ex := r.byTile[key]; ex != nil {
		if ex.end == nil { // started meanwhile from elsewhere
			return ex.id, true, nil
		}
		r.dropLocked(ex) // replaced by the tile's next run
	}
	if !r.roomLocked() {
		return "", false, &Error{Code: CodeBusy, Computer: h.Name}
	}
	ru := &run{
		id: id, helperID: h.ID, computerName: h.Name, computerOS: h.OS, dashboardID: tile.DashboardID, tileID: tile.TileID,
		action: tile.Action, signedInOnly: tile.SignedInOnly, showOutput: tile.ShowOutput, started: r.Now(), subs: map[*sub]struct{}{},
	}
	cmd := Command{Type: "run", RunID: id, Action: tile.Action}
	if tile.StopAfterMinutes > 0 {
		s := min(tile.StopAfterMinutes, MaxStopAfterMinutes) * 60
		cmd.StopAfterSeconds = &s
	}
	// Queued under r.mu, so a hello can never judge it before its link
	// generation is known.
	gen, err := r.reg.send(h.ID, cmd)
	if errors.Is(err, ErrOutdated) {
		return "", false, &Error{Code: CodeOutdated, Computer: h.Name}
	}
	if err != nil {
		return "", false, &Error{Code: CodeOffline, Computer: h.Name}
	}
	ru.queuedGen = gen
	r.runs[id] = ru
	r.byTile[key] = ru
	slog.Info("script run started", "component", "helpers", "run", id, "helper", h.ID,
		"dashboard", tile.DashboardID, "tile", tile.TileID, "action", tile.Action)
	return id, false, nil
}

// roomLocked makes room for one more run's output: each running run counts
// its whole cap, each ended one what it holds. Ended runs go oldest first.
// False: still no room (too many running at once).
func (r *Runs) roomLocked() bool {
	used := 0
	var ended []*run
	for _, ru := range r.runs {
		if ru.end == nil {
			used += r.RunCap
		} else {
			used += ru.cost
			ended = append(ended, ru)
		}
	}
	sort.Slice(ended, func(i, j int) bool { return ended[i].ended.Before(ended[j].ended) })
	for len(ended) > 0 && used+r.RunCap > r.TotalCap {
		used -= ended[0].cost
		r.dropLocked(ended[0])
		ended = ended[1:]
	}
	return used+r.RunCap <= r.TotalCap
}

func (r *Runs) dropLocked(ru *run) {
	delete(r.runs, ru.id)
	if k := tileKey(ru.dashboardID, ru.tileID); r.byTile[k] == ru {
		delete(r.byTile, k)
	}
}

// pruneLocked forgets runs that ended Keep ago.
func (r *Runs) pruneLocked() {
	now := r.Now()
	for _, ru := range r.runs {
		if ru.end != nil && now.Sub(ru.ended) >= r.Keep {
			r.dropLocked(ru)
		}
	}
}

// lockWithTiles locks r.mu and returns dashboardID's tiles as they are set now, for openTo. They are read with r.mu free,
// and read again when they changed meanwhile (TilesChanged). Signed in: nothing is read. On an error r.mu isn't locked.
func (r *Runs) lockWithTiles(dashboardID string, by Caller) (map[string]TileRef, error) {
	r.mu.Lock()
	for !by.SignedIn {
		gen := r.tilesGen
		r.mu.Unlock()
		tiles, err := r.tilesNow(dashboardID)
		if err != nil {
			return nil, err
		}
		r.mu.Lock()
		if r.tilesGen == gen {
			return tiles, nil
		}
	}
	return nil, nil
}

// openTo is whether by may see and stop the run (nil), and whether its output is theirs to see. For a signed-out caller
// the stricter of the tile's settings at the run's start and now (tiles) counts, so a change closes an older run and never
// opens one; a tile that has gone leaves a run HOPS doesn't have, to them.
func (ru *run) openTo(by Caller, tiles map[string]TileRef) (output bool, refused error) {
	if by.SignedIn {
		return true, nil
	}
	tile, there := tiles[ru.tileID]
	switch {
	case ru.signedInOnly || tile.SignedInOnly:
		return false, &Error{Code: CodeSignIn}
	case !there:
		return false, &Error{Code: CodeNoRun}
	}
	return ru.showOutput && tile.ShowOutput, nil
}

// TilesChanged is called after every change to the dashboards: each signed-out viewer is cut off, without the lines it
// hasn't taken yet, and subscribes again, which reads its tile as it is set now. So no output line needs a read.
func (r *Runs) TilesChanged() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tilesGen++
	for _, ru := range r.runs {
		for s := range ru.subs {
			if s.by.SignedIn {
				continue
			}
			delete(ru.subs, s)
			for waiting := true; waiting; {
				select {
				case <-s.ch:
				default:
					waiting = false
				}
			}
			close(s.ch)
		}
	}
}

// Stop asks the run's helper to stop it. A run that already ended is fine
// (nothing to do). If no event comes for StopLost after the stop, HOPS stops
// following the run (StatusNoAnswer).
func (r *Runs) Stop(runID string, by Caller) error {
	dashboardID, held := r.DashboardOf(runID)
	if !held {
		return &Error{Code: CodeNoRun}
	}
	tiles, err := r.lockWithTiles(dashboardID, by)
	if err != nil {
		return err
	}
	defer r.mu.Unlock()
	r.pruneLocked()
	ru := r.runs[runID]
	if ru == nil {
		return &Error{Code: CodeNoRun}
	}
	if _, refused := ru.openTo(by, tiles); refused != nil {
		return refused
	}
	if ru.end != nil {
		return nil
	}
	if _, err := r.reg.send(ru.helperID, Command{Type: "stop", RunID: runID}); err != nil {
		if errors.Is(err, ErrOutdated) {
			return &Error{Code: CodeOutdated, Computer: ru.computerName}
		}
		return &Error{Code: CodeOffline, Computer: ru.computerName}
	}
	if ru.stopTimer == nil {
		ru.stopTimer = time.AfterFunc(r.StopLost, func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if ru.end == nil {
				slog.Warn("script run: no word from the helper after a stop; HOPS stops following the run and says it can't tell how it ended",
					"component", "helpers", "run", ru.id, "helper", ru.helperID)
				r.endLocked(ru, StatusNoAnswer, noStopAnswerReason(ru.computerName))
			}
		})
	} else {
		ru.stopTimer.Reset(r.StopLost)
	}
	slog.Info("script run stop asked", "component", "helpers", "run", runID, "helper", ru.helperID)
	return nil
}

// DashboardOf is the dashboard of a run HOPS holds; false when it holds no such run.
func (r *Runs) DashboardOf(runID string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	ru := r.runs[runID]
	if ru == nil {
		return "", false
	}
	return ru.dashboardID, true
}

// Visible lists the runs on a dashboard the caller may see: a signed-in-only
// tile's runs are left out for a signed-out caller (openTo). An error: the
// tiles couldn't be read.
func (r *Runs) Visible(dashboardID string, by Caller) ([]RunInfo, error) {
	tiles, err := r.lockWithTiles(dashboardID, by)
	if err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	r.pruneLocked()
	out := []RunInfo{}
	for _, ru := range r.runs {
		if ru.dashboardID != dashboardID {
			continue
		}
		if _, refused := ru.openTo(by, tiles); refused != nil {
			continue
		}
		info := RunInfo{RunID: ru.id, TileID: ru.tileID, Action: ru.action, Computer: ru.helperID,
			ComputerName: ru.computerName, StartedAt: ru.started, State: StateRunning}
		if ru.end != nil {
			info.State, info.End = ru.end.Status, ru.end.shownTo(by)
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out, nil
}

// RunningScript is a script running now, as the questions before a restart, a restore and a factory reset name it.
type RunningScript struct {
	Action       string `json:"action"`
	ComputerName string `json:"computerName"`
}

// Running lists every run going on now, on whatever dashboard, oldest first. For the admin only: it names scripts of
// signed-in-only tiles too.
func (r *Runs) Running() []RunningScript {
	r.mu.Lock()
	defer r.mu.Unlock()
	var going []*run
	for _, ru := range r.runs {
		if ru.end == nil {
			going = append(going, ru)
		}
	}
	sort.Slice(going, func(i, j int) bool {
		if !going[i].started.Equal(going[j].started) {
			return going[i].started.Before(going[j].started)
		}
		return going[i].id < going[j].id
	})
	out := make([]RunningScript, len(going))
	for i, ru := range going {
		out[i] = RunningScript{Action: ru.action, ComputerName: ru.computerName}
	}
	return out
}

// Subscribe returns a run's events after Seq after (what is kept, a trimmed
// marker first if lines the caller hasn't had were dropped, and the end if
// it ended, which is always given) and, for a run still going, a channel
// of live events. The channel is closed when the run ends or the caller
// falls subQueue events behind, or is signed out and the dashboards changed
// (TilesChanged): it should subscribe again from its last Seq. cancel must be
// called when done. A signed-out caller of a run whose tile hides its output
// gets only the end (no lines, no trimmed marker).
func (r *Runs) Subscribe(runID string, by Caller, after uint64) (replay []Event, live <-chan Event, cancel func(), err error) {
	dashboardID, held := r.DashboardOf(runID)
	if !held {
		return nil, nil, nil, &Error{Code: CodeNoRun}
	}
	tiles, err := r.lockWithTiles(dashboardID, by)
	if err != nil {
		return nil, nil, nil, err
	}
	defer r.mu.Unlock()
	r.pruneLocked()
	ru := r.runs[runID]
	if ru == nil {
		return nil, nil, nil, &Error{Code: CodeNoRun}
	}
	output, refused := ru.openTo(by, tiles)
	if refused != nil {
		return nil, nil, nil, refused
	}
	endOnly := !output
	kept := ru.events[ru.head:]
	replay = make([]Event, 0, len(kept)+2)
	if !endOnly {
		if ru.dropped > 0 && after < ru.droppedSeq {
			replay = append(replay, Event{Seq: ru.droppedSeq, Kind: "trimmed", Line: TrimNote(ru.dropped), DroppedBytes: ru.dropped})
		}
		for _, e := range kept {
			if e.Seq > after {
				replay = append(replay, e)
			}
		}
	}
	ch := make(chan Event, subQueue)
	if ru.end != nil {
		replay = append(replay, Event{Seq: ru.endSeq, Kind: "end", End: ru.end.shownTo(by)})
		close(ch)
		return replay, ch, func() {}, nil
	}
	if len(ru.subs) >= maxSubs {
		return nil, nil, nil, &Error{Code: CodeTooMany, Computer: ru.computerName}
	}
	s := &sub{ch: ch, endOnly: endOnly, by: by}
	ru.subs[s] = struct{}{}
	cancel = func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, on := ru.subs[s]; on {
			delete(ru.subs, s)
			close(s.ch)
		}
	}
	return replay, ch, cancel, nil
}

// TrimNote is the text of a trimmed marker.
func TrimNote(dropped int64) string {
	return "… earlier output trimmed (" + counted.Text(int((dropped+1023)/1024)) + " KB)"
}

// Accept takes a helper's reported events. Events for a run HOPS doesn't
// have (HOPS restarted, or the run ended here already), or another
// computer's, are taken (so the helper stops sending them) and dropped;
// they are logged as one summary line per helper at most once a minute,
// with how many were dropped since the last line, so a flood can't flood
// the log. Events at or below the last Seq HOPS holds (a resend after a
// reconnect) are dropped silently: HOPS already has them.
func (r *Runs) Accept(helperID string, events []ReportEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	defer r.logUnknownLocked(helperID)
	for _, ev := range events {
		ru := r.runs[ev.RunID]
		switch {
		case ru == nil:
			r.countUnknownLocked(helperID, "HOPS has no such run (it may have restarted since, or the run ended over 10 minutes ago)")
			continue
		case ru.helperID != helperID:
			r.countUnknownLocked(helperID, "the output was for a run on another computer")
			continue
		case ru.end != nil:
			r.countUnknownLocked(helperID, "the output came for a run HOPS had already ended")
			continue
		case ev.Seq <= ru.lastSeq:
			continue // already held
		}
		ru.lastSeq = ev.Seq
		if ru.stopTimer != nil {
			ru.stopTimer.Reset(r.StopLost)
		}
		switch ev.Kind {
		case "out", "err":
			r.addLineLocked(ru, Event{Seq: ev.Seq, Kind: ev.Kind, Line: cutLine(ev.Line)})
		case "end":
			end := ev.End
			if end != nil && end.Status != "" && !slices.Contains(helperStatuses, end.Status) {
				slog.Warn("script run: the helper ended it with a status HOPS doesn't know; it counts as failed",
					"component", "helpers", "run", ru.id, "helper", helperID, "status", trunc(end.Status, 32))
				end = nil
			}
			if end == nil || end.Status == "" {
				end = &EndInfo{Status: "failed", Reason: "The HOPS helper said the script ended, but not how, so HOPS can't say whether it worked. Check on that computer whether it did its job.",
					DurationMs: r.Now().Sub(ru.started).Milliseconds()}
			}
			e := *end
			e.Reason = cutLine(e.Reason)
			r.finishLocked(ru, &e, ev.Seq)
		default:
			slog.Warn("script run: the helper sent an event of a kind HOPS doesn't know; it was dropped",
				"component", "helpers", "run", ru.id, "helper", helperID, "kind", trunc(ev.Kind, 32))
		}
	}
}

// cutLine keeps a line to maxLine bytes (on a rune boundary).
func cutLine(s string) string {
	if len(s) <= maxLine {
		return s
	}
	i := maxLine
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (r *Runs) countUnknownLocked(helperID, why string) {
	t := r.unknownByHelper[helperID]
	if t == nil {
		t = &unknownTally{}
		r.unknownByHelper[helperID] = t
	}
	if t.count == 0 {
		t.why, t.since = why, r.Now()
	}
	t.count++
}

// logUnknownLocked writes the summary line for helperID's dropped events,
// unless one was written less than unknownLogEvery ago (the count then
// carries over to the next line).
func (r *Runs) logUnknownLocked(helperID string) {
	t := r.unknownByHelper[helperID]
	if t == nil || t.count == 0 {
		return
	}
	now := r.Now()
	if !t.lastLog.IsZero() && now.Sub(t.lastLog) < unknownLogEvery {
		return
	}
	slog.Warn("script run: a helper sent output HOPS can't place (for runs it doesn't have, another computer's, or ones already ended); dropped",
		"component", "helpers", "helper", helperID, "count", t.count, "why", t.why)
	t.count, t.why, t.since, t.lastLog = 0, "", time.Time{}, now
}

func (r *Runs) addLineLocked(ru *run, ev Event) {
	ru.events = append(ru.events, ev)
	ru.cost += len(ev.Line) + 1 + eventOverhead
	for ru.cost > r.RunCap && ru.head < len(ru.events) {
		old := ru.events[ru.head]
		n := len(old.Line) + 1
		ru.events[ru.head] = Event{}
		ru.head++
		ru.cost -= n + eventOverhead
		ru.dropped += int64(n)
		ru.droppedSeq = old.Seq
	}
	if ru.head > 1024 && ru.head > len(ru.events)/2 {
		ru.events = append([]Event(nil), ru.events[ru.head:]...)
		ru.head = 0
	}
	for s := range ru.subs {
		if s.endOnly {
			continue // output hidden from this viewer: it waits for the end
		}
		// A viewer that falls behind (subQueue events, or more than a run's
		// cap of line bytes, so slow viewers never hold output the run has
		// trimmed) is cut off; it subscribes again from its last Seq.
		if len(s.ch) == 0 {
			s.queued = 0
		}
		s.queued += len(ev.Line) + eventOverhead
		if s.queued > r.RunCap && len(s.ch) > 0 {
			delete(ru.subs, s)
			close(s.ch)
			continue
		}
		select {
		case s.ch <- ev:
		default:
			delete(ru.subs, s)
			close(s.ch)
		}
	}
}

func (r *Runs) finishLocked(ru *run, end *EndInfo, seq uint64) {
	ru.end, ru.endSeq, ru.ended = end, seq, r.Now()
	if ru.stopTimer != nil {
		ru.stopTimer.Stop()
	}
	for s := range ru.subs {
		select {
		case s.ch <- Event{Seq: seq, Kind: "end", End: end.shownTo(s.by)}:
		default: // cut off; a new subscription replays the end
		}
		close(s.ch)
	}
	ru.subs = map[*sub]struct{}{}
	slog.Info("script run ended", "component", "helpers", "run", ru.id, "helper", ru.helperID, "status", end.Status)
}

// endLocked ends a run on HOPS's side (its helper's end won't come).
func (r *Runs) endLocked(ru *run, status, reason string) {
	ru.lastSeq++
	r.finishLocked(ru, &EndInfo{Status: status, Reason: reason, DurationMs: r.Now().Sub(ru.started).Milliseconds()}, ru.lastSeq)
}

// Hello applies a helper's hello on its link of generation gen: every run
// HOPS holds for that helper that was queued on an earlier link and isn't
// in the helper's list ended without HOPS seeing its end, so it is ended
// lost, or no answer when nothing ever came back from it or the computer is a
// Mac (never left running for ever). Runs in the list that HOPS doesn't
// have (it restarted while they ran) are only logged: how many, never the
// ids, which are the helper's own words.
func (r *Runs) Hello(helperID string, active []string, gen uint64) {
	have := make(map[string]bool, len(active))
	for _, id := range active {
		have[id] = true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ru := range r.runs {
		if ru.helperID != helperID || ru.end != nil || have[ru.id] || (gen != 0 && ru.queuedGen >= gen) {
			continue
		}
		slog.Warn("script run: the helper doesn't have it any more; HOPS stops following the run",
			"component", "helpers", "run", ru.id, "helper", helperID, "anything_came_back", ru.lastSeq > 0)
		switch {
		case ru.lastSeq == 0:
			r.endLocked(ru, StatusNoAnswer, nothingBackReason(ru.computerName))
		case ru.computerOS == "darwin":
			r.endLocked(ru, StatusNoAnswer, macRestartReason(ru.computerName))
		default:
			r.endLocked(ru, StatusLost, lostReason(ru.computerName))
		}
	}
	unknown := 0
	for id := range have {
		if r.runs[id] == nil {
			unknown++
		}
	}
	if unknown > 0 {
		slog.Warn("script run: a helper still has runs this HOPS doesn't (HOPS restarted or stopped waiting while they ran); how they end isn't shown",
			"component", "helpers", "helper", helperID, "count", unknown)
	}
}

// helperGone ends a helper's runs after its link stayed away (Registry
// OnGone).
func (r *Runs) helperGone(helperID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Output dropped since the last summary line is written out now (it
	// would otherwise wait for the helper's next drop), and its tally goes.
	if t := r.unknownByHelper[helperID]; t != nil && t.count > 0 {
		slog.Warn("script run: a helper sent output HOPS can't place (for runs it doesn't have, another computer's, or ones already ended); dropped",
			"component", "helpers", "helper", helperID, "count", t.count, "why", t.why, "since", t.since)
	}
	delete(r.unknownByHelper, helperID)
	for _, ru := range r.runs {
		if ru.helperID == helperID && ru.end == nil {
			slog.Warn("script run: the helper's link stayed away; HOPS stops following the run",
				"component", "helpers", "run", ru.id, "helper", helperID)
			r.endLocked(ru, StatusNoAnswer, offlineReason(ru.computerName, ru.action))
		}
	}
}

// HelperRemoved ends a removed helper's runs.
func (r *Runs) HelperRemoved(helperID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ru := range r.runs {
		if ru.helperID == helperID && ru.end == nil {
			r.endLocked(ru, StatusNoAnswer, removedReason(ru.computerName))
		}
	}
}

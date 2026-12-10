package store

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// DatabaseChecks runs the database check on the new tables (phase 3.6d): the start check, Check database (the full
// check, with the backups), and the quick check again after a save while problems are on record. One check runs at
// a time; the running one says which part it is on; the last result is kept (in memory: every start runs the start
// check again). What a check finds about the database file is written to db_health, so it outlives a restart and is
// carried across a restore:
//
//   - damage found is recorded (found by the full check, or by a quick one); a later sound check clears it, except
//     that damage only the full check found is cleared only by a full check (a quick one can't see it);
//   - the full check records when it ran and how it went.
//
// Damage that couldn't be recorded is kept here and said (the red notice), never lost.
type DatabaseChecks struct {
	db       *sql.DB
	pictures *Pictures
	backups  *BackupService

	mu             sync.Mutex
	running        bool
	runningSince   time.Time
	runningTrigger string
	runningFull    bool
	part, parts    int
	partName       string
	done           chan struct{}
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	last           *database.CheckResult
	unrecorded     string // damage found that db_health couldn't record ("" none)
	// fullNotRecorded: when the latest full check ran couldn't be written to db_health, so the page's "Last full
	// check" is an earlier one (said on Settings › Database until a full check's time is written).
	fullNotRecorded bool
	// clearNotRecorded: a sound check couldn't take the damage on record away (or couldn't read it to see), so the
	// red notice may stay (said on Settings › Database until a later check settles it).
	clearNotRecorded bool
	facts            CheckFacts
	notUpgraded      bool
	// partHook: a test seam (nil in the product, so it does nothing; tenet 2): told each part as it starts, with the
	// check's context, outside the lock, so a test can hold a check at a part (until it is stopped).
	partHook func(ctx context.Context, part string)
	// stopped: HOPS is stopping (Stop was called), so no check starts again (review 3.6d-fixes E2).
	stopped bool
}

// SetPartHook sets the test seam told each part of a check as it starts (tests only; nil in the product).
func (h *DatabaseChecks) SetPartHook(f func(ctx context.Context, part string)) {
	h.mu.Lock()
	h.partHook = f
	h.mu.Unlock()
}

// CheckFacts are what the checks have on record besides the damage (db_health): the problems in your saved data
// and its links, and what the latest check couldn't check. A check that couldn't run every part leaves the
// problems an earlier one found (it didn't look again); damage is said as damage, never also as "couldn't check".
type CheckFacts struct {
	Problems        int // 0: none on record
	ProblemsAt      time.Time
	ProblemsTrigger string
	// Unchecked is what the latest check couldn't check, each with why (nil: it checked everything it ran).
	Unchecked        []string
	UncheckedAt      time.Time
	UncheckedTrigger string
	FileUnchecked    bool // the file itself wasn't checked (so a backup made now may be damaged)
}

// noteFactsLocked updates the facts from res. h.mu is held.
func (h *DatabaseChecks) noteFactsLocked(res database.CheckResult) {
	at := res.CheckedAt
	others := 0
	for _, f := range res.Findings {
		if f.Kind != database.FindingDamaged {
			others++
		}
	}
	if res.Count > len(res.Findings) { // the rest weren't kept: count them as links and data
		others += res.Count - len(res.Findings)
	}
	ranAll := len(res.Unchecked) == 0 && len(res.Skipped) == 0 && res.DataChecked
	switch {
	case others > 0:
		h.facts.Problems, h.facts.ProblemsAt, h.facts.ProblemsTrigger = others, at, res.Trigger
	case ranAll:
		h.facts.Problems, h.facts.ProblemsAt, h.facts.ProblemsTrigger = 0, time.Time{}, ""
	}
	switch {
	case res.Physical == database.PhysicalDamaged || len(res.Unchecked) == 0:
		h.facts.Unchecked, h.facts.UncheckedAt, h.facts.UncheckedTrigger, h.facts.FileUnchecked = nil, time.Time{}, "", false
	default:
		h.facts.Unchecked = append([]string(nil), res.Unchecked...)
		h.facts.UncheckedAt, h.facts.UncheckedTrigger = at, res.Trigger
		h.facts.FileUnchecked = res.Physical == database.PhysicalUnchecked
	}
}

// Facts are the problems and what couldn't be checked, on record now.
func (h *DatabaseChecks) Facts() CheckFacts {
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.facts
	f.Unchecked = append([]string(nil), f.Unchecked...)
	return f
}

// Checks is the database check of this backup service's database (one per database, made at the first call).
func (s *BackupService) Checks() *DatabaseChecks {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.checks == nil {
		s.checks = &DatabaseChecks{db: s.db, pictures: s.pictures, backups: s}
	}
	return s.checks
}

// SetNotUpgraded: HOPS's data isn't in this version's form (the upgrade at start failed), so a check checks nothing
// and says why.
func (h *DatabaseChecks) SetNotUpgraded(v bool) {
	h.mu.Lock()
	h.notUpgraded = v
	h.mu.Unlock()
}

// claim marks a check running (false: one already is, and its done channel is answered; or the checks are stopped,
// and a closed channel is: nothing to wait for).
func (h *DatabaseChecks) claim(full bool, trigger string, parts int) (bool, <-chan struct{}, context.Context) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped {
		ch := make(chan struct{})
		close(ch)
		return false, ch, nil
	}
	if h.running {
		return false, h.done, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.running, h.runningSince, h.runningTrigger, h.runningFull = true, time.Now(), trigger, full
	h.part, h.parts, h.partName = 1, parts, database.PartFile
	h.done, h.cancel = make(chan struct{}), cancel
	h.wg.Add(1)
	return true, h.done, ctx
}

func (h *DatabaseChecks) check(ctx context.Context, full bool, trigger string) DatabaseCheck {
	h.mu.Lock()
	notUpgraded := h.notUpgraded
	h.mu.Unlock()
	dc := DatabaseCheck{DB: h.db, Pictures: h.pictures, Full: full, Trigger: trigger, NotUpgraded: notUpgraded,
		OnPart: func(n, of int, name string) {
			h.mu.Lock()
			h.part, h.parts, h.partName = n, of, name
			hook := h.partHook
			h.mu.Unlock()
			if hook != nil {
				hook(ctx, name)
			}
		}}
	if trigger == database.CheckByButton {
		dc.Backups = h.backups
	}
	return dc
}

func partsOf(trigger string) int {
	if trigger == database.CheckByButton {
		return len(database.CheckParts) + 2
	}
	return len(database.CheckParts)
}

// execute runs a claimed check, records it, and ends it (the result kept and "running" cleared in one step, so the
// status never says the check has finished while it still holds the previous result).
func (h *DatabaseChecks) execute(ctx context.Context, full bool, trigger string) database.CheckResult {
	defer h.wg.Done()
	res := h.check(ctx, full, trigger).Run(ctx)
	rec := h.record(res)
	h.mu.Lock()
	r := res
	h.last = &r
	h.noteFactsLocked(res)
	switch {
	case rec.unrecorded != "":
		h.unrecorded = rec.unrecorded
	case res.Physical == database.PhysicalSound:
		h.unrecorded = ""
	}
	if rec.fullTried {
		h.fullNotRecorded = rec.fullFailed
	}
	if rec.healthSettled {
		h.clearNotRecorded = rec.clearFailed
	}
	h.running, h.cancel = false, nil
	h.part, h.parts, h.partName = 0, 0, ""
	done := h.done
	h.done = nil
	h.mu.Unlock()
	close(done)
	return res
}

// Start starts a check in the background, unless one is already running or the checks are stopped. It answers
// whether this call started it, and a channel closed when the running one ends (at once when stopped).
func (h *DatabaseChecks) Start(full bool, trigger string) (bool, <-chan struct{}) {
	started, done, ctx := h.claim(full, trigger, partsOf(trigger))
	if !started {
		return false, done
	}
	go h.execute(ctx, full, trigger)
	return true, done
}

// StartAfter starts a check in the background now, or, while one is running, once that one ends (it may have read
// the data before a change that has just gone ahead). The wait is one of the checks Stop waits for.
func (h *DatabaseChecks) StartAfter(full bool, trigger string) {
	started, done, ctx := h.claim(full, trigger, partsOf(trigger))
	if started {
		go h.execute(ctx, full, trigger)
		return
	}
	h.mu.Lock()
	if h.stopped { // HOPS is stopping: nothing to do
		h.mu.Unlock()
		return
	}
	if !h.running { // the running one ended meanwhile: start now
		h.mu.Unlock()
		h.Start(full, trigger)
		return
	}
	h.wg.Add(1) // while a check runs the count is above 0, so Stop's Wait can't have begun on 0
	h.mu.Unlock()
	go func() {
		defer h.wg.Done()
		<-done
		h.Start(full, trigger)
	}()
}

// Run runs a check now and answers its result; one already running is waited for first. Once the checks are stopped
// it runs none and answers the last result (nothing to do: HOPS is stopping).
func (h *DatabaseChecks) Run(ctx context.Context, full bool, trigger string) (database.CheckResult, error) {
	for {
		started, done, cctx := h.claim(full, trigger, partsOf(trigger))
		if !started && h.isStopped() {
			if last := h.Last(); last != nil {
				return *last, nil
			}
			return database.CheckResult{}, nil
		}
		if started {
			stop := context.AfterFunc(ctx, func() { h.mu.Lock(); h.cancelLocked(); h.mu.Unlock() })
			defer stop()
			return h.execute(cctx, full, trigger), nil
		}
		select {
		case <-done:
		case <-ctx.Done():
			return database.CheckResult{}, ctx.Err()
		}
	}
}

func (h *DatabaseChecks) cancelLocked() {
	if h.cancel != nil {
		h.cancel()
	}
}

func (h *DatabaseChecks) isStopped() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stopped
}

// Stop stops a running check and waits for it to end (HOPS stopping); from then on no check starts, not even one
// waiting for the running one to end (review 3.6d-fixes E2): a start refused is nothing to do, never an error.
func (h *DatabaseChecks) Stop() {
	h.mu.Lock()
	h.stopped = true
	h.cancelLocked()
	h.mu.Unlock()
	h.wg.Wait()
}

// recorded is what record could and couldn't write to db_health.
type recorded struct {
	unrecorded string // the damage found that couldn't be recorded ("" when recorded, or none found)
	// fullTried: the check was a full one whose time is recorded; fullFailed: that write failed.
	fullTried, fullFailed bool
	// healthSettled: the check settled what db_health says about damage (found it, or found the file sound);
	// clearFailed: a sound check couldn't take the damage on record away, or couldn't read it to see.
	healthSettled, clearFailed bool
}

// record writes what res found about the database file to db_health. What it couldn't write is answered, for the
// page to say (never only the log: review 3.6d D10).
func (h *DatabaseChecks) record(res database.CheckResult) recorded {
	ctx := context.Background()
	var out recorded
	at := res.CheckedAt.UnixMilli()
	if at <= 0 {
		at = hopstime.NowMillis()
	}
	if res.Full && res.Physical != database.PhysicalUnchecked {
		outcome := "sound"
		if res.Physical == database.PhysicalDamaged {
			outcome = "damaged"
		}
		out.fullTried = true
		if err := RecordFullCheck(ctx, h.db, at, outcome); err != nil {
			slog.Error("database check: couldn't record when the full check ran", "component", "backup", "error", err)
			out.fullFailed = true
		}
	}
	switch res.Physical {
	case database.PhysicalDamaged:
		out.healthSettled = true // the damage is said (recorded, or kept here as unrecorded)
		foundBy := damageFoundBy(res)
		if err := RecordDatabaseDamage(ctx, h.db, at, foundBy, res.DamagedReason); err != nil {
			slog.Error("database check: couldn't record that the database is damaged", "component", "backup", "error", err)
			out.unrecorded = res.DamagedReason
			return out
		}
		if res.Full {
			if err := markDamageFullOnly(ctx, h.db); err != nil {
				slog.Error("database check: couldn't record that the full check found the damage", "component", "backup", "error", err)
			}
		}
	case database.PhysicalSound:
		hl, err := ReadHealth(ctx, h.db)
		if err != nil {
			slog.Error("database check: couldn't read the database's health to clear damage a sound check no longer finds",
				"component", "backup", "error", err)
			out.healthSettled, out.clearFailed = true, true
			return out
		}
		if hl.DamagedAt != 0 && !res.Full && hl.DamagedFoundBy == "full-check" {
			return out // only a full check can clear it: nothing settled
		}
		out.healthSettled = true
		if hl.DamagedAt != 0 {
			if err := ClearDatabaseDamage(ctx, h.db); err != nil {
				slog.Error("database check: couldn't clear the damage a sound check no longer finds", "component", "backup", "error", err)
				out.clearFailed = true
			}
		}
	}
	return out
}

// damageFoundBy is which check found the damage res found, as db_health records it (review 3.6d D5: the quick check
// after a save is its own, never "when HOPS started").
func damageFoundBy(res database.CheckResult) string {
	switch {
	case res.Full:
		return "full-check"
	case res.Trigger == database.CheckAfterSave:
		return "save-check"
	}
	return "start-check"
}

// The words Settings › Database shows for what a check couldn't record (review 3.6d D10).
const (
	// fullNotRecordedText / fullNotRecordedNoTimeText: with a "Last full check" time shown (an earlier one), and with
	// none on record (the first Check database), so the words never point at a time the page doesn't show (review
	// 3.6d-fixes E3); the advice is HOPS's one wording for it (tenet 12; backup_notices' clean-up notice).
	fullNotRecordedText = "HOPS couldn't record when the latest Check database ran, so the \"Last full check\" time " +
		"shown is an earlier one. Nothing else is affected. " + fullNotRecordedNext
	fullNotRecordedNoTimeText = "HOPS couldn't record when the latest Check database ran, so no \"Last full check\" " +
		"time is shown. Nothing else is affected. " + fullNotRecordedNext
	fullNotRecordedNext = "HOPS records it at the next Check database; if this keeps happening, check that HOPS can " +
		"use its data folder (About HOPS, " + plainerr.AboutButtonWhere + ", shows where it is)."
	clearNotRecordedText = "A check found the database file sound, but HOPS couldn't update its record of damage, so " +
		"a red notice saying the database is damaged may stay. Click Check database to try again; if it keeps " +
		"happening, restart HOPS from Settings › Global settings."
)

// notRecordedLocked is what the checks couldn't record, in words ("" none); earlierFull: a "Last full check" time is
// on record (the page shows it). h.mu is held.
func (h *DatabaseChecks) notRecordedLocked(earlierFull bool) string {
	var out []string
	if h.clearNotRecorded {
		out = append(out, clearNotRecordedText)
	}
	switch {
	case h.fullNotRecorded && earlierFull:
		out = append(out, fullNotRecordedText)
	case h.fullNotRecorded:
		out = append(out, fullNotRecordedNoTimeText)
	}
	return strings.Join(out, " ")
}

// markDamageFullOnly records that the full check found the damage on record (so only a full check clears it).
func markDamageFullOnly(ctx context.Context, db *sql.DB) error {
	return execHealth(ctx, db, "recording that the full check found the damage",
		`UPDATE db_health SET damaged_found_by = 'full-check' WHERE id = 1 AND damaged_at IS NOT NULL`)
}

// Last is the last check's result (nil: none has finished since HOPS started).
func (h *DatabaseChecks) Last() *database.CheckResult {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.last
}

// Unrecorded is the damage a check found that db_health couldn't record ("" none).
func (h *DatabaseChecks) Unrecorded() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.unrecorded
}

// HasDataProblems: problems in your saved data or its links are on record (a change may have put them right, so
// the quick check runs again after it).
func (h *DatabaseChecks) HasDataProblems() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.facts.Problems > 0
}

// StartNeedsFull: damage only the full check found is on record, so the start runs the full check (a quick one
// would pass and say nothing).
func (h *DatabaseChecks) StartNeedsFull(ctx context.Context) bool {
	hl, err := ReadHealth(ctx, h.db)
	if err != nil {
		slog.Warn("database check: couldn't read the database's health; the start runs the full check to be sure",
			"component", "backup", "error", err)
		return true
	}
	return hl.DamagedAt != 0 && hl.DamagedFoundBy == "full-check"
}

// Status is the last check, the one running now, when the full check last ran and the damage on record. An error:
// the database's health couldn't be read (the page says so; never "no damage").
func (h *DatabaseChecks) Status(ctx context.Context) (database.CheckStatus, error) {
	hl, err := ReadHealth(ctx, h.db)
	h.mu.Lock()
	defer h.mu.Unlock()
	s := database.CheckStatus{Running: h.running, Last: h.last, NotRecorded: h.notRecordedLocked(err == nil && hl.LastFullCheckAt != 0)}
	if h.running {
		s.RunningSince = hopstime.Stamp(h.runningSince)
		s.RunningTrigger, s.RunningFull = h.runningTrigger, h.runningFull
		s.RunningPart, s.RunningParts, s.RunningPartName = h.part, h.parts, h.partName
	}
	if err != nil {
		// What can still be said is said (damage this run couldn't record); the caller says the rest is unknown.
		if h.unrecorded != "" && h.last != nil {
			s.Damaged = &database.DamageOnRecord{Reason: h.unrecorded, Since: hopstime.Stamp(h.last.CheckedAt)}
			s.CleanupHeld = true
		}
		return s, err
	}
	if hl.LastFullCheckAt != 0 {
		s.LastFullAt = hopstime.Stamp(time.UnixMilli(hl.LastFullCheckAt))
	}
	switch {
	case hl.DamagedAt != 0:
		s.Damaged = &database.DamageOnRecord{Reason: hl.DamageDetail, Since: hopstime.Stamp(time.UnixMilli(hl.DamagedAt)),
			ByFull: hl.DamagedFoundBy == "full-check"}
	case h.unrecorded != "" && h.last != nil:
		s.Damaged = &database.DamageOnRecord{Reason: h.unrecorded, Since: hopstime.Stamp(h.last.CheckedAt)}
	}
	s.CleanupHeld = s.Damaged != nil
	return s, nil
}

// Done is a channel closed when the running check ends (already closed when none is running).
func (h *DatabaseChecks) Done() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.running {
		return h.done
	}
	ch := make(chan struct{})
	close(ch)
	return ch
}

package main

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// restoreAtStart is what this start did with a restore staged on Settings › Backups (store.ApplyRestore, run
// before the database is opened; plan phase 3.6b), for the admin.
type restoreAtStart struct {
	// Applied: the apply's own answer (nil when the start ran none).
	Applied *store.RestoreApplied
	// Err: the restore couldn't be applied; HOPS runs on the data it had (store.RaiseRestoreFailed).
	Err error
}

// applied: this start put a restored database in place.
func (r restoreAtStart) applied() bool { return r.Applied != nil && r.Applied.Applied() }

// dataUnchanged ends the reasons of a start refused before HOPS wrote in the data (startup_upgrade.go).
const dataUnchanged = " HOPS didn't change your data"

// onPage is u as the "can't start" page says it after this start's restore: with a restored database in place, it never says
// that the data is as it was.
func (r restoreAtStart) onPage(u *safemode.UnsafeStartError) *safemode.UnsafeStartError {
	if r.applied() {
		u.Restored = true
		u.Lead = strings.Replace(u.Lead, dataUnchanged+".", "", 1)
		u.Msg = strings.Replace(u.Msg, dataUnchanged+".", "", 1)
	}
	return u
}

// log writes what this start did with a staged restore to HOPS's log: for a start that is then refused, the one place that
// has it, as a notice would write in the data.
func (r restoreAtStart) log() {
	if r.Err != nil {
		slog.Error("the staged restore could not be applied; running on the current data", "component", "backup",
			"detail", store.RestoreFailedDetail(r.Err), "error", r.Err)
	}
	a := r.Applied
	if a == nil {
		return
	}
	if a.JournalLeft != "" {
		slog.Error("couldn't tidy up after the last restore", "component", "backup", "error", a.JournalLeft)
	}
	switch a.Outcome {
	case restoreswap.OutcomeApplied:
		slog.Info("applied the staged restore", "component", "backup")
	case restoreswap.OutcomeRecoveredApplied:
		slog.Warn("a restore interrupted by a crash or stop was completed at this start", "component", "backup")
	case restoreswap.OutcomeUndone:
		slog.Warn("a restore interrupted by a crash or stop was undone; running on the data from before it", "component", "backup",
			"detail", a.Detail)
	}
}

// reportRestore says what the start did with a staged restore, as the store's notices (phase 3.6c: shown at the
// top of the admin's pages, and the restore that failed on Settings › Backups too), never only in the log. What
// couldn't be raised is returned, for the router to show this run (saying it couldn't be saved). journalLeft: why
// the restore's journal is still there ("" when it isn't), a condition the router shows while it lasts.
func reportRestore(db *sql.DB, r restoreAtStart) (unsaved []store.NewNotice, journalLeft string) {
	ctx := context.Background()
	now := hopstime.NowMillis()
	raise := func(n store.NewNotice) {
		if err := store.RaiseNotice(ctx, db, n); err != nil {
			slog.Error("couldn't record a notice about the restore; it is shown until HOPS stops", "component", "backup",
				"notice", n.Kind, "error", err)
			unsaved = append(unsaved, n)
		}
	}
	r.log()
	if r.Err != nil {
		var madeAt int64
		if r.Applied != nil {
			madeAt = r.Applied.BackupMadeAt
		}
		if err := store.RaiseRestoreFailed(ctx, db, r.Err, madeAt, now); err != nil {
			slog.Error("couldn't record that the restore failed; it is shown until HOPS stops", "component", "backup", "error", err)
			unsaved = append(unsaved, store.RestoreFailedNotice(r.Err, madeAt, now))
		}
	}
	a := r.Applied
	if a != nil {
		journalLeft = a.JournalLeft
		switch a.Outcome {
		case restoreswap.OutcomeRecoveredApplied:
			raise(store.NewNotice{Kind: "restore-recovered", Subject: "applied", At: now})
		case restoreswap.OutcomeUndone:
			raise(store.NewNotice{Kind: "restore-recovered", Subject: "undone", At: now, Detail: a.Detail})
		}
	}
	return unsaved, journalLeft
}

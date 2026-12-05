package main

import (
	"log/slog"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// restoreAtStart is what this start did with a restore staged on Settings › Backups (store.ApplyRestore, run
// before the database is opened; plan phase 3.6b), for the admin.
type restoreAtStart struct {
	// Applied: the apply's own answer (nil when the start ran none, as a build without the dev tag).
	Applied *store.RestoreApplied
	// Err: the restore couldn't be applied; HOPS runs on the data it had (store.RestoreFailedWords).
	Err error
	// Notes: what else the admin must know about this start's restore (the restored database's check at
	// start, the dev switch's copy for the old code), "" when nothing.
	Notes []string
}

// applied: this start put a restored database in place.
func (r restoreAtStart) applied() bool { return r.Applied != nil && r.Applied.Applied() }

// reportRestore says what the start did with a staged restore: on Settings › Backups and as a notice (the old
// manager's restore notices, the ones the page has always shown), never only in the log.
func reportRestore(bm *database.BackupManager, r restoreAtStart) {
	if r.Err != nil {
		detail := store.RestoreFailedDetail(r.Err)
		slog.Error("the staged restore could not be applied; running on the current data", "component", "backup",
			"detail", detail, "error", r.Err)
		var madeAt int64
		if r.Applied != nil {
			madeAt = r.Applied.BackupMadeAt
		}
		bm.RecordRestoreFailureWords(store.RestoreFailedWords(r.Err), detail, madeAt)
	}
	a := r.Applied
	if a == nil {
		return
	}
	if a.JournalLeft != "" {
		bm.RecordJournalLeft(a.JournalLeft)
	}
	switch a.Outcome {
	case database.OutcomeApplied:
		slog.Info("applied the staged restore", "component", "backup")
	case database.OutcomeRecoveredApplied:
		slog.Warn("a restore interrupted by a crash or stop was completed at this start", "component", "backup")
		bm.RecordRestoreRecovery(a.Outcome)
	case database.OutcomeUndone:
		slog.Warn("a restore interrupted by a crash or stop was undone; running on the data from before it", "component", "backup")
		bm.RecordRestoreRecovery(a.Outcome, a.Detail)
	}
	notes := a.RestoreNotes()
	for _, n := range r.Notes {
		if notes == "" {
			notes = "After the restore, " + lowerFirst(n)
		} else {
			notes += ". " + n
		}
	}
	if notes != "" {
		bm.RecordRestoreNotes(notes)
	}
}

// lowerFirst is s with its first letter in lower case, to follow "After the restore, " (a name such as HOPS kept).
func lowerFirst(s string) string {
	if len(s) < 2 || strings.ToUpper(s[1:2]) == s[1:2] {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

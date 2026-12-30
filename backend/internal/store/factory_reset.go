package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Factory reset on the tables (phase 3.9 b9; USER_GUIDE "Factory reset"): every dashboard, tab, folder and tile goes,
// and the Sample 3.2 and Admin tools 3.2 dashboards come back, added as a fresh install adds them (putSampleTx). In
// order:
//
//  1. Refused while any dashboard is being edited (FactoryResetOptions.BeingEdited): nothing is done, no backup made.
//     Refused too when the built-in Sample can't be put back in this build (SampleProblem, the one Sample check), with
//     words saying so: nothing is done, no backup made.
//  2. The safety backup before the reset, pinned from the start (tenet 9). If it can't be made, nothing is reset. A
//     damaged database can't be backed up: it is copied aside as it is (as a restore does), and the reset goes on.
//  3. ONE transaction: every dashboard is deleted, and with it everything that hangs only off it, as deleting a
//     dashboard does (its tabs, folders, tiles, backgrounds, status results and remote script tiles; a built-in's thin
//     row nothing else uses); the Sample's dashboards are put back above every revision a page may hold, so any open
//     page sees the change and an editor's old base revision never matches; the Sample is marked added, so the
//     upgrade's one-time add never puts a second pair beside it. The records of removed pictures stay, but a place
//     they name on a deleted dashboard (the dashboard, a tab, a tile or folder) loses its id: it is named as it was
//     then, as after deleting a dashboard, and never matches the Sample's put back with the same ids (RemovalsNow).
//     The notice that HOPS started as new beside backups from before goes (started_as_new.go).
//
// Not touched: the password and sign-ins, Global settings, icons and backgrounds of yours and their categories,
// backups, HOPS helpers, and a removed picture's place on a Settings page.

// FactoryResetOptions are the factory reset's checks from outside the store.
type FactoryResetOptions struct {
	// BeingEdited refuses the reset while any dashboard is being edited (the edit leases are the api's): its error is
	// answered as it is, before anything is done.
	BeingEdited func() error
}

// FactoryResetDone is a factory reset that was done.
type FactoryResetDone struct {
	// SafetyBackup is the before-factory-reset backup's file name; "" when the database was damaged and a copy of it
	// was kept aside instead (DamagedCopy).
	SafetyBackup string
	// DamagedCopy is the damaged database's copy kept aside (DamagedCopyWhole: the database was
	// held still while it was copied, so every change is in it; when not, the copy's notice says so).
	DamagedCopy      string
	DamagedCopyWhole bool
	// Dashboards are the names of the dashboards put back.
	Dashboards []string
}

// The plain words of a factory reset that couldn't be done.
const (
	resetBackupLead = "couldn't make the safety backup before the factory reset, so nothing was reset"
	resetFailed     = "couldn't factory reset, nothing was changed. Try again; if it keeps happening, restart HOPS from " +
		"Settings › Global settings"
)

// FactoryReset deletes every dashboard and puts the Sample's dashboards back (above), after the safety backup.
func (s *BackupService) FactoryReset(ctx context.Context, opts FactoryResetOptions) (*FactoryResetDone, error) {
	if opts.BeingEdited != nil {
		if err := opts.BeingEdited(); err != nil {
			return nil, err
		}
	}
	if err := SampleProblem(ctx, s.dataDir); err != nil {
		return nil, resetSampleRefusal(err)
	}
	done := &FactoryResetDone{}
	made, err := s.Make(ctx, backupBeforeReset, "")
	var damaged *DatabaseDamaged
	switch {
	case errors.As(err, &damaged):
		name, whole, cerr := keepDamagedCopy(ctx, s.db, LiveDBPath(s.dataDir))
		if cerr != nil {
			return nil, &Failure{What: resetBackupLead + ": HOPS's database is damaged, and a copy of it couldn't be kept " +
				"aside either. Run Check database on Settings › Database", Technical: "keeping a copy of the damaged database: " +
				cerr.Error(), Err: errors.Join(err, cerr)}
		}
		done.DamagedCopy, done.DamagedCopyWhole = name, whole
	case err != nil:
		return nil, resetBackupFailure(err)
	default:
		done.SafetyBackup = made.Backup.FileName
	}
	pics := NewPictures(filepath.Join(s.dataDir, newPicturesDir))
	err = pics.withPicturesAs(ctx, s.db, resetFailed, "the factory reset", func(tx *sql.Tx, add *Adder) error {
		names, err := resetTx(ctx, tx, add, hopstime.NowMillis())
		done.Dashboards = names
		return err
	})
	if err != nil {
		var f *Failure
		if errors.As(err, &f) && f.What == resetFailed {
			return nil, err
		}
		return nil, &Failure{What: resetFailed, Technical: "the factory reset: " + technicalOf(err), Err: err}
	}
	return done, nil
}

// resetSampleBroken is the reset refused for a built-in Sample this build can't put back.
const resetSampleBroken = "couldn't factory reset: the built-in Sample dashboards in this build can't be put back, so " +
	"nothing was reset. Your own dashboards are unchanged. " + sampleBrokenToDo

// resetSampleRefusal is the reset refused by SampleProblem's err: nothing was done.
func resetSampleRefusal(err error) *Failure {
	what := resetFailed // the check couldn't be done: as any reset that couldn't be done
	if errors.Is(err, ErrSampleBroken) {
		what = resetSampleBroken
	}
	return &Failure{What: what, Technical: "checking the built-in Sample before the factory reset: " + technicalOf(err), Err: err}
}

// resetBackupFailure is the safety backup's failure err as the reset's: nothing was reset, then why and what to do.
func resetBackupFailure(err error) *Failure {
	var f *Failure
	if !errors.As(err, &f) {
		return &Failure{What: resetBackupLead + ". Try again; if it keeps happening, restart HOPS from Settings › Global settings",
			Technical: "the safety backup: " + err.Error(), Err: err}
	}
	what := resetBackupLead + ". " + plainerr.Capital(f.What)
	if rest, ok := strings.CutPrefix(f.What, backupMakeLead); ok {
		what = resetBackupLead + rest // its cause and what to do, said once
	}
	return &Failure{What: what, Technical: "the safety backup: " + f.Technical, Err: err}
}

// resetTx is the reset's one transaction (above), at now; it answers the names of the dashboards put back.
func resetTx(ctx context.Context, tx *sql.Tx, add *Adder, now int64) ([]string, error) {
	var floor int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(revision), 0) FROM dashboards`).Scan(&floor); err != nil {
		return nil, failure(resetFailed, "reading the highest revision", err)
	}
	thin := map[string][]int64{}
	for _, table := range []string{"icons", "backgrounds"} {
		ids, err := thinIDs(ctx, tx, table)
		if err != nil {
			return nil, failure(resetFailed, "reading the built-in "+table+" in use", err)
		}
		thin[table] = ids
	}
	// Every dashboard goes: no record's place on one may be read against the Sample put back (above).
	if _, err := tx.ExecContext(ctx, `UPDATE removed_picture_uses SET dashboard_id = NULL, tab_id = NULL, item_id = NULL
WHERE dashboard_id IS NOT NULL OR tab_id IS NOT NULL OR item_id IS NOT NULL`); err != nil {
		return nil, failure(resetFailed, "naming the removed pictures' places on the dashboards as they were", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM dashboards`); err != nil {
		return nil, failure(resetFailed, "deleting the dashboards", err)
	}
	_, names, err := putSampleTx(ctx, tx, add, floor)
	if err != nil {
		return nil, err
	}
	for _, table := range []string{"icons", "backgrounds"} {
		if err := sweepThin(ctx, tx, table, thin[table]...); err != nil {
			return nil, failure(resetFailed, "sweeping unused built-in "+table, err)
		}
	}
	if _, err := MarkDoneOnce(ctx, tx, onceSampleAdded, now); err != nil {
		return nil, err
	}
	// The admin has chosen to start again: the notice that HOPS started as new beside backups from before is over (Task 8.39).
	if _, err := tx.ExecContext(ctx, `DELETE FROM notices WHERE kind = ?`, StartedAsNewKind); err != nil {
		return nil, failure(resetFailed, "clearing the notice that HOPS started as new", err)
	}
	// Every tile's status result went with its dashboard: tracking starts again now (R3).
	if err := RestartStatusTracking(ctx, tx, now); err != nil {
		return nil, err
	}
	return names, foreignKeysIntact(ctx, tx, resetFailed)
}

// thinIDs are the ids of table's built-in thin rows (icons or backgrounds).
func thinIDs(ctx context.Context, q querier, table string) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT id FROM `+table+` WHERE builtin_key IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close() // already failing; the error returned says why
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, closeRows(rows)
}

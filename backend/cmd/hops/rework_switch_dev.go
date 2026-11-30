//go:build dev

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// The batch-3 switch (data rework; controller, 2026-11-30; dev builds only; REMOVED AT PHASE 3.12).
//
// While HOPS's areas move over to the new tables one phase at a time, a dev build runs both: before the
// conversion, start-up copies the old database to hops-old.db (SQLite's VACUUM INTO, a consistent copy even
// of a live WAL database), the areas not yet switched (the old database package's code) open THAT copy, and
// the switched ones (reading dashboards, phase 3.1) use the store on hops.db. The upgrade keeps the old files
// for the old code (store's keepOldFiles). No table is renamed: five new tables share old names, so a rename
// would let old code read new tables silently. A fresh install first gets old code's normal fresh data, then
// is copied and converted like any other, so both databases start the same (Q4). A build without the dev tag
// has none of this (rework_switch_release.go).

// oldDBName is the old code's copy, in the data folder.
const oldDBName = "hops-old.db"

// reworkStart runs the switch for cfg's data folder: the database path the old code opens, the new tables'
// connection, and what the upgrade left to say. ok false: HOPS can't start safely and has served the page
// that says why until it was stopped.
func reworkStart(cfg *config.Config) (oldDBPath string, storeDB *sql.DB, out api.UpgradeOutcome, ok bool) {
	bm := openBackupManager(filepath.Join(cfg.DataDir, oldDBName))
	sw, err := reworkSwitch(context.Background(), cfg.DataDir, version.String(), hopstime.NowMillis(), bm, fetchOutsidePicture)
	if err != nil {
		slog.Error("failed to initialize database", "error", err)
		os.Exit(1)
	}
	if sw.Unsafe != nil {
		slog.Error("refusing to start", "component", "upgrade", "error", sw.Unsafe.Msg)
		if sw.Store != nil {
			_ = sw.Store.Close() // read only so far; HOPS stops here
		}
		runSafeMode(cfg, sw.Unsafe)
		return "", nil, out, false
	}
	return sw.OldPath, sw.Store, sw.Outcome, true
}

// switched is what the switch did.
type switched struct {
	OldPath string
	Store   *sql.DB
	Outcome api.UpgradeOutcome
	// Unsafe: the old code has no database it may open (none was copied), so HOPS serves only the page that
	// says why.
	Unsafe *database.UnsafeStartError
}

// reworkSwitch is the switch in dir, for running at now. err: hops.db can't be opened or given old code's
// fresh data (main stops, as for any database that can't be opened).
func reworkSwitch(ctx context.Context, dir, running string, now int64, bm *database.BackupManager, fetch store.Fetch) (switched, error) {
	newPath, oldPath := filepath.Join(dir, "hops.db"), filepath.Join(dir, oldDBName)
	sw := switched{OldPath: oldPath}
	db, err := database.Open(newPath)
	if err != nil {
		return sw, err
	}
	sw.Store = db
	form, err := store.FindForm(ctx, db)
	if (err == nil && form == store.FormEmpty) || (err != nil && notYetMade(db)) {
		// A fresh install: old code's normal fresh data first (the Sample, the admin), then as any other. That
		// includes a data folder given only a few settings before its first start (as the test harness does:
		// the port), which old code would have filled in the same way.
		if err := database.Migrate(db, newPath); err != nil {
			_ = db.Close() // nothing kept: start-up stops
			return sw, err
		}
		form, err = store.FindForm(ctx, db)
	}
	backup := func(context.Context) (string, error) {
		path, _, err := bm.CreateBackupUnlessCurrent(db, upgradeReason(running))
		return filepath.Base(path), err
	}
	switch {
	case err != nil || form == store.FormNew:
		// Nothing to copy: the old code goes on with the copy an earlier start made.
		if !exists(oldPath) {
			why := "the copy of your data the parts of this preview build not yet moved over use (" + oldDBName + ") isn't there"
			if err != nil {
				why = failedOutcome(err).Plain
			}
			sw.Unsafe = noOldCopy(newPath, why)
			return sw, nil
		}
		if err != nil {
			sw.Outcome = failedOutcome(err)
			return sw, nil
		}
	default:
		if err := copyForOldCode(ctx, db, oldPath); err != nil {
			sw.Unsafe = noOldCopy(newPath, "HOPS couldn't copy your data for the parts of this preview build not yet "+
				"moved over ("+err.Error()+"), so it changed nothing")
			return sw, nil
		}
	}
	sw.Outcome = upgradeAtStart(ctx, db, dir, running, backup, fetch, now)
	return sw, nil
}

// copyForOldCode makes oldPath a fresh copy of db. An earlier copy is removed first, so a copy that fails
// never leaves an old one standing in for it (R3).
func copyForOldCode(ctx context.Context, db *sql.DB, oldPath string) error {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(oldPath + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing the earlier copy: %w", err)
		}
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO '`+strings.ReplaceAll(oldPath, "'", "''")+`'`); err != nil {
		_ = os.Remove(oldPath) // a part-made copy is never used
		return fmt.Errorf("making the copy: %w", err)
	}
	return nil
}

func noOldCopy(newPath, why string) *database.UnsafeStartError {
	return &database.UnsafeStartError{
		Msg:   why,
		Lead:  "This preview build of HOPS can't start: " + strings.TrimSuffix(why, ".") + ".",
		Files: []string{newPath},
		Steps: []string{"1. Give this preview build a fresh copy of the data folder of the HOPS you had before, then start it again."},
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// notYetMade: db holds none of a HOPS's data, old or new (no dashboards document, no new tables): only tables
// set up before the first start, such as a few settings.
func notYetMade(db *sql.DB) bool {
	var n int
	err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN ('config', 'dashboards', 'data_facts')`).Scan(&n)
	return err == nil && n == 0
}

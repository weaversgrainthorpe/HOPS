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
// ONLY that copy (cfg.DBName: one backup manager, the router's and main's), and the switched ones (reading
// dashboards, phase 3.1) use the store on hops.db. The upgrade keeps the old files for the old code (store's
// keepOldFiles). No table is renamed: five new tables share old names, so a rename would let old code read
// new tables silently. A fresh install first gets old code's normal fresh data, then is copied and converted
// like any other, so both databases start the same (Q4). The preview is look-only (owner, 2026-11-30): every
// change is refused (api's lookonly_dev.go), so nothing written to the copy is ever lost when a later start
// copies again. A build without the dev tag has none of this (rework_switch_release.go).

// oldDBName is the old code's copy, in the data folder.
const oldDBName = store.SwitchCopy

// reworkStart runs the switch for cfg's data folder and points the old code at its copy (cfg.DBName): the new
// tables' connection, and what the upgrade left to say. ok false: HOPS can't start safely and has served the
// page that says why until it was stopped.
func reworkStart(cfg *config.Config) (storeDB *sql.DB, out api.UpgradeOutcome, ok bool) {
	bm := openBackupManager(filepath.Join(cfg.DataDir, oldDBName))
	sw, err := switchFor(context.Background(), cfg, version.String(), hopstime.NowMillis(), bm, fetchOutsidePicture)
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
		return nil, out, false
	}
	return sw.Store, sw.Outcome, true
}

// switchFor runs the switch for cfg's data folder and, when HOPS can start, points the old code at its copy
// (cfg.DBName): from then on everything old opens hops-old.db, and the preview is look-only.
func switchFor(ctx context.Context, cfg *config.Config, running string, now int64, bm *database.BackupManager, fetch store.Fetch) (switched, error) {
	sw, err := reworkSwitch(ctx, cfg.DataDir, running, now, bm, fetch)
	if err == nil && sw.Unsafe == nil {
		useSwitchCopy(cfg)
	}
	return sw, err
}

// useSwitchCopy points the old code at the switch's copy: main's database and backup manager, the router's
// backup manager (cfg.DBPath), all one.
func useSwitchCopy(cfg *config.Config) { cfg.DBName = oldDBName }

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
	if (err == nil && form == store.FormEmpty) || (err != nil && onlySettingsFirst(db)) {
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
	case err != nil:
		// Data HOPS can't read or doesn't know: an earlier copy is never used in its place (R3; review 1,
		// finding 5): it may be days old, or another data folder's. It is removed, and HOPS serves only the
		// page that says why.
		failed := failedOutcome(err)
		msg := failed.Plain + " (" + failed.Detail + ")"
		if rmErr := removeCopy(oldPath); rmErr != nil {
			msg += "; the earlier copy for the old storage couldn't be removed either: " + rmErr.Error()
		}
		// The lead says what HOPS found; the step says what to do here (review 2, N7: never "replace" data a
		// newer HOPS wrote, and never a Settings page this page doesn't have).
		why := failed.Plain
		var uf *store.UpgradeFailure
		if errors.As(err, &uf) && uf.What != "" {
			why = uf.What
		}
		sw.Unsafe = noOldCopy(dir, newPath, why, msg)
		if uf != nil && uf.Kind == store.UpgradeFailNewer {
			sw.Unsafe.Steps = []string{"1. Stop this preview build, then start the newer HOPS that last used this data folder (" + dir +
				") again. Nothing in it was changed."}
		}
		return sw, nil
	case form == store.FormNew:
		// Nothing to copy: the old code goes on with the copy the start that converted the data made.
		if !exists(oldPath) {
			why := "the copy of your data that HOPS's screens still on the old storage use (" + oldDBName + ") isn't in its data folder"
			sw.Unsafe = noOldCopy(dir, newPath, why, why)
			return sw, nil
		}
	default:
		if err := copyForOldCode(ctx, db, oldPath); err != nil {
			why := "HOPS couldn't copy your data for its screens still on the old storage, so it changed nothing"
			sw.Unsafe = noOldCopy(dir, newPath, why, why+": "+err.Error())
			return sw, nil
		}
	}
	sw.Outcome = upgradeAtStart(ctx, db, dir, running, backup, fetch, now)
	return sw, nil
}

// copyForOldCode makes oldPath a fresh copy of db. An earlier copy is removed first, so a copy that fails
// never leaves an old one standing in for it (R3).
func copyForOldCode(ctx context.Context, db *sql.DB, oldPath string) error {
	if err := removeCopy(oldPath); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO '`+strings.ReplaceAll(oldPath, "'", "''")+`'`); err != nil {
		_ = removeCopy(oldPath) // a part-made copy is never used
		return fmt.Errorf("making the copy: %w", err)
	}
	return nil
}

// removeCopy removes the copy at oldPath and its SQLite files.
func removeCopy(oldPath string) error {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(oldPath + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing the earlier copy: %w", err)
		}
	}
	return nil
}

// noOldCopy is the page for a start the switch can't make: why in plain words (the lead), msg with the
// technical words (the log).
func noOldCopy(dir, newPath, why, msg string) *database.UnsafeStartError {
	return &database.UnsafeStartError{
		Msg:   msg,
		Lead:  "This preview build of HOPS can't start: " + strings.TrimSuffix(why, ".") + ".",
		Files: []string{newPath},
		Steps: []string{"1. Stop this preview build. Copy the data folder of the HOPS you had before into " + dir +
			", replacing what is there, then start this preview build again."},
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// onlySettingsFirst: db holds nothing but what a settings write before the first start makes (the
// app_settings table, as the test harness writes the port): a fresh install. Anything else HOPS can't read is
// refused as the store says, never filled with fresh data (review 1, finding 14).
func onlySettingsFirst(db *sql.DB) bool {
	var settings, other int
	err := db.QueryRow(`SELECT count(*) FILTER (WHERE name = 'app_settings'), count(*) FILTER (WHERE name <> 'app_settings')
FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`).Scan(&settings, &other)
	return err == nil && settings == 1 && other == 0
}

// resetPasswordDB is the database `hops reset-password` changes: the one that holds the admin's sign-in the old
// code reads (review 1, finding 13). Once the switch has run, that is its copy; before, hops.db is still old
// data, and holds it. Converted data with no copy holds no sign-in the old code reads: it refuses in plain
// words, changing nothing.
func resetPasswordDB(dataDir string) (string, error) {
	if p := filepath.Join(dataDir, oldDBName); exists(p) {
		return p, nil
	}
	p := filepath.Join(dataDir, "hops.db")
	if converted(p) {
		return "", fmt.Errorf("this preview build keeps the admin's sign-in in %s, which isn't in %s, so nothing was changed. "+
			"Copy the data folder of the HOPS you had before into %s, start this preview build once, stop it, then run this again",
			oldDBName, dataDir, dataDir)
	}
	return p, nil
}

// converted: the database at p is in the new form (it has the new tables' facts). Read only, creating nothing.
func converted(p string) bool {
	if !exists(p) {
		return false
	}
	dsn, err := database.SQLiteFileURI(p, "mode=ro")
	if err != nil {
		return false
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return false
	}
	defer db.Close()
	var n int
	err = db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'data_facts'`).Scan(&n)
	return err == nil && n == 1
}

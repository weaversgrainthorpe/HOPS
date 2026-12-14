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
	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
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
func reworkStart(cfg *config.Config) (storeDB *sql.DB, out api.UpgradeOutcome, restored restoreAtStart, ok bool) {
	ctx := context.Background()
	// A restore staged on Settings › Backups first, before hops.db is opened (plan phase 3.6b).
	restored, unsafe := applyRestoreAtStart(ctx, cfg.DataDir, version.String(), fetchOutsidePicture)
	if unsafe != nil {
		slog.Error("refusing to start", "component", "backup", "error", unsafe.Msg)
		runSafeMode(cfg, unsafe)
		return nil, out, restored, false
	}
	bm := openBackupManager(filepath.Join(cfg.DataDir, oldDBName))
	sw, err := switchFor(ctx, cfg, version.String(), hopstime.NowMillis(), bm, fetchOutsidePicture)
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
		return nil, out, restored, false
	}
	// The restored database is checked by the check at start (the 1.6 review; phase 3.6d: api SetUpgradeOutcome), and
	// what it finds is a line of the restore's report.
	return sw.Store, sw.Outcome, restored, true
}

// The start-up steps slowStepAhead names, for the log while the "HOPS is updating" page is shown.
const (
	stepRestore       = "applying the restore waiting on Settings › Backups"
	stepConvert       = "converting data an older HOPS left"
	stepReleaseChange = "the safety backup before the upgrade to this release"
)

// slowStepAhead names the start-up step ahead that can take noticeable time, "" when none (a normal start never
// shows the "HOPS is updating" page): a restore staged on Settings › Backups (an older backup is converted first,
// and fetches its pictures from other addresses), data in an older form (converted, with the same fetches), or
// data a different release last ran (its safety backup first; Task 199). Read only, changing nothing: data it
// can't read is "" (the start then refuses at once, on the "can't start safely" page).
func slowStepAhead(ctx context.Context, dir, running string) string {
	live := store.LiveDBPath(dir)
	if exists(database.PendingRestorePath(live)) {
		return stepRestore
	}
	if !exists(live) {
		return ""
	}
	uri, err := database.SQLiteFileURI(live, "mode=ro")
	if err != nil {
		return ""
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return ""
	}
	defer func() { _ = db.Close() }() // only read
	form, err := store.FindForm(ctx, db)
	switch {
	case err != nil || form == store.FormEmpty:
		return ""
	case form != store.FormNew:
		return stepConvert
	case version.Release(running) == "":
		return "" // a build with no release number takes no safety backup (upgradeAtStart)
	}
	f, err := store.ReadDataFacts(ctx, db)
	if err != nil {
		return ""
	}
	if c, err := version.CompareRelease(running, f.LastRunVersion); err != nil || c > 0 {
		return stepReleaseChange
	}
	return ""
}

// restoredOldSuffix names, beside the old code's copy, the restored backup's own old-form data waiting to become
// that copy once the restore is in place.
const restoredOldSuffix = ".restored"

// applyRestoreAtStart applies a restore staged in dir (store.ApplyRestore). The switch's copy for the old code
// (hops-old.db) follows it, so signing in (the copy's only reader until phase 3.12) takes the restored password:
//   - a backup in an older form is that old data itself: copied before its conversion, it becomes the copy once
//     the restore is in place;
//   - a backup in this HOPS's form holds no old-form data, and an older one whose data couldn't be kept: the copy
//     keeps its data from before the restore, takes the restored admin password, and loses its sign-ins.
//
// Only signing in still reads the copy (phase 3.10 b5c), so the admin is told only when signing in doesn't take the
// restored password; the copy's other data is nothing the admin uses, and a kept copy that couldn't be made is logged.
//
// unsafe: HOPS must not start (the files can't be resolved with certainty).
func applyRestoreAtStart(ctx context.Context, dir, running string, fetch store.Fetch) (restoreAtStart, *database.UnsafeStartError) {
	var out restoreAtStart
	old := filepath.Join(dir, oldDBName)
	waiting := old + restoredOldSuffix
	pending := database.PendingRestorePath(store.LiveDBPath(dir))
	kept := false
	if exists(pending) {
		if form, err := stagedForm(ctx, pending); err != nil {
			slog.Warn("couldn't read the staged backup's form, so its old data isn't kept for signing in; the old copy takes the restored admin password",
				"component", "backup", "error", err)
		} else if form != store.FormNew && form != store.FormEmpty {
			if err := copyStagedForOldCode(ctx, pending, waiting); err != nil {
				slog.Warn("couldn't keep the restored backup's old data for signing in; the old copy takes the restored admin password",
					"component", "backup", "error", err)
			} else {
				kept = true
			}
		}
	}
	a, err := store.ApplyRestore(ctx, dir, running, fetch)
	var unsafe *database.UnsafeStartError
	if errors.As(err, &unsafe) {
		return out, unsafe
	}
	out.Applied, out.Err = a, err
	if !out.applied() {
		if err := removeCopy(waiting); err != nil {
			slog.Warn("couldn't remove the restored backup's old data kept for the old code", "component", "backup", "error", err)
		}
		return out, nil
	}
	if n, ok := oldCopyFollows(ctx, dir, old, waiting, kept); ok {
		out.Notes = append(out.Notes, n)
	}
	return out, nil
}

// stagedForm is the form of the staged file at path.
func stagedForm(ctx context.Context, path string) (string, error) {
	uri, err := database.SQLiteFileURI(path, "mode=ro")
	if err != nil {
		return "", err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return "", err
	}
	defer func() { _ = db.Close() }() // only read
	return store.FindForm(ctx, db)
}

// copyStagedForOldCode copies the staged old-form file to to (a fresh copy; an earlier one removed first).
func copyStagedForOldCode(ctx context.Context, staged, to string) error {
	if err := removeCopy(to); err != nil {
		return err
	}
	uri, err := database.SQLiteFileURI(staged, "mode=ro")
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }() // only read
	if _, err := db.ExecContext(ctx, `VACUUM INTO '`+strings.ReplaceAll(to, "'", "''")+`'`); err != nil {
		_ = removeCopy(to) // a part-made copy is never used
		return fmt.Errorf("making the copy: %w", err)
	}
	return nil
}

// oldCopyFollows makes the old code's copy follow an applied restore (see applyRestoreAtStart); kept: this start
// made waiting (anything else there is never used as the copy). ok: the admin's notice, when signing in doesn't take
// the restored admin password.
func oldCopyFollows(ctx context.Context, dir, old, waiting string, kept bool) (n store.NewNotice, ok bool) {
	note := func(which string, err error) (store.NewNotice, bool) {
		n := store.NewNotice{Kind: "old-copy-restore", Subject: which}
		if err != nil {
			n.Detail = err.Error()
		}
		return n, true
	}
	if kept {
		if err := removeCopy(old); err != nil {
			return note("not-given", err)
		}
		if err := os.Rename(waiting, old); err != nil {
			return note("not-given", err)
		}
		return n, false
	}
	if !exists(old) {
		return n, false
	}
	if err := oldCopyTakesAdmin(ctx, dir, old); err != nil {
		return note("password-not-given", err)
	}
	return n, false
}

// oldCopyTakesAdmin gives the old code's copy the restored admin password, and ends its sign-ins.
func oldCopyTakesAdmin(ctx context.Context, dir, old string) error {
	live, err := database.Open(store.LiveDBPath(dir))
	if err != nil {
		return err
	}
	a, err := store.ReadAdmin(ctx, live)
	_ = live.Close() // only read
	if err != nil {
		return err
	}
	odb, err := database.Open(old)
	if err != nil {
		return err
	}
	defer func() { _ = odb.Close() }() // the writes below say whether they took
	if _, err := odb.ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change_password = 0 WHERE id = (SELECT id `+auth.TheAdmin+`)`,
		a.PasswordHash); err != nil {
		return err
	}
	_, err = odb.ExecContext(ctx, `DELETE FROM sessions`)
	return err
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

// lookOnlyChecks: in the look-only preview the status checker asks no site, as the copy holds the owner's sites; only
// the e2e's test server (--status-loopback-only) runs its checks, and they contact only this computer (Checker.LookOnly).
func lookOnlyChecks(cfg *config.Config, c *status.Checker) {
	if api.LookOnly(cfg) {
		c.LookOnly()
	}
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
		msg := failed.Plain // its technical words are logged by failedOutcome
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
		switch {
		case uf != nil && uf.Kind == store.UpgradeFailNewer:
			sw.Unsafe = noOldCopy(dir, newPath, why, msg)
			sw.Unsafe.Steps = []string{"1. Stop this preview build, then start the newer HOPS that last used this data folder (" + dir +
				") again. Nothing in it was changed."}
		case uf != nil:
			// Rejected (owner, 2026-12-08): the data is as it was, and the HOPS the admin had before still opens it.
			sw.Unsafe = rejectedUpgrade(newPath, failed)
			sw.Unsafe.Msg = msg
		default:
			sw.Unsafe = noOldCopy(dir, newPath, why, msg)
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
	if sw.Outcome.Failed && form != store.FormNew {
		// The upgrade of older data was rejected, so the data is still in its older form, with no settings this HOPS
		// can start on: the start ends here, on the page, in the upgrade's own words (review R26-1: never "HOPS couldn't
		// read its settings", which is what opening them would say). The copy for the old code goes too (R3).
		if err := removeCopy(oldPath); err != nil {
			slog.Warn("couldn't remove the copy for the old storage after a rejected upgrade", "component", "upgrade", "error", err)
		}
		sw.Unsafe = rejectedUpgrade(newPath, sw.Outcome)
	}
	return sw, nil
}

// rejectedUpgrade is the "can't start" page for an upgrade that was rejected: what happened as its lead, and its step,
// then the request for a report when the upgrade asks for one. Settings isn't open on that page, so it names no
// Settings page, and the report says where HOPS's log is.
func rejectedUpgrade(newPath string, out api.UpgradeOutcome) *database.UnsafeStartError {
	why, todo := out.Plain, ""
	if f := out.Failure; f != nil {
		why, todo = f.What, f.ToDo
	}
	step := "1. Stop this preview build, then start it again."
	if todo != "" {
		step = "1. Stop this preview build. " + strings.TrimSuffix(todo, ".") + "."
	}
	steps := []string{step}
	if out.Report {
		steps = append(steps, "2. "+plainerr.ReportOnStartPage+".")
	}
	return &database.UnsafeStartError{
		Msg:   why,
		Lead:  "This preview build of HOPS can't start: " + strings.TrimSuffix(why, ".") + ".",
		Files: []string{newPath},
		Steps: steps,
	}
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

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The carry step of a restore (design §4.5 step 2b; plan phase 1.6). A restore is staged (the backup
// unpacked to hops.db.restore-pending, the new admin row written) and applied at the next start; before
// the swap, Carry works on the staged file only, with the live database attached READ-ONLY, in one
// transaction:
//
//  1. checked:   the staged file is a sound database in this HOPS's form, with its admin row; else refused;
//  2. attached:  the live file attached read-only (mode=ro: it can't be written, nor its log folded in);
//  3. the carried facts (decision 10), one group at a time, each in its own savepoint: the staged file's
//     copy is replaced with the live one — backups (with backup_pictures and picture_files), health,
//     removed pictures, notices about the install (and kinds this HOPS doesn't know), the version check;
//  4. lost-said: a group whose live copy can't be read stays as the backup had it, and a notice says so
//     (owner, 2026-11-28: "Restore anyway, say what was lost");
//  5. revisions: every restored dashboard's revision raised past the live highest;
//  6. missing-pictures: a picture the restored data needs whose file isn't on disk is listed as missing
//     (Check database offers Remove later): never cleared, never a failed restore;
//  7. keys: PRAGMA foreign_key_check; then commit.
//
// A crash at any step leaves the live file untouched (it is only read) and the staged file without any of
// the carry (the transaction never committed), so the next start runs the carry again from the start.
// Then the caller swaps the files with today's journal (design §4.5 2c; phase 3.6). Unwired until 3.6.

// CarrySteps are the carry's steps, in order: a crash test stops after each.
var CarrySteps = []string{"checked", "attached", "backups", "health", "removed-pictures", "notices",
	"version-check", "lost-said", "revisions", "missing-pictures", "keys"}

// Test seams, nil in HOPS: carryCrashAfter stops the carry dead after the named step, as a power cut
// would; carryAfterAttach runs on the carry's transaction once the live file is attached.
var (
	carryCrashAfter  func(step string) bool
	carryAfterAttach func(ctx context.Context, q querier)
)

var errCarryCrash = errors.New("simulated crash in the carry")

// CarryResult is what the carry did that the admin must see (it is also in the staged file's notices).
type CarryResult struct {
	// Lost: carried facts that couldn't be read from the live database; they are as the backup had them.
	Lost []LostFact
	// MissingPictures: files the restored data needs that aren't in the pictures folder (shown as missing).
	MissingPictures []string
	// UncheckedPictures: files that couldn't be looked for (couldn't check, not "missing").
	UncheckedPictures []LostFact
	// RevisionsGuessed: the live highest revision couldn't be read, so the restored revisions were raised by
	// HOPS's clock in milliseconds, past any revision a save could have reached.
	RevisionsGuessed bool
}

// LostFact is one group of facts (or one picture) that couldn't be read, and why.
type LostFact struct{ What, Detail string }

// A carryGroup is a set of carried tables that go together.
type carryGroup struct {
	name string
	run  func(ctx context.Context, q querier) error
}

var carryGroups = []carryGroup{
	{"backups", carryBackups},
	{"health", replaceTables("db_health")},
	{"removed-pictures", replaceTables("picture_removals", "removed_pictures", "removed_picture_uses")},
	{"notices", carryNotices},
	{"version-check", replaceTables("version_check")},
}

// restoreRefused is a carry that couldn't start: the staged file is the problem; nothing was changed.
func restoreRefused(why, detail string) *Refused {
	return &Refused{What: "The restore didn't happen, and HOPS is still using the data it had before, unchanged: " + why,
		Technical: detail}
}

const carryFailed = "The restore didn't happen, and HOPS is still using the data it had before, unchanged. " +
	"Restart HOPS from Settings › Global settings, then try the restore again on Settings › Backups"

// Carry carries today's facts into the staged file (see above). It never writes to livePath. picturesDir is
// the data folder's pictures/ folder, where restored pictures are looked for.
func Carry(ctx context.Context, stagedPath, livePath, picturesDir string) (res *CarryResult, err error) {
	res = &CarryResult{}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(stagedPath)+"?_pragma=foreign_keys(1)")
	if err != nil {
		return nil, failure(carryFailed, "opening the staged file", err)
	}
	defer func() { _ = db.Close() }() // the staged file is only read until the commit, which says whether it took
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, restoreRefused("the backup's file can't be opened. Choose another backup on Settings › Backups",
			"opening the staged file: "+err.Error())
	}
	defer func() { _ = conn.Close() }() // closing rolls back anything not committed; the error being returned says why

	if err := checkStaged(ctx, conn); err != nil {
		return nil, err
	}
	if crashedAt("checked") {
		return nil, errCarryCrash
	}

	// Read-only, so the live file can't be written: not by a mistake here, nor by folding its log back in.
	_, attachErr := conn.ExecContext(ctx, `ATTACH DATABASE ? AS live`, "file:"+filepath.ToSlash(livePath)+"?mode=ro")
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, failure(carryFailed, "starting the carry", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback() // nothing of the carry is kept; the error being returned says why
		}
	}()
	if carryAfterAttach != nil {
		carryAfterAttach(ctx, tx)
	}
	if crashedAt("attached") {
		return nil, errCarryCrash
	}

	for _, g := range carryGroups {
		if attachErr != nil {
			res.Lost = append(res.Lost, LostFact{g.name, "the database HOPS had before couldn't be opened: " + attachErr.Error()})
		} else if err := inSavepoint(ctx, tx, g.run); err != nil {
			var keep *keepGoing
			if !errors.As(err, &keep) {
				return nil, err
			}
			res.Lost = append(res.Lost, LostFact{g.name, keep.cause.Error()})
		}
		if crashedAt(g.name) {
			return nil, errCarryCrash
		}
	}

	now := hopstime.NowMillis()
	for _, l := range res.Lost {
		if err := raiseNotice(ctx, tx, NewNotice{Kind: "restore-facts-lost", Subject: l.What, At: now, Detail: l.Detail}); err != nil {
			return nil, err
		}
	}
	if crashedAt("lost-said") {
		return nil, errCarryCrash
	}

	if err := raiseRevisions(ctx, tx, attachErr == nil, now, res); err != nil {
		return nil, err
	}
	if crashedAt("revisions") {
		return nil, errCarryCrash
	}

	if err := listMissingPictures(ctx, tx, picturesDir, now, res); err != nil {
		return nil, err
	}
	if crashedAt("missing-pictures") {
		return nil, errCarryCrash
	}

	if err := keysHold(ctx, tx); err != nil {
		return nil, err
	}
	if crashedAt("keys") {
		return nil, errCarryCrash
	}
	if err := tx.Commit(); err != nil {
		return nil, failure(carryFailed, "committing the carry", err)
	}
	committed = true
	return res, nil
}

func crashedAt(step string) bool { return carryCrashAfter != nil && carryCrashAfter(step) }

// checkStaged refuses a staged file that is damaged, not in this HOPS's form (an older one is converted
// first, design §4.5 2a, phase 2), or without the admin row the restore wrote. It only reads.
func checkStaged(ctx context.Context, q querier) error {
	rows, err := q.QueryContext(ctx, `PRAGMA main.quick_check`)
	if err != nil {
		return restoreRefused("the backup's file is damaged or isn't a HOPS database. Choose another backup on "+
			"Settings › Backups", "quick_check: "+err.Error())
	}
	var problems []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return restoreRefused("the backup's file is damaged. Choose another backup on Settings › Backups", "quick_check: "+err.Error())
		}
		if s != "ok" {
			problems = append(problems, s)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return restoreRefused("the backup's file is damaged. Choose another backup on Settings › Backups", "quick_check: "+err.Error())
	}
	if len(problems) > 0 {
		return restoreRefused("the backup's file is damaged. Choose another backup on Settings › Backups",
			"quick_check: "+strings.Join(problems, "; "))
	}
	tables, err := Schema()
	if err != nil {
		return failure(carryFailed, "building the schema", err)
	}
	var missing []string
	for _, t := range tables {
		var n int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM main.sqlite_schema WHERE type = 'table' AND name = ?`, t.Name).Scan(&n); err != nil {
			return restoreRefused("the backup's file can't be read. Choose another backup on Settings › Backups", err.Error())
		}
		if n == 0 {
			missing = append(missing, t.Name)
		}
	}
	if len(missing) > 0 {
		return restoreRefused("the backup's file isn't in the form this HOPS uses. Choose another backup on "+
			"Settings › Backups", "tables missing: "+strings.Join(missing, ", "))
	}
	var admins int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM main.admin`).Scan(&admins); err != nil {
		return restoreRefused("the backup's file can't be read. Choose another backup on Settings › Backups", err.Error())
	}
	if admins != 1 {
		return restoreRefused("the backup's file has no admin account. Restore it again on Settings › Backups, "+
			"which asks for a new password", fmt.Sprintf("%d admin rows", admins))
	}
	return nil
}

// keepGoing: a group's live copy couldn't be read; its savepoint was rolled back and the carry goes on.
type keepGoing struct{ cause error }

func (k *keepGoing) Error() string { return k.cause.Error() }

// inSavepoint runs fn in a savepoint: an error rolls back fn's writes only, and is returned as *keepGoing.
// If even the rollback fails, the carry can't go on safely: a failure (the restore doesn't happen).
func inSavepoint(ctx context.Context, q querier, fn func(ctx context.Context, q querier) error) error {
	if _, err := q.ExecContext(ctx, `SAVEPOINT carry_group`); err != nil {
		return failure(carryFailed, "starting a carried group", err)
	}
	if err := fn(ctx, q); err != nil {
		if _, rerr := q.ExecContext(ctx, `ROLLBACK TO carry_group`); rerr != nil {
			return failure(carryFailed, "undoing a carried group that failed ("+err.Error()+")", rerr)
		}
		if _, rerr := q.ExecContext(ctx, `RELEASE carry_group`); rerr != nil {
			return failure(carryFailed, "ending a carried group that failed ("+err.Error()+")", rerr)
		}
		return &keepGoing{err}
	}
	if _, err := q.ExecContext(ctx, `RELEASE carry_group`); err != nil {
		return failure(carryFailed, "ending a carried group", err)
	}
	return nil
}

// tableCols are a table's columns, from the Go schema, for copying it.
func tableCols(name string) (string, error) {
	tables, err := Schema()
	if err != nil {
		return "", err
	}
	for _, t := range tables {
		if t.Name == name {
			var cols []string
			for _, c := range t.Cols {
				cols = append(cols, c.Name)
			}
			return strings.Join(cols, ", "), nil
		}
	}
	return "", fmt.Errorf("no table %s in the schema", name)
}

// copyLive copies every row of the live table into the staged one.
func copyLive(ctx context.Context, q querier, table, where string) error {
	cols, err := tableCols(table)
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `INSERT INTO main.`+table+` (`+cols+`) SELECT `+cols+` FROM live.`+table+` `+where); err != nil {
		return fmt.Errorf("copying %s: %w", table, err)
	}
	return nil
}

// replaceTables is a group that replaces the staged tables (parents first) with the live ones.
func replaceTables(tables ...string) func(ctx context.Context, q querier) error {
	return func(ctx context.Context, q querier) error {
		for i := len(tables) - 1; i >= 0; i-- {
			if _, err := q.ExecContext(ctx, `DELETE FROM main.`+tables[i]); err != nil {
				return fmt.Errorf("emptying %s: %w", tables[i], err)
			}
		}
		for _, t := range tables {
			if err := copyLive(ctx, q, t, ``); err != nil {
				return err
			}
		}
		return nil
	}
}

// carryBackups: the backups list and its pictures. picture_files becomes the live rows plus any staged row
// the restored data needs that live lacks (controller's answer Q1, 2026-11-28; ruling "Missing picture
// files": such a row whose file is gone is listed as missing, and Check database offers Remove).
func carryBackups(ctx context.Context, q querier) error {
	for _, s := range []string{
		`DELETE FROM main.backup_pictures`,
		`DELETE FROM main.backups`,
		`DELETE FROM main.picture_files WHERE sha256 NOT IN (SELECT picture_sha256 FROM main.icons WHERE picture_sha256 IS NOT NULL
  UNION SELECT picture_sha256 FROM main.backgrounds WHERE picture_sha256 IS NOT NULL)`,
	} {
		if _, err := q.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("clearing the backup's own backups list: %w", err)
		}
	}
	if err := copyLive(ctx, q, "picture_files", `WHERE true ON CONFLICT (sha256) DO UPDATE SET media_type = excluded.media_type,
  bytes = excluded.bytes, added_at = excluded.added_at`); err != nil {
		return err
	}
	if err := copyLive(ctx, q, "backups", ``); err != nil {
		return err
	}
	return copyLive(ctx, q, "backup_pictures", ``)
}

// carryNotices: the staged file's notices about the install go; live's notices about the install and of
// kinds this HOPS doesn't know come in (decision 12: never dropped), live winning on the same kind and
// subject (controller's answer Q3, 2026-11-28). Notices about the data roll back with it.
func carryNotices(ctx context.Context, q querier) error {
	install := sqlList(installKinds())
	if _, err := q.ExecContext(ctx, `DELETE FROM main.notices WHERE kind IN (`+install+`)`); err != nil {
		return fmt.Errorf("clearing the backup's notices about the install: %w", err)
	}
	type liveNotice struct {
		id              int64
		kind            string
		subject, detail sql.NullString
		raised          int64
		count, about    sql.NullInt64
	}
	var list []liveNotice
	if err := eachRow(ctx, q, `SELECT id, kind, subject, raised_at, count, about_at, detail FROM live.notices
WHERE kind IN (`+install+`) OR kind NOT IN (`+sqlList(knownKinds())+`) ORDER BY id`, func(s scanner) error {
		var n liveNotice
		if err := s.Scan(&n.id, &n.kind, &n.subject, &n.raised, &n.count, &n.about, &n.detail); err != nil {
			return err
		}
		list = append(list, n)
		return nil
	}); err != nil {
		return fmt.Errorf("reading the notices: %w", err)
	}
	for _, n := range list {
		if _, err := q.ExecContext(ctx, `DELETE FROM main.notices WHERE kind = ? AND ifnull(subject, '') = ifnull(?, '')`, n.kind, n.subject); err != nil {
			return fmt.Errorf("making room for notice %d: %w", n.id, err)
		}
		r, err := q.ExecContext(ctx, `INSERT INTO main.notices (kind, subject, raised_at, count, about_at, detail) VALUES (?, ?, ?, ?, ?, ?)`,
			n.kind, n.subject, n.raised, n.count, n.about, n.detail)
		if err != nil {
			return fmt.Errorf("copying notice %d: %w", n.id, err)
		}
		id, err := r.LastInsertId()
		if err != nil {
			return fmt.Errorf("copying notice %d: %w", n.id, err)
		}
		if _, err := q.ExecContext(ctx, `INSERT INTO main.notice_items (notice_id, position, subject, detail)
SELECT ?, position, subject, detail FROM live.notice_items WHERE notice_id = ?`, id, n.id); err != nil {
			return fmt.Errorf("copying notice %d's list: %w", n.id, err)
		}
	}
	return nil
}

// raiseRevisions puts every restored dashboard's revision past the live highest, so no save begun before
// the restore lands on the restored data (its base revision is stale). If the live highest can't be read,
// the revisions are raised by HOPS's clock in milliseconds: past any count of saves, and said in the result.
func raiseRevisions(ctx context.Context, q querier, attached bool, now int64, res *CarryResult) error {
	var by int64
	err := errors.New("the database HOPS had before couldn't be opened")
	if attached {
		var m sql.NullInt64
		if err = q.QueryRowContext(ctx, `SELECT max(revision) FROM live.dashboards`).Scan(&m); err == nil {
			by = m.Int64
		}
	}
	if err != nil {
		by, res.RevisionsGuessed = now, true
	}
	if _, err := q.ExecContext(ctx, `UPDATE main.dashboards SET revision = revision + ?`, by); err != nil {
		return failure(carryFailed, "raising the restored dashboards' save counts", err)
	}
	return nil
}

// listMissingPictures looks for each picture the restored data needs; one whose file isn't there is listed
// as missing (never cleared, never a failed restore), one that can't be looked for as unchecked; both in a
// notice in the staged file.
func listMissingPictures(ctx context.Context, q querier, dir string, now int64, res *CarryResult) error {
	type pic struct{ sha, media string }
	var pics []pic
	if err := eachRow(ctx, q, `SELECT sha256, media_type FROM main.picture_files WHERE sha256 IN
  (SELECT picture_sha256 FROM main.icons UNION SELECT picture_sha256 FROM main.backgrounds) ORDER BY sha256`, func(s scanner) error {
		var p pic
		if err := s.Scan(&p.sha, &p.media); err != nil {
			return err
		}
		pics = append(pics, p)
		return nil
	}); err != nil {
		return failure(carryFailed, "reading which pictures the restored data needs", err)
	}
	var items []NoticeItem
	for _, p := range pics {
		name := fileName(p.sha, p.media)
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				res.MissingPictures = append(res.MissingPictures, name)
				items = append(items, NoticeItem{Subject: name})
			} else {
				res.UncheckedPictures = append(res.UncheckedPictures, LostFact{name, err.Error()})
				items = append(items, NoticeItem{Subject: name, Detail: "couldn't look for it: " + err.Error()})
			}
		}
	}
	if len(items) == 0 {
		return nil
	}
	return raiseNotice(ctx, q, NewNotice{Kind: "pictures-missing", Subject: "restore", At: now, Items: items})
}

// keysHold runs PRAGMA foreign_key_check on the staged file: a broken link refuses the restore.
func keysHold(ctx context.Context, q querier) error {
	var bad []string
	if err := eachRow(ctx, q, `PRAGMA main.foreign_key_check`, func(s scanner) error {
		var tbl, parent string
		var rowid, fkid sql.NullInt64
		if err := s.Scan(&tbl, &rowid, &parent, &fkid); err != nil {
			return err
		}
		bad = append(bad, fmt.Sprintf("%s row %d → %s", tbl, rowid.Int64, parent))
		return nil
	}); err != nil {
		return failure(carryFailed, "checking the restored data's links", err)
	}
	if len(bad) > 0 {
		return restoreRefused("the backup's data has links that don't hold. Choose another backup on Settings › Backups",
			"foreign_key_check: "+strings.Join(bad, "; "))
	}
	return nil
}

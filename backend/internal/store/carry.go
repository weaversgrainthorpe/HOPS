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
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// The carry step of a restore (design §4.5 step 2b; plan phase 1.6). A restore is staged (the backup
// unpacked to hops.db.restore-pending, the new admin row written) and applied at the next start; before
// the swap, Carry writes only the staged file, and reads the live one through connections of its own that
// are READ-ONLY (mode=ro: the live file can't be written, nor its log folded in), so damage in the live file
// can never reach the staged file's transaction (review 1, ruling 1). Its steps:
//
//  1. checked:  the staged file is there, sound, in this HOPS's form, with its admin row; else refused;
//  2. read:     each group of carried facts (decision 10) read from the live file on a fresh read-only
//     connection — backups (with their picture sets and picture_files), notices about the install (and kinds
//     this HOPS doesn't know), health, removed pictures, the version check, that the 3.2 Sample was added — and the live highest revision,
//     and the paired computers, which go back with the data and are only compared (restore_computers.go). A
//     group that can't be read is lost and said (owner, 2026-11-28: "Restore anyway, say what was lost");
//  3. one write step per group (named as the group), in one transaction on the staged file: its copy
//     replaced with the live one. Health: cleared, damage and last full check alike (they were the replaced
//     database's; review 1, ruling 2; review 2, R2-1), the damage kept as history in a notice. A staged file that can't take a
//     group is refused, naming the backup;
//  4. cleared:  sign-ins, secrets and status results emptied, whether or not the backup was scrubbed (R17, R3);
//  5. lost-said: a line of the restore's report for each group lost, and for the save counts if they were guessed;
//  6. revisions: every restored dashboard's revision raised past the live highest;
//  7. missing-pictures: an earlier notice of missing pictures goes (R3), and a picture the restored data
//     needs whose file isn't on disk (in neither the backup nor the data folder) is made plain (round 29, owner
//     "a"): each use cleared, the icon or background gone, each place a line of the restore's report; one that
//     can't be looked for is a line too, left as it is; never a failed restore;
//  8. report:   the restore's one report (writeRestoreReport): its conversion's list, the lines above, each paired
//     computer the restore changed (or that they couldn't be read), and the
//     notices this carry raised folded in;
//  9. keys:     PRAGMA foreign_key_check; then commit.
//
// A crash at any step leaves the live file untouched (it is only read) and the staged file without any of
// the carry (the transaction never committed; a power cut's hot journal is rolled back when the file is next
// opened, so the swap must never move the staged file apart from its -journal: phase 3.6). After the commit
// and before the swap, the next start simply carries again. The steps' names, in order, are carry_test.go's CarrySteps.

// Test seams, nil in HOPS: carryCrashAfter stops the carry dead after the named step, as a power cut would;
// carryLiveOpened runs on each read-only connection to the live file once it is open.
var (
	carryCrashAfter func(step string) bool
	carryLiveOpened func(ctx context.Context, live *sql.DB)
)

var errCarryCrash = errors.New("simulated crash in the carry")

// CarryResult is what the carry did that the admin must see (it is also in the staged file's notices).
type CarryResult struct {
	// Lost: carried facts that couldn't be read from the live database; they are as the backup had them.
	Lost []LostFact
	// MissingPictures: files the restored data needs that aren't in the pictures folder: what used each is made plain,
	// and its icon or background removed (makeMissingPlain).
	MissingPictures []string
	// UncheckedPictures: files that couldn't be looked for (couldn't check, not "missing").
	UncheckedPictures []LostFact
	// RevisionsGuessed: the live highest revision couldn't be read, so the restored revisions were raised by
	// HOPS's clock in milliseconds, past any revision a save could have reached; said in a notice too.
	RevisionsGuessed bool
}

// LostFact is one group of facts (or one picture) that couldn't be read, and why.
type LostFact struct{ What, Detail string }

// tableData is rows read from one table, in the Go schema's column order.
type tableData struct {
	table string
	cols  []string
	rows  [][]any
}

// groupData is a group's rows as read from the live file, by table.
type groupData map[string]*tableData

// A carryGroup is a set of carried tables that go together: how to read them from the live file, and how to
// write them into the staged file.
type carryGroup struct {
	name  string
	read  func(ctx context.Context, live querier) (groupData, error)
	write func(ctx context.Context, staged querier, d groupData, now int64) error
}

var carryGroups = []carryGroup{
	{"backups", readTables(nil, "picture_files", "backup_picture_sets", "backup_set_pictures", "backups", "backup_picture_names"), writeBackups},
	// Today's icons and backgrounds the backup doesn't have, kept in their lists (owner, 2026-12-05; carry_pictures.go).
	{"pictures", readPictureLists, writePictureLists},
	// Notices before health: the notices step replaces the backup's install notices, and health then raises
	// its history notice among them.
	{"notices", readNotices, writeNotices},
	{"health", readTables(nil, "db_health"), writeHealth},
	{"removed-pictures", readTables(nil, "picture_removals", "removed_pictures", "removed_picture_uses"), writeRemovals},
	{"version-check", readTables(nil, "version_check"), replaceWith("version_check")},
	{"sample-added", readSampleAdded, writeSampleAdded},
}

// carryClears are the tables a backup never brings in, emptied by the carry itself so an unscrubbed backup
// can't bring them (R17: sign-ins, secrets; R3: status results). The admin row is the one the restore wrote.
var carryClears = []string{"sessions", "server_secrets", "tile_status"}

// restoreReplaces are install notices about the restored data's own state: this restore raises its own (the
// missing pictures here), so an earlier one is never carried (R3; review S14). What the check at the start that
// applies it finds is the database check's (phase 3.6d), never a stored notice. That HOPS started as new beside backups
// from before was about the data this restore replaces (Task 8.39).
var restoreReplaces = []string{"pictures-missing", StartedAsNewKind}

// restoreRefused is a carry that couldn't go on: the staged file is the problem (cause, one restoreCauseWords knows);
// nothing was changed.
func restoreRefused(cause, detail string) *Refused {
	return &Refused{What: restoreCauseText(cause), Cause: cause, Technical: detail}
}

// carryFailed: the carry failed for a cause that isn't the staged file's.
const carryFailed = "HOPS couldn't carry today's list of backups and notices into the restored data"

// Carry carries today's facts into the staged file (see above). It never writes to livePath. picturesDir is
// the data folder's pictures/ folder, where restored pictures are looked for.
func Carry(ctx context.Context, stagedPath, livePath, picturesDir string) (res *CarryResult, err error) {
	res = &CarryResult{}
	// Never open (and so make) a staged file that isn't there (R27).
	if _, err := os.Stat(stagedPath); err != nil {
		return nil, restoreRefused(causeFileGone,
			"finding the staged file: "+err.Error())
	}
	uri, err := sqlitefile.URI(stagedPath, "mode=rw&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, failure(carryFailed, "naming the staged file", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, failure(carryFailed, "opening the staged file", err)
	}
	defer func() { _ = db.Close() }() // the staged file is only read until the commit, which says whether it took
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, restoreRefused(causeFileUnopenable,
			"opening the staged file: "+err.Error())
	}
	defer func() { _ = conn.Close() }() // closing rolls back anything not committed; the error being returned says why

	if err := checkStaged(ctx, conn); err != nil {
		return nil, err
	}
	if crashedAt("checked") {
		return nil, errCarryCrash
	}

	// Read every group from the live file first, each on a connection of its own.
	data := make([]groupData, len(carryGroups))
	for i, g := range carryGroups {
		d, err := readLive(ctx, livePath, g.read)
		if err != nil {
			res.Lost = append(res.Lost, LostFact{g.name, err.Error()})
			continue
		}
		data[i] = d
	}
	liveMax, maxErr := readLiveMaxRevision(ctx, livePath)
	computers, computersErr := readLive(ctx, livePath, readComputers)
	if crashedAt("read") {
		return nil, errCarryCrash
	}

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
	now := hopstime.NowMillis()
	for i, g := range carryGroups {
		if data[i] != nil {
			if err := g.write(ctx, tx, data[i], now); err != nil {
				return nil, restoreRefused(causeRecordsRefused,
					"writing "+g.name+" into the staged file: "+err.Error())
			}
		}
		if crashedAt(g.name) {
			return nil, errCarryCrash
		}
	}

	if err := markNotYetLogged(ctx, tx, now); err != nil {
		return nil, err
	}
	for _, t := range carryClears {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+t); err != nil {
			return nil, failure(carryFailed, "emptying "+t+" in the staged file", err)
		}
	}
	// The status results were emptied: tracking starts again now (R3).
	if err := RestartStatusTracking(ctx, tx, now); err != nil {
		return nil, restoreRefused(causeRecordsRefused, "restarting status tracking in the staged file: "+technicalOf(err))
	}
	if crashedAt("cleared") {
		return nil, errCarryCrash
	}

	if maxErr != nil {
		liveMax, res.RevisionsGuessed = now, true
	}
	said := res.Lost
	if res.RevisionsGuessed {
		said = append(said[:len(said):len(said)], LostFact{"save-counts", maxErr.Error()})
	}
	for _, l := range said {
		if err := raiseNotice(ctx, tx, NewNotice{Kind: "restore-facts-lost", Subject: l.What, At: now, Detail: l.Detail}); err != nil {
			return nil, failure(carryFailed, "saying what couldn't be carried", err)
		}
	}
	if crashedAt("lost-said") {
		return nil, errCarryCrash
	}

	if _, err := tx.ExecContext(ctx, `UPDATE dashboards SET revision = revision + ?`, liveMax); err != nil {
		return nil, failure(carryFailed, "raising the restored dashboards' save counts", err)
	}
	if crashedAt("revisions") {
		return nil, errCarryCrash
	}

	made, unchecked, err := makeMissingPlain(ctx, tx, picturesDir, res)
	if err != nil {
		return nil, err
	}
	if crashedAt("missing-pictures") {
		return nil, errCarryCrash
	}
	lines := unchecked
	if computersErr != nil { // said whatever the backup has: with none in it, the ones paired before the restore are gone
		lines = append(lines, NoticeItem{Kind: ItemComputersUnread, Detail: computersErr.Error()})
	} else {
		changed, err := computersChanged(ctx, tx, computers)
		if err != nil {
			return nil, failure(carryFailed, "comparing the paired computers", err)
		}
		lines = append(lines, changed...)
	}
	// The restore's one report (round 29): what it did, in one notice.
	if err := writeRestoreReport(ctx, tx, made, lines, StagedBackupMadeAt(ctx, livePath)); err != nil {
		return nil, err
	}
	if crashedAt("report") {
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

// readLive runs read on a fresh read-only connection to the live file, so damage met by one read can't
// touch another, nor the staged file.
func readLive[T any](ctx context.Context, livePath string, read func(ctx context.Context, live querier) (T, error)) (T, error) {
	var zero T
	uri, err := sqlitefile.URI(livePath, "mode=ro")
	if err != nil {
		return zero, fmt.Errorf("naming the database HOPS had before: %w", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return zero, fmt.Errorf("opening the database HOPS had before: %w", err)
	}
	defer func() { _ = db.Close() }() // read-only: closing can't lose anything
	db.SetMaxOpenConns(1)
	if carryLiveOpened != nil {
		carryLiveOpened(ctx, db)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return zero, fmt.Errorf("reading the database HOPS had before: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	return read(ctx, tx)
}

func readLiveMaxRevision(ctx context.Context, livePath string) (int64, error) {
	return readLive(ctx, livePath, func(ctx context.Context, q querier) (int64, error) {
		var m sql.NullInt64
		if err := q.QueryRowContext(ctx, `SELECT max(revision) FROM dashboards`).Scan(&m); err != nil {
			return 0, fmt.Errorf("reading the highest save count: %w", err)
		}
		return m.Int64, nil
	})
}

// readTables reads whole tables (where, by table, narrows one).
func readTables(where map[string]string, tables ...string) func(ctx context.Context, q querier) (groupData, error) {
	return func(ctx context.Context, q querier) (groupData, error) {
		d := groupData{}
		for _, t := range tables {
			td, err := readTable(ctx, q, t, where[t])
			if err != nil {
				return nil, err
			}
			d[t] = td
		}
		return d, nil
	}
}

func readTable(ctx context.Context, q querier, table, where string) (*tableData, error) {
	cols, err := tableColumns(table)
	if err != nil {
		return nil, err
	}
	td := &tableData{table: table, cols: cols}
	if err := eachRow(ctx, q, `SELECT `+strings.Join(cols, ", ")+` FROM `+table+` `+where, func(s scanner) error {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := s.Scan(ptrs...); err != nil {
			return err
		}
		td.rows = append(td.rows, vals)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("reading %s: %w", table, err)
	}
	return td, nil
}

// insertRows writes td's rows into the staged file's table; suffix (an ON CONFLICT) is added to each.
func insertRows(ctx context.Context, q querier, td *tableData, suffix string) error {
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(td.cols)), ", ")
	for _, r := range td.rows {
		if _, err := q.ExecContext(ctx, `INSERT INTO `+td.table+` (`+strings.Join(td.cols, ", ")+`) VALUES (`+marks+`) `+suffix, r...); err != nil {
			return fmt.Errorf("writing %s: %w", td.table, err)
		}
	}
	return nil
}

// tableColumns are a table's columns, from the Go schema.
func tableColumns(name string) ([]string, error) {
	tables, err := Schema()
	if err != nil {
		return nil, err
	}
	for _, t := range tables {
		if t.Name == name {
			var cols []string
			for _, c := range t.Cols {
				cols = append(cols, c.Name)
			}
			return cols, nil
		}
	}
	return nil, fmt.Errorf("no table %s in the schema", name)
}

// replaceWith is a group write that replaces the staged tables (parents first) with the live rows.
func replaceWith(tables ...string) func(ctx context.Context, q querier, d groupData, now int64) error {
	return func(ctx context.Context, q querier, d groupData, _ int64) error {
		for i := len(tables) - 1; i >= 0; i-- {
			if _, err := q.ExecContext(ctx, `DELETE FROM `+tables[i]); err != nil {
				return fmt.Errorf("emptying %s: %w", tables[i], err)
			}
		}
		for _, t := range tables {
			if err := insertRows(ctx, q, d[t], ``); err != nil {
				return err
			}
		}
		return nil
	}
}

// onceRestoreConverted marks, in a staged file, the conversion of an older backup at its restore (phase 3.6b):
// its time is the conversion's list of removed pictures (event "restore"), which the carry keeps beside today's
// lists. The carry replaces it with onceRestoreNotYetLoggedConverted (same time), so a second carry (a start that
// stopped after the first carry's commit, before the swap) still keeps that list.
const onceRestoreConverted = "restore-converted"

// onceRestoreNoBackgroundsList marks, beside onceRestoreConverted, a converted backup with no backgrounds list (every
// backup a released HOPS made; restore_convert.go). The carry raises restore-backgrounds-kept while it is
// there (each carry: a second carry replaces the install notices the first raised it among), and ApplyRestore
// removes it with the marks below once the restore is in place.
const onceRestoreNoBackgroundsList = "restore-no-backgrounds-list"

// What a restore still has to write to HOPS's log once it is in place (review r23, R23-1): the carry writes them in
// its own transaction, so they land with the restored data or not at all, and ApplyRestore reads them from the live
// file after the swap (the start that finishes it, or one that tidies up after it while its journal is still there),
// logs, and removes them. onceRestoreNotYetLogged: the missing pictures; onceRestoreNotYetLoggedConverted (at: the
// conversion's time): the conversion's list too.
const (
	onceRestoreNotYetLogged          = "restore-not-yet-logged"
	onceRestoreNotYetLoggedConverted = "restore-not-yet-logged-converted"
)

// markNotYetLogged, in the carry's transaction: the conversion's mark becomes "not yet logged, converted" (its time
// kept), the restore is marked "not yet logged", and a backup with no backgrounds list says so in its notice.
// A mark already there (an earlier carry of this staged file) is kept as it was.
func markNotYetLogged(ctx context.Context, q querier, now int64) error {
	at, converted, err := DoneOnce(ctx, q, onceRestoreConverted)
	if err != nil {
		return err
	}
	if converted {
		if _, err := MarkDoneOnce(ctx, q, onceRestoreNotYetLoggedConverted, at); err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM once_done WHERE name = ?`, onceRestoreConverted); err != nil {
			return failure(carryFailed, "removing the conversion's mark from the staged file", err)
		}
	}
	if _, err := MarkDoneOnce(ctx, q, onceRestoreNotYetLogged, now); err != nil {
		return err
	}
	_, noList, err := DoneOnce(ctx, q, onceRestoreNoBackgroundsList)
	if err != nil || !noList {
		return err
	}
	if err := raiseNotice(ctx, q, NewNotice{Kind: "restore-backgrounds-kept", At: now}); err != nil {
		return failure(carryFailed, "saying the backup was made before the backgrounds list", err)
	}
	return nil
}

// writeRemovals: the staged file's lists of removed pictures are replaced with today's, except the list the
// conversion of this restore wrote (a power cut between the conversion and the carry's commit converts nothing
// again, so the list kept by the mark is the only record of those pictures): it is kept, after today's, with its
// notice.
func writeRemovals(ctx context.Context, q querier, d groupData, now int64) error {
	at, converted, err := DoneOnce(ctx, q, onceRestoreConverted)
	if err == nil && !converted { // carried before, at a start that stopped before the swap: the mark kept its time
		at, converted, err = DoneOnce(ctx, q, onceRestoreNotYetLoggedConverted)
	}
	if err != nil {
		return err
	}
	var keep []Removal
	if converted {
		all, err := ListRemovals(ctx, q)
		if err != nil {
			return err
		}
		for _, r := range all {
			if r.Event == "restore" && r.At == at {
				keep = append(keep, r)
			}
		}
	}
	if err := replaceWith("picture_removals", "removed_pictures", "removed_picture_uses")(ctx, q, d, now); err != nil {
		return err
	}
	for _, r := range keep {
		r.ID = 0
		if _, err := RecordRemoval(ctx, q, r); err != nil {
			return err
		}
	}
	if len(keep) == 0 {
		return nil
	}
	var n int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM notices WHERE kind = 'pictures-removed' AND subject = 'restore'
  AND raised_at = ?`, at).Scan(&n); err != nil {
		return fmt.Errorf("looking for the restore's removed-pictures notice: %w", err)
	}
	if n > 0 {
		return nil // the notices weren't replaced (they couldn't be read), so the conversion's own is still there
	}
	return raiseNotice(ctx, q, NewNotice{Kind: "pictures-removed", Subject: "restore", At: at})
}

// writeBackups: the backups list and its pictures. picture_files becomes every live row plus any staged row
// the restored data needs that live lacks (controller's answer Q1, 2026-11-28; one whose file is gone is made
// plain and listed afterwards, makeMissingPlain). A live row nothing needs is carried too: the picture sweep decides
// what goes, not the carry.
func writeBackups(ctx context.Context, q querier, d groupData, _ int64) error {
	for _, s := range []string{
		`DELETE FROM backup_picture_names`,
		`DELETE FROM backups`,
		`DELETE FROM backup_picture_sets`, // their pictures go with them
		`DELETE FROM picture_files WHERE sha256 NOT IN (SELECT picture_sha256 FROM icons WHERE picture_sha256 IS NOT NULL
  UNION SELECT picture_sha256 FROM backgrounds WHERE picture_sha256 IS NOT NULL)`,
	} {
		if _, err := q.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("clearing the backup's own backups list: %w", err)
		}
	}
	if err := insertRows(ctx, q, d["picture_files"], `ON CONFLICT (sha256) DO UPDATE SET media_type = excluded.media_type,
  bytes = excluded.bytes, added_at = excluded.added_at`); err != nil {
		return err
	}
	for _, t := range []string{"backup_picture_sets", "backup_set_pictures", "backups"} {
		if err := insertRows(ctx, q, d[t], ``); err != nil {
			return err
		}
	}
	return insertRows(ctx, q, d["backup_picture_names"], ``)
}

// writeHealth: the health record was the replaced database's, so the restored one starts with none — never
// fully checked, not known to be damaged (review 1, ruling 2; review 2, R2-1: the full check
// too). Damage on record is kept as history in a notice. The restored database
// is checked at the start (phase 3.6).
func writeHealth(ctx context.Context, q querier, d groupData, now int64) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM db_health`); err != nil {
		return fmt.Errorf("emptying db_health: %w", err)
	}
	td := d["db_health"]
	if len(td.rows) == 0 {
		return nil
	}
	v := map[string]any{}
	for i, c := range td.cols {
		v[c] = td.rows[0][i]
	}
	if v["damaged_at"] == nil {
		return nil
	}
	at, _ := v["damaged_at"].(int64)
	by, _ := v["damaged_found_by"].(string)
	detail, _ := v["damage_detail"].(string)
	return raiseNotice(ctx, q, NewNotice{Kind: "damaged-before-restore", Subject: by, At: now, AboutAt: at, Detail: detail})
}

// noticeFilter picks the live notices a restore carries: about the install, or of a kind this HOPS doesn't
// know (decision 12: never dropped); never one the restore replaces with its own (R3).
func noticeFilter() string {
	return `(kind IN (` + sqlList(installKinds()) + `) OR kind NOT IN (` + sqlList(knownKinds()) + `)) AND kind NOT IN (` +
		sqlList(restoreReplaces) + `)`
}

func readNotices(ctx context.Context, q querier) (groupData, error) {
	return readTables(map[string]string{
		"notices":         `WHERE ` + noticeFilter() + ` ORDER BY id`,
		"notice_items":    `WHERE notice_id IN (SELECT id FROM notices WHERE ` + noticeFilter() + `) ORDER BY notice_id, position`,
		"upgrade_changes": `WHERE notice_id IN (SELECT id FROM notices WHERE ` + noticeFilter() + `) ORDER BY notice_id, seq`,
		"upgrade_change_moved": `WHERE notice_id IN (SELECT id FROM notices WHERE ` + noticeFilter() +
			`) ORDER BY notice_id, seq, position`,
	}, "notices", "notice_items", "upgrade_changes", "upgrade_change_moved")(ctx, q)
}

// writeNotices: the staged file's notices about the install go; the live ones read come in, with their
// lists, live winning on the same kind and subject (controller's answer Q3, 2026-11-28). Notices about the
// data roll back with it.
func writeNotices(ctx context.Context, q querier, d groupData, _ int64) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM notices WHERE kind IN (`+sqlList(installKinds())+`)`); err != nil {
		return fmt.Errorf("clearing the backup's notices about the install: %w", err)
	}
	notices, items := d["notices"], d["notice_items"]
	col := func(td *tableData, name string) int {
		for i, c := range td.cols {
			if c == name {
				return i
			}
		}
		panic("store: no column " + name + " in " + td.table) // the Go schema's own columns: a fault in this file
	}
	nID, nKind, nSubject := col(notices, "id"), col(notices, "kind"), col(notices, "subject")
	newID := map[any]int64{}
	for _, r := range notices.rows {
		if _, err := q.ExecContext(ctx, `DELETE FROM notices WHERE kind = ? AND ifnull(subject, '') = ifnull(?, '')`,
			r[nKind], r[nSubject]); err != nil {
			return fmt.Errorf("making room for notice %v: %w", r[nID], err)
		}
		var cols []string
		var vals []any
		for i, c := range notices.cols {
			if i != nID {
				cols, vals = append(cols, c), append(vals, r[i])
			}
		}
		res, err := q.ExecContext(ctx, `INSERT INTO notices (`+strings.Join(cols, ", ")+`) VALUES (`+
			strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")+`)`, vals...)
		if err != nil {
			return fmt.Errorf("copying notice %v: %w", r[nID], err)
		}
		if newID[r[nID]], err = res.LastInsertId(); err != nil {
			return fmt.Errorf("copying notice %v: %w", r[nID], err)
		}
	}
	for _, list := range []*tableData{items, d["upgrade_changes"], d["upgrade_change_moved"]} { // a line before what it moved
		iList := col(list, "notice_id")
		for _, r := range list.rows {
			id, ok := newID[r[iList]]
			if !ok {
				return fmt.Errorf("a notice's list entry for notice %v, which wasn't read", r[iList])
			}
			row := append([]any(nil), r...)
			row[iList] = id
			if err := insertRows(ctx, q, &tableData{table: list.table, cols: list.cols, rows: [][]any{row}}, ``); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkStaged refuses a staged file that is damaged, not in this HOPS's form (an older one is converted
// first, design §4.5 2a, phase 2), or without the admin row the restore wrote. It only reads.
func checkStaged(ctx context.Context, q querier) error {
	rows, err := q.QueryContext(ctx, `PRAGMA main.quick_check`)
	if err != nil {
		return restoreRefused(causeNotHOPS, "quick_check: "+err.Error())
	}
	var problems []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return restoreRefused(causeDamaged, "quick_check: "+err.Error())
		}
		if s != "ok" {
			problems = append(problems, s)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return restoreRefused(causeDamaged, "quick_check: "+err.Error())
	}
	if len(problems) > 0 {
		return restoreRefused(causeDamaged,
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
			return restoreRefused(causeUnreadable, err.Error())
		}
		if n == 0 {
			missing = append(missing, t.Name)
		}
	}
	if len(missing) > 0 {
		return restoreRefused(causeWrongForm, "tables missing: "+strings.Join(missing, ", "))
	}
	// Exactly HOPS's own shape, nothing more (pen test F1): checked when it was staged, and again here.
	if err := checkOwnShape(ctx, q, FormNew); err != nil {
		var nu *NotUsableBackup
		var f *Failure
		switch {
		case errors.As(err, &nu) && nu.Err != nil:
			return restoreRefused(causeWrongForm, nu.Err.Error())
		case errors.As(err, &f):
			return f
		}
		return restoreRefused(causeUnreadable, err.Error())
	}
	var admins int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM main.admin`).Scan(&admins); err != nil {
		return restoreRefused(causeUnreadable, err.Error())
	}
	if admins != 1 {
		return restoreRefused(causeNoAdmin, fmt.Sprintf("%d admin rows", admins))
	}
	return nil
}

// makeMissingPlain looks for each picture the restored data needs. One whose file isn't there (the backup came
// without it, or it was lost from the data folder) becomes the plain one (owner "a", 2026-12-08: "those pictures become
// the plain icon/background, and HOPS lists which tiles/dashboards were affected"): every use of the icon or background
// that showed it is cleared (an icon back to the plain icon, a background to what's behind), the icon or background
// goes, and both are said as the upgrade says them (fix round 30, R29-1 and R29-2; tenet 12): the icon or background
// removed from Settings, used or not, and each place now plain, as changes of the restore's report's listing (its
// place, worded by WordsFor), answered here. One that can't be looked for is a line too, left as it is (couldn't check
// is never missing).
func makeMissingPlain(ctx context.Context, q querier, dir string, res *CarryResult) ([]Change, []NoticeItem, error) {
	// An earlier notice of missing pictures, or of a start as new, was about other data (R3).
	if _, err := q.ExecContext(ctx, `DELETE FROM notices WHERE kind IN (`+sqlList(restoreReplaces)+`)`); err != nil {
		return nil, nil, failure(carryFailed, "clearing the notices about the data the restore replaces", err)
	}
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
		return nil, nil, failure(carryFailed, "reading which pictures the restored data needs", err)
	}
	type entry struct {
		list pictureList
		id   int64
		name string
		cat  sql.NullInt64
	}
	users := map[string][]entry{}
	for _, l := range []pictureList{iconList, backgroundList} {
		if err := eachRow(ctx, q, `SELECT id, picture_sha256, coalesce(name, builtin_key, ''), category_id FROM main.`+l.table+
			` WHERE picture_sha256 IS NOT NULL ORDER BY coalesce(name, builtin_key, ''), id`, func(s scanner) error {
			e := entry{list: l}
			var sha string
			if err := s.Scan(&e.id, &sha, &e.name, &e.cat); err != nil {
				return err
			}
			users[sha] = append(users[sha], e)
			return nil
		}); err != nil {
			return nil, nil, failure(carryFailed, "reading which icons and backgrounds use each picture", err)
		}
	}
	// Where each icon and background is used, read before any is cleared (the screens' own place queries).
	places := map[string]map[int64][]UsePlace{}
	for _, l := range []pictureList{iconList, backgroundList} {
		ps, err := placesOf(ctx, q, l.table)
		if err != nil {
			return nil, nil, failure(carryFailed, "finding where a picture missing from the restore was used", err)
		}
		places[l.table] = ps
	}
	kinds := map[string]string{}
	if err := eachRow(ctx, q, `SELECT id, kind FROM main.items`, func(s scanner) error {
		var id, kind string
		if err := s.Scan(&id, &kind); err != nil {
			return err
		}
		kinds[id] = kind
		return nil
	}); err != nil {
		return nil, nil, failure(carryFailed, "reading the restored tiles and folders", err)
	}
	var changes []Change
	var items []NoticeItem
	var slideshows []int // changes about a slideshow's picture: whether the slideshow is left empty is known at the end
	for _, p := range pics {
		name := fileName(p.sha, p.media)
		_, err := os.Stat(filepath.Join(dir, name))
		switch {
		case err == nil:
			continue
		case !errors.Is(err, os.ErrNotExist):
			res.UncheckedPictures = append(res.UncheckedPictures, LostFact{name, err.Error()})
			for _, e := range users[p.sha] {
				kind := ItemIconUnchecked
				if e.list.table == "backgrounds" {
					kind = ItemBackgroundUnchecked
				}
				items = append(items, NoticeItem{Subject: e.name, Kind: kind, Detail: name + ": " + err.Error()})
			}
			continue
		}
		res.MissingPictures = append(res.MissingPictures, name)
		for _, e := range users[p.sha] {
			refs, err := referencesTo(e.list.table + "(id)")
			if err != nil {
				return nil, nil, failure(carryFailed, "reading what points at "+e.list.table, err)
			}
			for _, r := range refs {
				clear, ok := clearers[r.table+"."+r.column]
				if !ok {
					return nil, nil, failure(carryFailed, "making a missing picture plain", fmt.Errorf("no way to clear %s.%s", r.table, r.column))
				}
				if err := clear(ctx, q, e.id); err != nil {
					return nil, nil, failure(carryFailed, "making a missing picture plain in "+r.table, err)
				}
			}
			if _, err := q.ExecContext(ctx, `DELETE FROM `+e.list.table+` WHERE id = ?`, e.id); err != nil {
				return nil, nil, failure(carryFailed, "removing an icon or background whose picture is missing", err)
			}
			if e.cat.Valid {
				// Only a built-in category's unchanged record goes (it still shows, as HOPS's own); one of yours stays.
				if err := sweepThin(ctx, q, e.list.categories, e.cat.Int64); err != nil {
					return nil, nil, failure(carryFailed, "removing a category nothing uses", err)
				}
			}
			removed := Change{Kind: ChangeListPictureMissing, Field: e.list.table, Old: e.name, Cause: name}
			if len(places[e.list.table][e.id]) == 0 {
				removed.ShowsNow = reasonNothingUsed // nothing used it: nothing to do (review r30, R30-5)
			}
			changes = append(changes, removed)
			for _, u := range places[e.list.table][e.id] {
				c := madePlain(u, e.list.table == "backgrounds", kinds)
				c.Cause = name
				if c.Kind == ChangePictureMissing {
					c.New = e.name // which of yours it used (review r30, R30-6)
				}
				if c.Field == "images" {
					slideshows = append(slideshows, len(changes))
				}
				changes = append(changes, c)
			}
		}
		refs, err := referencesTo("picture_files(sha256)")
		if err != nil {
			return nil, nil, failure(carryFailed, "reading what points at a picture", err)
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM picture_files WHERE sha256 = ?1 AND `+unusedWhere(refs), p.sha); err != nil {
			return nil, nil, failure(carryFailed, "removing a missing picture nothing needs", err)
		}
	}
	// A slideshow left with none of its pictures went (clearSlides): what's behind shows, as the upgrade says it.
	for _, i := range slideshows {
		col := map[string]string{PlaceDashboard: "dashboard_id", PlaceTab: "tab_id"}[changes[i].Place.Kind]
		if col == "" {
			col = "folder_id"
		}
		var n int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM background_choices WHERE `+col+` = ? AND kind = 'slideshow'`,
			changes[i].ID).Scan(&n); err != nil {
			return nil, nil, failure(carryFailed, "reading what a slideshow has left", err)
		}
		if n == 0 {
			changes[i].ShowsNow = reasonSlideshowEmpty
		}
	}
	return changes, items, nil
}

// madePlain is a use of an icon or background whose picture is missing as the upgrade's line for it: a place on a
// dashboard (its icon, its background, a picture of its slideshow) as the conversion's ChangePictureMissing, a
// category, a detector or a scan's result as ChangePictureUseLost. kinds: each item's kind (a tile, a note, a remote
// script tile, a folder).
func madePlain(u UsePlace, background bool, kinds map[string]string) Change {
	var p Place
	switch u.Kind {
	case UseIconCategory:
		return Change{Kind: ChangePictureUseLost, Field: IconCategories, Old: u.Name}
	case UseBackgroundCategory:
		return Change{Kind: ChangePictureUseLost, Field: BackgroundCategories, Old: u.Name}
	case UseDetectorCategory:
		return Change{Kind: ChangePictureUseLost, Field: DiscoveryCategories, Old: u.Name}
	case UseDetector:
		return Change{Kind: ChangePictureUseLost, Field: "detectors", Old: u.Name}
	case UseScanResult:
		return Change{Kind: ChangePictureUseLost, Field: "scan_results", Old: u.Name}
	case UseDashboard:
		p = Place{Kind: PlaceDashboard, Dashboard: u.Dashboard}
	case UseTab:
		p = Place{Kind: PlaceTab, Dashboard: u.Dashboard, Tab: u.Name}
	default:
		p = Place{Kind: kinds[u.ID], Name: u.Name, Dashboard: u.Dashboard, Tab: u.Tab}
		if p.Kind == "" {
			p.Kind = KindLink
		}
		if len(u.Folders) > 0 {
			p.Folder = u.Folders[len(u.Folders)-1]
		}
	}
	c := Change{Kind: ChangePictureMissing, Place: p, ID: u.ID, Field: "iconUrl", ShowsNow: reasonGenericIcon}
	switch {
	case background && u.Slideshow:
		c.Place.Part, c.Field, c.ShowsNow = PartBackground, "images", reasonSlideGone
	case background:
		c.Place.Part, c.Field, c.ShowsNow = PartBackground, "value", reasonBehind
	}
	return c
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
		return restoreRefused(causeBrokenLinks,
			"foreign_key_check: "+strings.Join(bad, "; "))
	}
	return nil
}

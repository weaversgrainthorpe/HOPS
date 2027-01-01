package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// One report after an upgrade or a restore (round 29; owner, 2026-12-08, "One report, not many banners": "if
// upgrading all upgrade issues are reported on one post upgrade and written to a file. similar with imports - too
// much information means none will be looked at!").
//
// A report is a notice: the upgrade's listing (upgradeNoticeKind, one per release upgraded to) or a restore's
// (RestoreReportKind, one, replaced by the next restore). Its lines are the listing's facts (upgrade_changes) and
// the facts its event raised that were notices of their own before round 29, now items of its list (notice_items),
// each worded by its kind when shown: the dashboards the upgrade added, the pictures it couldn't keep, the pictures a
// restore made plain and where, what a restore couldn't carry, the damage the database before a restore had. Each
// line is in one of two groups, To look at and Nothing to do (reportItemLookAt; the listing's own: Change.LookAt).
// Notices not caused by the event stay notices of their own (the time zone reminder, a database problem found later).
//
// The same report is written to a file in the data folder's reports folder when the start that made it is done
// (api's writeReports), named by the shared download namer; the name is kept with the report (ItemReportFile).

// RestoreReportKind is a restore's one report (about the data: it is raised inside the restored data, so it rolls
// back with it; the next restore's carry replaces it).
const RestoreReportKind = "restore-report"

// ReportsFolder is the data folder's folder of report files (a folder HOPS knows: never listed as unknown).
const ReportsFolder = "reports"

// ItemReportFile is a report's file name (Subject), kept with the report; never a line.
const ItemReportFile = "report-file"

// ItemUpgradedFrom is the release the data came from (Subject: "3.0", "3.1", or HOPS 2's "2"), kept once with the report
// of the upgrade or the restore that converted it; never a line. Every line that names it reads it from here (review
// L1: a fact of the upgrade, one place).
const ItemUpgradedFrom = "upgraded-from"

// ItemPicturesRemoved: the upgrade or the restore removed pictures (its "Some pictures couldn't be kept" notice gave way
// to the report's own lines, R29-10), kept once with the report so it links to Settings › Database › Removed pictures
// and the admin is told at sign-in (Task 195); never a line.
const ItemPicturesRemoved = "pictures-removed-fact"

// reportFolded are the notice kinds an upgrade or a restore raised on their own before round 29: in a report they are
// items of its list (foldIntoReport), worded by their own kind's words with no moment (the report names it).
var reportFolded = []string{"restore-facts-lost", "damaged-before-restore", "restore-backgrounds-kept", "pictures-removed",
	"upgrade-not-recorded", "upgrade-tidy-not-recorded"}

// reportItemLookAt: which of a report's item kinds the reader may want to look at (R29's two classes); the rest need
// nothing from them.
var reportItemLookAt = map[string]bool{
	"restore-facts-lost": true, "pictures-removed": true, "upgrade-not-recorded": true, "upgrade-tidy-not-recorded": true,
	ItemIconUnchecked: true, ItemBackgroundUnchecked: true, ItemComputerDropped: true, ItemComputerAgain: true,
	ItemComputerBack: true, ItemComputersUnread: true,
}

func init() {
	for _, k := range checkItemKinds() { // the check at start's lines (report_check.go)
		reportItemLookAt[k] = true
	}
}

// isReport: kind is a report's.
func isReport(kind string) bool { return kind == upgradeNoticeKind || kind == RestoreReportKind }

// ReportWords is a report's one line (the brief's example: "HOPS upgraded your data to 3.2.0 (7 Dec 2026, 17:53): 3
// things to look at."): what happened, when (the moment's mark, MomentMark), and how many lines are to look at, or
// that there is nothing to do (never an empty count). A restore names the backup that came back by when it was made
// (backupWhen, BackupMomentMark, as Settings › Backups names it) and, for one made before a change, that change, as the
// list labels it (subject: "Before saving "My Lab""; Task 5.A8c, U3), then when it did: "HOPS restored the backup from
// 22 Dec 2026, 03:46:33 (Before saving "My Lab") on 22 Dec 2026, 03:47: nothing for you to do". A backup whose time
// isn't known: "HOPS restored a backup (22 Dec 2026, 03:47): …", as before.
func ReportWords(kind, subject, when, backupWhen string, lookAt int) string {
	w := "HOPS restored a backup" + inBrackets(when)
	if kind == RestoreReportKind && backupWhen != "" {
		w = "HOPS restored the backup from " + backupWhen + inBrackets(prefixed("Before ", subject)) + prefixed(" on ", when)
	}
	if kind == upgradeNoticeKind {
		w = "HOPS upgraded your data" + prefixed(" to ", subject) + inBrackets(when)
	}
	if lookAt == 0 {
		return w + ": nothing for you to do"
	}
	return w + ": " + countOf(lookAt, "thing") + " to look at"
}

// reportItemWords words a report's items: its own facts, and each folded notice by its kind's words.
func reportItemWords() map[string]func(NoticeItem) string {
	out := map[string]func(NoticeItem) string{
		ItemIconUnchecked:       uncheckedPictureWords("icon"),
		ItemBackgroundUnchecked: uncheckedPictureWords("background"),
		ItemComputerDropped:     computerDroppedWords,
		ItemComputerAgain:       computerAgainWords,
		ItemComputerBack:        computerBackWords,
		ItemComputersUnread:     computersUnreadWords,
	}
	for k, w := range checkItemWords() {
		out[k] = w
	}
	for k := range sampleItemKinds { // one alone; two are one line (readyReport)
		out[k] = func(it NoticeItem) string { return sampleAddedLine([]NoticeItem{it}) }
	}
	for _, k := range reportFolded {
		out[k] = func(it NoticeItem) string {
			return noticeKinds[k].Words(ShownNotice{Kind: k, Subject: it.Subject})
		}
	}
	return out
}

// raiseOrReport, inside q: items as lines of the newest report, or, with none (dismissed), notice n of their own.
func raiseOrReport(ctx context.Context, q querier, items []NoticeItem, n NewNotice) error {
	id, err := latestReport(ctx, q)
	if err != nil {
		return err
	}
	if id == 0 {
		return raiseNotice(ctx, q, n)
	}
	return appendReportItems(ctx, q, id, items)
}

// readyReport is a report as ListNotices shows it: each item's group, the file's name apart (never a line), and its
// words from how many lines are to look at.
func readyReport(n *ShownNotice) {
	items := n.Items[:0:0]
	for _, it := range n.Items {
		if it.Kind == ItemReportFile {
			n.ReportFile = it.Subject
			continue
		}
		if it.Kind == ItemUpgradedFrom {
			continue // its lines name it (readChanges)
		}
		if it.Kind == ItemPicturesRemoved || it.Kind == "pictures-removed" {
			n.PicturesRemoved = true
		}
		if it.Kind == ItemPicturesRemoved {
			continue
		}
		if it.Kind != "" { // a listing line (no kind) carries its own LookAt
			it.LookAt = reportItemLookAt[it.Kind]
			if it.LookAt {
				n.LookAt++
			}
		}
		items = append(items, it)
	}
	n.Items = sampleLinesAsOne(items)
	n.Report = true
}

const reportFailed = "couldn't record the report of the upgrade or the restore. Restart HOPS from Settings › Global settings; " +
	"if it keeps happening, " + plainerr.DataFolderCheck

// appendReportItems adds items to the end of report id's list.
func appendReportItems(ctx context.Context, q querier, id int64, items []NoticeItem) error {
	var next int
	if err := q.QueryRowContext(ctx, `SELECT coalesce(max(position) + 1, 0) FROM notice_items WHERE notice_id = ?`, id).
		Scan(&next); err != nil {
		return failure(reportFailed, "reading the report's list", err)
	}
	words := reportItemWords()
	for i, it := range items {
		if it.Kind != ItemReportFile && it.Kind != ItemUpgradedFrom && it.Kind != ItemPicturesRemoved && words[it.Kind] == nil {
			return failure(reportFailed, "adding to the report", fmt.Errorf("its fact %q is not one HOPS words", it.Kind))
		}
		if _, err := q.ExecContext(ctx, `INSERT INTO notice_items (notice_id, position, subject, kind, detail) VALUES (?, ?, ?, ?, ?)`,
			id, next+i, it.Subject, it.Kind, nullText(it.Detail)); err != nil {
			return failure(reportFailed, "adding to the report", err)
		}
	}
	return nil
}

// foldIntoReport makes every notice of the folded kinds (reportFolded) that its event raised (raisedBy, an SQL condition
// on the notice, with args) an item of report id's list, and deletes it: the event that raised it says it in its
// report. A notice the event didn't raise stays a notice of its own (fix round 30, R29-6).
func foldIntoReport(ctx context.Context, q querier, id int64, raisedBy string, args ...any) error {
	var items []NoticeItem
	var ids []int64
	err := eachRow(ctx, q, `SELECT id, kind, coalesce(subject, ''), coalesce(detail, '') FROM notices WHERE kind IN (`+
		sqlList(reportFolded)+`) AND (`+raisedBy+`) ORDER BY raised_at, id`, func(s scanner) error {
		var nid int64
		var it NoticeItem
		if err := s.Scan(&nid, &it.Kind, &it.Subject, &it.Detail); err != nil {
			return err
		}
		ids, items = append(ids, nid), append(items, it)
		return nil
	}, args...)
	if err != nil {
		return failure(reportFailed, "reading the notices to put in the report", err)
	}
	if err := appendReportItems(ctx, q, id, items); err != nil {
		return err
	}
	for _, nid := range ids {
		if _, err := q.ExecContext(ctx, `DELETE FROM notices WHERE id = ?`, nid); err != nil {
			return failure(reportFailed, "putting a notice in the report", err)
		}
	}
	return nil
}

// latestReport is the newest report's id, an upgrade's or a restore's (0: none).
func latestReport(ctx context.Context, q querier) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM notices WHERE kind IN (?, ?) ORDER BY raised_at DESC, id DESC LIMIT 1`,
		upgradeNoticeKind, RestoreReportKind).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, failure(reportFailed, "reading the upgrade's report", err)
	}
	return id, nil
}

// RaiseIntoReport says n, raised by this start's upgrade after its conversion, as a line of its report; when there is
// no report (it was dismissed), as a notice of its own.
func RaiseIntoReport(ctx context.Context, db *sql.DB, n NewNotice) error {
	return inTxAs(ctx, db, noticeFailed, func(q querier) error {
		return raiseOrReport(ctx, q, []NoticeItem{{Kind: n.Kind, Subject: n.Subject}}, n)
	})
}

// SetReportFile keeps the name of report id's file with it (written, or tried: the page looks for the file).
func SetReportFile(ctx context.Context, db *sql.DB, id int64, name string) error {
	return inTxAs(ctx, db, reportFailed, func(q querier) error {
		return setReportFact(ctx, q, id, ItemReportFile, name)
	})
}

// setReportFact keeps report id's one fact of kind (ItemReportFile, ItemUpgradedFrom) as subject, replacing any it had.
func setReportFact(ctx context.Context, q querier, id int64, kind, subject string) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM notice_items WHERE notice_id = ? AND kind = ?`, id, kind); err != nil {
		return failure(reportFailed, "keeping a fact of the report", err)
	}
	return appendReportItems(ctx, q, id, []NoticeItem{{Kind: kind, Subject: subject}})
}

// writeRestoreReport, the carry's last step before its keys: this restore's one report, and only this restore's
// (controller, 2026-12-08, R29-13). The backup's own report of an earlier restore goes (it was about that restore), and
// so does an upgrade's report the backup holds (the admin saw it at that upgrade); this restore's conversion's listing,
// if it converted the backup, is its report's listing; the lines an earlier carry of this staged file added to the
// listing (the pictures it made plain: the data already shows them) stay; the notices this carry raised are folded in,
// and no other (R29-6); then made, the icons and backgrounds it removed and the places it made plain now, as lines of
// the listing in the upgrade's words (R29-1, R29-2), and items, the pictures it couldn't look for and the paired
// computers that changed (Task 9.64). A converted
// backup's "Some pictures couldn't be kept" goes: the conversion's own lines name each picture and place (R29-10).
// Raised at the restore's mark, so a second carry finds the same report.
func writeRestoreReport(ctx context.Context, q querier, made []Change, items []NoticeItem, backupAt int64) error {
	at, _, err := DoneOnce(ctx, q, onceRestoreNotYetLogged)
	if err != nil {
		return err
	}
	convertedAt, converted, err := DoneOnce(ctx, q, onceRestoreNotYetLoggedConverted)
	if err != nil {
		return err
	}
	keep := `raised_at >= ?`
	args := []any{RestoreReportKind, at}
	if converted {
		keep += ` OR raised_at = ?`
		args = append(args, convertedAt)
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM notices WHERE kind = ? AND NOT (`+keep+`)`, args...); err != nil {
		return failure(carryFailed, "replacing an earlier restore's report", err)
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM notices WHERE kind = ?`, upgradeNoticeKind); err != nil {
		return failure(carryFailed, "removing the backup's upgrade report", err)
	}
	removed := false
	if converted {
		r, err := q.ExecContext(ctx, `DELETE FROM notices WHERE kind = 'pictures-removed' AND subject = 'restore' AND raised_at = ?`,
			convertedAt)
		if err != nil {
			return failure(carryFailed, "replacing the conversion's removed-pictures notice", err)
		}
		if removed, err = deletedAny(r); err != nil {
			return failure(carryFailed, "replacing the conversion's removed-pictures notice", err)
		}
	}
	var id int64
	err = q.QueryRowContext(ctx, `SELECT id FROM notices WHERE kind = ? ORDER BY id LIMIT 1`, RestoreReportKind).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		r, err := q.ExecContext(ctx, `INSERT INTO notices (kind, subject, raised_at, count) VALUES (?, NULL, ?, 1)`, RestoreReportKind, at)
		if err != nil {
			return failure(carryFailed, "making the restore's report", err)
		}
		if id, err = r.LastInsertId(); err != nil {
			return failure(carryFailed, "making the restore's report", err)
		}
	case err != nil:
		return failure(carryFailed, "reading the restore's report", err)
	default:
		if _, err := q.ExecContext(ctx, `UPDATE notices SET raised_at = ? WHERE id = ?`, at, id); err != nil {
			return failure(carryFailed, "dating the restore's report", err)
		}
		// The listing stays (the conversion's, and what an earlier carry made plain), and so does the release its data
		// came from, which its lines name (review L1), and that its conversion removed pictures (its notice went at the
		// first carry); the rest is raised again.
		if _, err := q.ExecContext(ctx, `DELETE FROM notice_items WHERE notice_id = ? AND kind NOT IN (?, ?)`, id, ItemUpgradedFrom,
			ItemPicturesRemoved); err != nil {
			return failure(carryFailed, "replacing the restore's report", err)
		}
	}
	var seq int
	if err := q.QueryRowContext(ctx, `SELECT coalesce(max(seq) + 1, 0) FROM upgrade_changes WHERE notice_id = ?`, id).Scan(&seq); err != nil {
		return failure(carryFailed, "reading the restore's report", err)
	}
	if err := writeChanges(ctx, q, id, seq, made); err != nil {
		return err
	}
	if err := appendReportItems(ctx, q, id, items); err != nil {
		return err
	}
	if removed {
		if err := setReportFact(ctx, q, id, ItemPicturesRemoved, ""); err != nil {
			return err
		}
	}
	if err := nameRestoredBackup(ctx, q, id, backupAt); err != nil {
		return err
	}
	return foldIntoReport(ctx, q, id, `raised_at >= ?`, at)
}

// nameRestoredBackup gives restore report id the backup that came back (Task 5.A8c, U3): when it was made (about_at;
// 0, not known: none) and, for one made before a change, the change its row on Settings › Backups names (subject). The
// list is the restored data's, carried from the live one, so the row is there; with no row, or two made at that
// moment, only the time is said.
func nameRestoredBackup(ctx context.Context, q querier, id, backupAt int64) error {
	label := ""
	if backupAt != 0 {
		rows, err := q.QueryContext(ctx, `SELECT ifnull(before_change, '') FROM backups
WHERE made_at = ? AND made_at_unknown = 0 AND reason = 'before-save'`, backupAt)
		if err != nil {
			return failure(carryFailed, "reading which backup the restore brought back", err)
		}
		n := 0
		for rows.Next() {
			n++
			if err := rows.Scan(&label); err != nil {
				_ = rows.Close()
				return failure(carryFailed, "reading which backup the restore brought back", err)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return failure(carryFailed, "reading which backup the restore brought back", err)
		}
		_ = rows.Close()
		if n != 1 {
			label = ""
		}
	}
	if _, err := q.ExecContext(ctx, `UPDATE notices SET about_at = ?, subject = ? WHERE id = ?`, nullMoment(backupAt), nullText(label),
		id); err != nil {
		return failure(carryFailed, "naming the backup in the restore's report", err)
	}
	return nil
}

// deletedAny: the delete r removed a row.
func deletedAny(r sql.Result) (bool, error) {
	n, err := r.RowsAffected()
	return n > 0, err
}

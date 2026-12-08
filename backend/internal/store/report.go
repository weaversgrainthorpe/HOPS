package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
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
// Notices not caused by the event stay notices of their own (the time zone reminder, a database problem found later,
// the look-only preview's line).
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

// The facts a restore's report holds about pictures it made plain (Subject: the place, in words made from the names
// at the restore, as removed pictures' places are) or couldn't look for (Subject: the icon's or background's name).
const (
	ItemIconMadePlain       = "icon-made-plain"
	ItemBackgroundMadePlain = "background-made-plain"
	ItemIconDropped         = "icon-dropped"       // an icon of yours nothing used (Subject: its name)
	ItemBackgroundDropped   = "background-dropped" // a background of yours nothing used (Subject: its name)
)

// reportFolded are the notice kinds an upgrade or a restore raised on their own before round 29: in a report they are
// items of its list (foldIntoReport), worded by their own kind's words with no moment (the report names it).
var reportFolded = []string{"restore-facts-lost", "damaged-before-restore", "restore-backgrounds-kept", "pictures-removed",
	"upgrade-not-recorded", "upgrade-tidy-not-recorded"}

// reportItemLookAt: which of a report's item kinds the reader may want to look at (R29's two classes); the rest need
// nothing from them.
var reportItemLookAt = map[string]bool{
	"restore-facts-lost": true, "pictures-removed": true, "upgrade-not-recorded": true, "upgrade-tidy-not-recorded": true,
	ItemIconMadePlain: true, ItemBackgroundMadePlain: true, ItemIconUnchecked: true, ItemBackgroundUnchecked: true,
}

// isReport: kind is a report's.
func isReport(kind string) bool { return kind == upgradeNoticeKind || kind == RestoreReportKind }

// ReportWords is a report's one line (the brief's example: "HOPS upgraded your data to 3.2.0 (7 Dec 2026, 17:53): 3
// things to look at."): what happened, when (the moment's mark, MomentMark), and how many lines are to look at, or
// that there is nothing to do (never an empty count).
func ReportWords(kind, subject, when string, lookAt int) string {
	w := "HOPS restored a backup" + inBrackets(when)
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
		ItemIconMadePlain: func(it NoticeItem) string {
			return capitalised(it.Subject) + " now shows the plain icon: its icon's picture wasn't in the backup or in HOPS's " +
				"data folder. To choose another, edit it and pick an icon"
		},
		ItemBackgroundMadePlain: func(it NoticeItem) string {
			return capitalised(it.Subject) + " now shows the plain background (what's behind it): its picture wasn't in the " +
				"backup or in HOPS's data folder. To choose another, edit it and pick a background"
		},
		ItemIconDropped: func(it NoticeItem) string {
			return "Settings › Icons: your icon " + quoted(nameOr(it.Subject)) + " was removed, because its picture wasn't in the " +
				"backup or in HOPS's data folder. Nothing used it. Nothing to do"
		},
		ItemBackgroundDropped: func(it NoticeItem) string {
			return "Settings › Backgrounds: your background " + quoted(nameOr(it.Subject)) + " was removed, because its picture " +
				"wasn't in the backup or in HOPS's data folder. Nothing used it. Nothing to do"
		},
		ItemIconUnchecked:       uncheckedPictureWords("icon"),
		ItemBackgroundUnchecked: uncheckedPictureWords("background"),
		itemSampleDashboard: func(it NoticeItem) string {
			return "Dashboards: HOPS added the dashboard " + quoted(it.Subject) + ", which shows what's new in HOPS 3.2. To change " +
				"or delete it: Settings › Dashboards. Nothing else to do"
		},
		itemSampleRenamed: func(it NoticeItem) string {
			return "Dashboards: HOPS added the dashboard " + quoted(it.Subject) + ", which shows what's new in HOPS 3.2. It has " +
				"\"3.2\" in its name because you already had a dashboard with its name or address. To change or delete it: " +
				"Settings › Dashboards. Nothing else to do"
		},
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
		if it.Kind != "" { // a listing line (no kind) carries its own LookAt
			it.LookAt = reportItemLookAt[it.Kind]
			if it.LookAt {
				n.LookAt++
			}
		}
		items = append(items, it)
	}
	n.Items = items
	n.Report = true
}

const reportFailed = "couldn't record the report of the upgrade or the restore. Restart HOPS from Settings › Global settings; " +
	"if it keeps happening, check the disk HOPS keeps its data on has room"

// appendReportItems adds items to the end of report id's list.
func appendReportItems(ctx context.Context, q querier, id int64, items []NoticeItem) error {
	var next int
	if err := q.QueryRowContext(ctx, `SELECT coalesce(max(position) + 1, 0) FROM notice_items WHERE notice_id = ?`, id).
		Scan(&next); err != nil {
		return failure(reportFailed, "reading the report's list", err)
	}
	words := reportItemWords()
	for i, it := range items {
		if it.Kind != ItemReportFile && words[it.Kind] == nil {
			return failure(reportFailed, "adding to the report", fmt.Errorf("its fact %q is not one HOPS words", it.Kind))
		}
		if _, err := q.ExecContext(ctx, `INSERT INTO notice_items (notice_id, position, subject, kind, detail) VALUES (?, ?, ?, ?, ?)`,
			id, next+i, it.Subject, it.Kind, nullText(it.Detail)); err != nil {
			return failure(reportFailed, "adding to the report", err)
		}
	}
	return nil
}

// foldIntoReport makes every notice of the folded kinds (reportFolded) an item of report id's list, and deletes it:
// the event that raised it says it in its report.
func foldIntoReport(ctx context.Context, q querier, id int64) error {
	var items []NoticeItem
	var ids []int64
	err := eachRow(ctx, q, `SELECT id, kind, coalesce(subject, ''), coalesce(detail, '') FROM notices WHERE kind IN (`+
		sqlList(reportFolded)+`) ORDER BY raised_at, id`, func(s scanner) error {
		var nid int64
		var it NoticeItem
		if err := s.Scan(&nid, &it.Kind, &it.Subject, &it.Detail); err != nil {
			return err
		}
		ids, items = append(ids, nid), append(items, it)
		return nil
	})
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
		if _, err := q.ExecContext(ctx, `DELETE FROM notice_items WHERE notice_id = ? AND kind = ?`, id, ItemReportFile); err != nil {
			return failure(reportFailed, "keeping the report's file name", err)
		}
		return appendReportItems(ctx, q, id, []NoticeItem{{Kind: ItemReportFile, Subject: name}})
	})
}

// writeRestoreReport, the carry's last step before its keys: this restore's one report. The backup's own report of
// an earlier restore goes (it was about that restore); this restore's conversion's listing, if it converted the
// backup, is its report's listing; the items an earlier carry of this staged file recorded (the pictures it made
// plain: the data already shows them) stay; the notices this carry raised are folded in; then made, the pictures it
// made plain now. Raised at the restore's mark, so a second carry finds the same report.
func writeRestoreReport(ctx context.Context, q querier, made []NoticeItem) error {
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
		// Only what the data still shows stays from an earlier carry: the rest is raised again by this one.
		if _, err := q.ExecContext(ctx, `DELETE FROM notice_items WHERE notice_id = ? AND kind NOT IN (?, ?, ?, ?)`, id,
			ItemIconMadePlain, ItemBackgroundMadePlain, ItemIconDropped, ItemBackgroundDropped); err != nil {
			return failure(carryFailed, "replacing the restore's report", err)
		}
	}
	if err := appendReportItems(ctx, q, id, made); err != nil {
		return err
	}
	return foldIntoReport(ctx, q, id)
}

// usePlace is a use in words, as a report's line names it: `the tile "Plex" in the "Media" tab on the dashboard
// "Home"`.
func usePlace(u Use) string { return strings.TrimSpace(u.String()) }

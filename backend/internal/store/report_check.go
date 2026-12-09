package store

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// What the check at the start that upgraded the data or applied a restore found is a line of that start's report
// (R29-4: never a notice of its own beside it, never a report that says "nothing for you to do" while the check
// found something). At other times the check's own notices say it (api).

// The report's lines of the check at start (each one to look at).
const (
	ItemCheckProblems  = "check-problems"  // Subject: how many problems, in digits
	ItemCheckDamaged   = "check-damaged"   // the database file is damaged
	ItemCheckUnchecked = "check-unchecked" // Subject: what couldn't be checked, each with why ("; " between)
)

// checkItemWords are the words of the check's lines.
var checkItemWords = map[string]func(NoticeItem) string{
	ItemCheckProblems: func(it NoticeItem) string {
		n, err := strconv.Atoi(it.Subject)
		if err != nil || n < 1 {
			return "Your saved data: HOPS checked it when it started and found problems. HOPS changed nothing and keeps " +
				"making backups. To see them and what to do: Settings › Database"
		}
		them := "the problems"
		if n == 1 {
			them = "the problem"
		}
		return "Your saved data: HOPS checked it when it started and found " + counted.Words(n, "problem", "problems") +
			". HOPS changed nothing and keeps making backups. To see " + them + " and what to do: Settings › Database"
	},
	ItemCheckDamaged: func(NoticeItem) string {
		return "Your database: HOPS checked it when it started and found it damaged. Until that is put right HOPS makes " +
			"no new backups and deletes no old ones; the red notice at the top of the page says how to put it right"
	},
	ItemCheckUnchecked: func(it NoticeItem) string {
		return "Your database: HOPS couldn't check it when it started (" + it.Subject + "), so it doesn't know whether it " +
			"is sound. To check it now: Settings › Database, click Check database"
	},
}

// StartCheckItems are the report's lines for res, the check at start (none: it found nothing and checked it all).
func StartCheckItems(res database.CheckResult) []NoticeItem {
	if res.Physical == database.PhysicalDamaged {
		return []NoticeItem{{Kind: ItemCheckDamaged, Subject: "damaged"}}
	}
	var items []NoticeItem
	others := 0
	for _, f := range res.Findings {
		if f.Kind != database.FindingDamaged {
			others++
		}
	}
	if res.Count > len(res.Findings) {
		others += res.Count - len(res.Findings)
	}
	if others > 0 {
		items = append(items, NoticeItem{Kind: ItemCheckProblems, Subject: strconv.Itoa(others)})
	}
	if len(res.Unchecked) > 0 {
		subject := ""
		for i, u := range res.Unchecked {
			if i > 0 {
				subject += "; "
			}
			subject += u
		}
		items = append(items, NoticeItem{Kind: ItemCheckUnchecked, Subject: subject})
	}
	return items
}

// ReportStartCheck adds items, what the check at start found, to this start's report, for a start that made one (the
// caller knows: it upgraded the data or applied a restore): the newest report, when its file isn't written yet (api's
// writeReports writes it after this). ok false: there is no such report (the check's notices say what it found).
func ReportStartCheck(ctx context.Context, db *sql.DB, items []NoticeItem) (ok bool, err error) {
	err = inTxAs(ctx, db, reportFailed, func(q querier) error {
		id, err := latestReport(ctx, q)
		if err != nil || id == 0 {
			return err
		}
		var written int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM notice_items WHERE notice_id = ? AND kind = ?`, id,
			ItemReportFile).Scan(&written); err != nil {
			return failure(reportFailed, "reading the report's file", err)
		}
		if written > 0 {
			return nil
		}
		ok = true
		return appendReportItems(ctx, q, id, items)
	})
	if err != nil {
		return false, err
	}
	return ok, nil
}

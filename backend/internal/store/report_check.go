package store

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// What the check at the start that upgraded the data or applied a restore found is a line of that start's report
// (R29-4: never a notice of its own beside it, never a report that says "nothing for you to do" while the check
// found something). At other times the check's own notices say it (api).

// The report's lines of the check at start (each one to look at).
const (
	ItemCheckProblems = "check-problems" // Subject: how many problems, in digits
	ItemCheckDamaged  = "check-damaged"  // the database file is damaged
	// ItemCheckUnchecked starts the kinds of a part the check couldn't run: ItemCheckUnchecked + "-" + why (one of
	// checkWhys); Subject: the part (a database.CheckPart name); Detail: the raw technical words (review 3.6d D2:
	// typed facts, worded when shown, C7).
	ItemCheckUnchecked = "check-unchecked"
)

// Why a part of the check couldn't run, as the report keeps it (the check's own kinds; worded by checkWhyWords).
const (
	CheckWhyBusy       = "busy"        // HOPS's database was busy
	CheckWhyTimeout    = "timeout"     // the check ran out of time
	CheckWhyStopping   = "stopping"    // HOPS was stopping
	CheckWhyNotOpened  = "not-opened"  // the database file couldn't be opened
	CheckWhyNotAllowed = "not-allowed" // HOPS may not read its database file
	CheckWhyReadFailed = "read-failed" // a read failed (its technical side: the line's Detail, in HOPS's log)
	// CheckWhyPictureFiles: the pictures check couldn't read a picture's file or the pictures folder (not the database).
	CheckWhyPictureFiles = "picture-files"
	CheckWhyNotUpgraded  = "not-upgraded" // the upgrade at start failed, so the data isn't in this version's form
	CheckWhyNotTried     = "not-tried"    // an earlier part's failure stopped it
)

// checkWhys are the reasons a part couldn't run.
var checkWhys = []string{CheckWhyBusy, CheckWhyTimeout, CheckWhyStopping, CheckWhyNotOpened, CheckWhyNotAllowed,
	CheckWhyReadFailed, CheckWhyPictureFiles, CheckWhyNotUpgraded, CheckWhyNotTried}

// checkWhyWords is why, after "because", in the reader's words: no pointer to Settings › Logs, as the report outlives
// the log (review 3.6d D2).
func checkWhyWords(why string) string {
	switch why {
	case CheckWhyBusy:
		return "HOPS's database was busy"
	case CheckWhyTimeout:
		return "the check ran out of time, which happens when HOPS's database is busy or very large"
	case CheckWhyStopping:
		return "HOPS was stopping"
	case CheckWhyNotOpened:
		return "HOPS couldn't open its database file"
	case CheckWhyNotAllowed:
		return "HOPS isn't allowed to read its database file"
	case CheckWhyReadFailed:
		return "a read of the database failed"
	case CheckWhyPictureFiles:
		return "HOPS couldn't read the files in its pictures folder"
	case CheckWhyNotUpgraded:
		return "HOPS couldn't bring your data to this version's form"
	case CheckWhyNotTried:
		return "the database file couldn't be checked first"
	}
	return "of a reason this HOPS doesn't recognise"
}

// fileOutPart: part is one the file's soundness rests on (the file, or the tables in it): when it couldn't run,
// HOPS doesn't know whether the database is sound.
func fileOutPart(part string) bool { return part == database.PartFile || part == database.PartTables }

// uncheckedLine is the line of a part the check at start couldn't run, for why: the database file wasn't checked (so
// HOPS doesn't know whether it is sound), or the file was, and only the links or the saved data weren't; said as
// Settings › Backups says the same fact (tenet 12).
func uncheckedLine(why string) func(NoticeItem) string {
	return func(it NoticeItem) string {
		because := ", because " + checkWhyWords(why)
		const checkNow = "Settings › Database, click Check database"
		switch {
		case fileOutPart(it.Subject) || why == CheckWhyNotTried: // not tried: the file couldn't be checked first
			return "Your database: HOPS couldn't check it when it started" + because + ", so it doesn't know whether it " +
				"is sound. To check it now: " + checkNow
		case it.Subject == database.PartLinks:
			return "Your saved data: HOPS couldn't check the links between its records when it started" + because +
				". The database file itself was checked and is sound. To check them now: " + checkNow
		}
		line := "Your saved data: HOPS couldn't check it when it started" + because + ". The database file itself was " +
			"checked and is sound. To check it now: " + checkNow
		if why == CheckWhyPictureFiles { // the pictures folder is in the data folder: HOPS's one wording for it (tenet 12)
			line += "; if it can't again, check that HOPS can use its data folder (About HOPS, " + plainerr.AboutButtonWhere +
				", shows where it is)"
		}
		return line
	}
}

// checkItemWords are the words of the check's lines.
func checkItemWords() map[string]func(NoticeItem) string {
	out := map[string]func(NoticeItem) string{
		ItemCheckProblems: func(it NoticeItem) string {
			n, err := strconv.Atoi(it.Subject)
			if err != nil || n < 1 {
				return "Your saved data: HOPS checked it when it started and found problems. The check changed nothing, " +
					"and HOPS keeps making backups. To see them and what to do: Settings › Database"
			}
			them := "the problems"
			if n == 1 {
				them = "the problem"
			}
			return "Your saved data: HOPS checked it when it started and found " + counted.Words(n, "problem", "problems") +
				". The check changed nothing, and HOPS keeps making backups. To see " + them + " and what to do: Settings › Database"
		},
		// The red notice's own steps (damagedNoticeText), as the report is read in its downloaded file too, where there
		// is no red notice (review 3.6d D7): the moment is the report's (MomentMark), the start that found it.
		ItemCheckDamaged: func(NoticeItem) string {
			return "Your database: HOPS checked it when it started and found it damaged. Restore a recent backup: on " +
				"Settings › Backups, click " + database.RestoreButton + " on the row of one from before " + MomentMark +
				". Until then HOPS keeps running, makes no new backups and deletes no old ones. What the check found is " +
				"on Settings › Database"
		},
	}
	for _, why := range checkWhys {
		out[ItemCheckUnchecked+"-"+why] = uncheckedLine(why)
	}
	return out
}

// checkItemKinds are the kinds of the check's lines (every one to look at).
func checkItemKinds() []string {
	var out []string
	for k := range checkItemWords() {
		out = append(out, k)
	}
	return out
}

// StartCheckItems are the report's lines for res, the check at start (none: it found nothing and checked it all).
// A database file that wasn't checked is its one "couldn't check" line (HOPS doesn't know whether the database is
// sound, so the parts after it add nothing).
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
	for _, u := range res.UncheckedFacts {
		if fileOutPart(u.Part) {
			return append(items, NoticeItem{Kind: ItemCheckUnchecked + "-" + u.Why, Subject: u.Part, Detail: u.Detail})
		}
	}
	for _, u := range res.UncheckedFacts {
		items = append(items, NoticeItem{Kind: ItemCheckUnchecked + "-" + u.Why, Subject: u.Part, Detail: u.Detail})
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

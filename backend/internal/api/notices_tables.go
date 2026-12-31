package api

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The admin's notices. Each notice is either a row of the store's notices (raised once, with its list, worded when
// shown, gone when dismissed: Dismiss deletes the row) or worked out each time from a fact that lasts (backups and
// the database's health, settings, the status checks, syslog, the built-in sets): those are sticky and go when their
// cause does (but the one about UTC, timeZoneNotice).
//
// What an upgrade of older data changed (tiles set to Medium, HOPS 2's settings, folders made bigger, pictures from
// other sites, address keys, values clamped or left out) is said by the upgrade's own list, from the data it
// converted, never by a notice here. A restore's outcome is the store's restore notices; the database's health is the
// tables' check's (healthProblems); the start's sweep of temporary files is the backups' own fact
// (store.BackupFacts.TempsLeft).

// storedNoticePrefix starts the id of a notice that is a row of the store's notices (its number follows).
const storedNoticePrefix = "stored-"

// storedNotice is the wire notice for a stored one: its words name when it was raised (and a restore that failed,
// when its backup was made), and it carries those moments, so the page shows each in the Date and time style and a
// notice that has waited months never reads as new (review S4, B1).
func storedNotice(n store.ShownNotice) notice {
	out := notice{ID: storedNoticePrefix + strconv.FormatInt(n.ID, 10), Kind: n.Kind, Text: sentence(n.Words), Report: n.Report,
		PicturesRemoved: n.PicturesRemoved}
	if n.Link != nil {
		l := *n.Link
		out.Link = &l
	}
	if !n.Info {
		out.Level = "warning"
	}
	if n.When != "" && strings.Contains(out.Text, n.When) {
		out = withMoment(out, time.UnixMilli(n.RaisedAt))
	}
	if n.BackupWhen != "" && strings.Contains(out.Text, n.BackupWhen) {
		out.BackupAt, out.BackupAtText = hopstime.Stamp(time.UnixMilli(n.AboutAt)), n.BackupWhen
	}
	if !n.Inline {
		for _, it := range n.Items {
			line := noticeLine{Text: sentence(it.Words)}
			if n.Report {
				line.Group = store.LineGroup(it.LookAt) // under its small heading (owner, 2026-12-06)
				line.Topic, line.Text = store.LineTopic(it.Kind, line.Text)
			}
			if strings.Contains(line.Text, store.MomentMark) {
				// A line that names the notice's own moment (the check at start's damage: a backup from before it).
				line.At, line.AtText = hopstime.Stamp(time.UnixMilli(n.RaisedAt)), store.MomentMark
			}
			if it.BackupAt != 0 && strings.Contains(line.Text, store.BackupMomentMark) {
				// The backup named as Settings › Backups shows it: its time, with its seconds (review L16).
				line.BackupAt, line.BackupAtText = hopstime.Stamp(time.UnixMilli(it.BackupAt)), store.BackupMomentMark
			}
			out.Lines = append(out.Lines, line)
		}
		if n.Report {
			store.SortLines(out.Lines)
		}
	}
	return out
}

// unsavedNotice is a notice the store couldn't record, shown for this run, saying so (never dropped). i numbers it
// among this run's, so two of one kind keep ids of their own (review S8).
func unsavedNotice(n store.NewNotice, why error, i int) notice {
	out := storedNotice(store.Shown(n))
	out.ID = "unsaved-" + strconv.Itoa(i) + "-" + n.Kind
	out.Sticky = true
	out.Level = "warning"
	out.Text += " (HOPS couldn't save this notice, so it is shown only until HOPS stops: " + plainOr(why, plainerr.LogsHaveReason) + ".)"
	return out
}

// raiseStartNotices raises what start-up left to say in the store; what couldn't be raised is kept, shown this run,
// numbered on from the first unsaved one's number (ids of their own, review S8).
func (r *Router) raiseStartNotices(ns []store.NewNotice, first int) []notice {
	var unsaved []notice
	for _, n := range ns {
		if n.At == 0 {
			n.At = hopstime.NowMillis()
		}
		raise := store.RaiseNotice
		if n.IntoReport {
			raise = store.RaiseIntoReport // a line of the upgrade's one report (round 29)
		}
		if err := raise(context.Background(), r.storeDB, n); err != nil {
			slog.Error("notices: couldn't record a start-up notice; it is shown until HOPS stops", "component", "upgrade",
				"notice", n.Kind, "error", err)
			unsaved = append(unsaved, unsavedNotice(n, err, first+len(unsaved)))
		}
	}
	return unsaved
}

// noticesUnreadableText is said when the store's notices can't be read (never "no notices").
const noticesUnreadableText = "HOPS couldn't read its notices, so some may be missing here. " + plainerr.ReloadAgain

// tablesNoticeList is the admin's notices on the tables path (see above), in the order they show.
func (r *Router) tablesNoticeList(now time.Time) []notice {
	var out []notice
	stored, err := store.ListNotices(context.Background(), r.storeDB)
	if err != nil {
		logRaw("notices: couldn't read the store's notices", err)
		out = append(out, notice{ID: "notices-unreadable", Level: "warning", Sticky: true, Text: noticesUnreadableText,
			Link: logsPageLink})
	}
	for _, n := range stored {
		w := r.wireStored(n, now)
		if n.Report {
			r.withReportFile(&w, n)
		}
		out = append(out, w)
	}
	out = append(out, r.upgradeUnsaved...)
	if n, ok := r.journalLeftNotice(); ok {
		out = append(out, n)
	}
	if n, ok := r.slowSavingNotice(); ok {
		out = append(out, n)
	}
	out = append(out, r.backupNotices(true)...)
	if n, ok := r.cleanupWaitUnreadNotice(now); ok {
		out = append(out, n)
	}
	for _, f := range []func() (notice, bool){r.trustedListNotice, r.timeZoneNotice, r.settingsUnusableNotice} {
		if n, ok := f(); ok {
			out = append(out, n)
		}
	}
	out = append(out, r.statusNotices(now)...)
	if n, ok := r.syslogNotice(now); ok {
		out = append(out, n)
	}
	for _, f := range []func() (notice, bool){r.sampleNotice, r.sampleAddNotice, r.iconSetsNotice,
		r.iconSetCategoriesNotice, r.listenFallbackNotice} {
		if n, ok := f(); ok {
			out = append(out, n)
		}
	}
	return out
}

// wireStored is stored notice n as the page shows it now (its file's sentence aside: withReportFile), and as a
// report's file and Download write it.
func (r *Router) wireStored(n store.ShownNotice, now time.Time) notice {
	w := storedNotice(n)
	switch n.Kind {
	case store.StartedAsNewKind:
		w.Link = backupsPageLink // where its backups are listed and restored
	case store.UpgradeNoticeKind:
		// The worked-out line is a line of the list like the others, so the report's count includes it (review B15),
		// in its group: with the lines to look at when it asks something of the reader (R29).
		if line, lookAt, ok := r.firstCleanupLine(now); ok {
			if lookAt {
				n.LookAt++
			}
			w.Lines = append(w.Lines, line)
			store.SortLines(w.Lines)
			w.Text = sentence(store.ReportWords(n.Kind, n.Subject, n.When, n.BackupWhen, n.LookAt))
		}
	}
	return w
}

// journalLeftNotice: the journal a restore's apply writes, or a file it is kept for, couldn't be removed at start, and
// the journal is still there (worked out each time: once the retry before the next restore removes it, the notice goes;
// review S17 c).
func (r *Router) journalLeftNotice() (notice, bool) {
	if r.upgrade.RestoreJournalLeft == "" {
		return notice{}, false
	}
	if _, err := os.Lstat(restoreswap.RestoreJournalPath(store.LiveDBPath(r.config.DataDir))); errors.Is(err, fs.ErrNotExist) {
		return notice{}, false
	}
	return notice{ID: "restore-journal-left", Level: "warning", Sticky: true, Link: logsPageLink,
		Text: "HOPS couldn't finish tidying up after the last restore. HOPS works as usual and nothing is lost, but a new " +
			"restore may be refused until it can. HOPS tries again each time it starts: " + restartHow + ". If this is still " +
			"here after that, " + plainerr.LogsHaveReason + "."}, true
}

// slowSavingNotice: at this start SQLite wouldn't take its fast way of saving (WAL) in the data folder, which happens
// on a network share (3.1 said it as "journal mode … instead of WAL"; its meaning kept, its words plain: controller
// ruling, 2026-12-16). A fact of the start, so it lasts for the run and a later start that gets WAL says nothing. Not
// dismissible: dismissing it would change nothing.
func (r *Router) slowSavingNotice() (notice, bool) {
	if r.upgrade.SlowSavingFolder == "" {
		return notice{}, false
	}
	return notice{ID: "data-folder-slow-saving", Level: "warning", Sticky: true,
		Text: slowSavingWords(r.upgrade.SlowSavingFolder)}, true
}

// slowSavingWords: what the slow saving does and how to fix it (wording round W10): "the quick way" is the database's
// own (WAL), never named. Where the start says the data folder differs for each kind of install, so it says each, and
// names the guide's section (TestTheSlowSavingNoticeNamesASectionThatSaysHow; no section says it for Docker).
func slowSavingWords(folder string) string {
	return "HOPS is running slower than it should: its data folder (" + folder + ") doesn't let it save the quick way " +
		"it normally does, which usually means the folder is on a network share, so pages can wait while HOPS saves. " +
		"Nothing is lost. To fix it: stop HOPS, move the data folder to a disk in this computer, and start HOPS with " +
		"--data and the folder's new place, on the line you start HOPS with, or in the service if you wrote one yourself. " +
		"See The data folder in Installation & Deployment: the details, on HOPS's GitHub page (About HOPS links to it). " +
		"In Docker, change the folder's place in HOPS's line under volumes: in docker-compose.yml instead, and then type " +
		"docker compose up -d in the folder of that file."
}

// cleanupWaitUnreadNotice: HOPS couldn't read whether an upgrade's one-day wait applies, so the automatic clean-ups
// wait a day to be safe; said until the wait is over (review S5).
func (r *Router) cleanupWaitUnreadNotice(now time.Time) (notice, bool) {
	if !r.cleanupWaitUnread {
		return notice{}, false
	}
	until := r.backups.Facts().CleanupWaitUntil
	if until <= now.UnixMilli() {
		return notice{}, false
	}
	at := time.UnixMilli(until)
	words := store.MomentMark // the page puts the moment there
	return withMoment(notice{ID: "backup-cleanup-wait-unread", Level: "warning", Sticky: true, Link: logsPageLink,
		Text: "HOPS couldn't read whether an upgrade's one-day wait before the first automatic clean-up of your backups " +
			"applies, so its automatic clean-ups wait until " + words + " to be safe. " + plainerr.LogsHaveReason + "."}, at), true
}

// firstCleanupLine: while the backups' automatic clean-ups wait after the move to one backup number (Task 172),
// the upgrade's list says until when, and how many of the oldest backups the first one will delete (worked out now:
// the list's own lines are the upgrade's facts), from the reader's side (R29). lookAt: it will delete some, or HOPS
// couldn't work out how many, so the reader may want to pin a backup first.
func (r *Router) firstCleanupLine(now time.Time) (line noticeLine, lookAt, ok bool) {
	if r.cleanupWaitUnread {
		return noticeLine{}, false, false // a wait HOPS couldn't read is its own notice (cleanupWaitUnreadNotice)
	}
	until := r.backups.Facts().CleanupWaitUntil
	if until <= now.UnixMilli() {
		return noticeLine{}, false, false
	}
	at := time.UnixMilli(until)
	atText := store.MomentMark // the page puts the moment there
	text := "Backups: the first automatic clean-up of your backups waits until " + atText + ", so you can pin any " +
		"backup you want to keep first"
	plan, err := r.backups.Plan(context.Background())
	switch {
	case err != nil:
		logRaw("backups: couldn't work out what the first clean-up would delete", err)
		text += ". HOPS couldn't work out how many it will delete. To see which: Settings › Backups, click Clean up now; " +
			"to keep one: click its pin"
		lookAt = true
	case len(plan.Delete) == 0:
		text += firstCleanupDeletes(0) + ". Nothing to do"
	default:
		text += firstCleanupDeletes(len(plan.Delete)) + ". To keep one: Settings › Backups, click its pin"
		lookAt = true
	}
	line = noticeLine{At: hopstime.Stamp(at), AtText: atText, Group: store.LineGroup(lookAt)}
	line.Topic, line.Text = store.LineTopic("", text+".")
	return line, lookAt, true
}

// firstCleanupDeletes says how many backups the first clean-up would delete, in the one number style (review R5).
func firstCleanupDeletes(n int) string {
	switch n {
	case 0:
		return ". As things are now it deletes none"
	case 1:
		return ". As things are now it deletes 1 backup, the oldest one not pinned"
	}
	return ". As things are now it deletes " + counted.Text(n) + " backups, the oldest ones not pinned"
}

// storedRestoreProblems are the store's restore notices as Settings › Backups lists them (as it always has): the
// restore that failed (framed by the page with the backup's time), and an interrupted one HOPS finished or undid.
// The page says each one's moment itself, through the one formatter, so their words here name none.
// A read failure is said by the notices at the top of the page.
func (r *Router) storedRestoreProblems(ctx context.Context) []store.BackupProblem {
	stored, err := store.ListNotices(ctx, r.storeDB)
	if err != nil {
		logRaw("backups: couldn't read the store's notices for the restore's outcome", err)
		return nil
	}
	var out []store.BackupProblem
	for _, n := range stored {
		p := store.BackupProblem{Kind: n.Kind, At: hopstime.Stamp(time.UnixMilli(n.RaisedAt))}
		switch n.Kind {
		case dbcheck.ProblemRestoreFailed:
			p.Reason = store.RestoreFailedReason(n)
			if n.AboutAt != 0 {
				p.BackupAt = hopstime.Stamp(time.UnixMilli(n.AboutAt))
			}
		case dbcheck.ProblemRestoreRecovered:
			// The page gives the moment after the words (as it always has), so the words name none (review R1, round 3).
			p.Reason = strings.TrimSuffix(n.WordsWithoutMoment(), ".")
		default:
			continue
		}
		out = append(out, p)
	}
	return out
}

// dismissStored deletes the stored notice id names (storedNoticePrefix). handled false: id isn't one.
func (r *Router) dismissStored(w http.ResponseWriter, req *http.Request, id string) (handled bool) {
	num, ok := strings.CutPrefix(id, storedNoticePrefix)
	if !ok {
		return false
	}
	n, err := strconv.ParseInt(num, 10, 64)
	if err != nil {
		writeJSONError(w, noticeGoneText, http.StatusNotFound)
		return true
	}
	switch err := store.DismissNotice(req.Context(), r.storeDB, n); {
	case errors.Is(err, store.ErrNoNotice):
		writeJSONError(w, noticeGoneText, http.StatusNotFound)
	case err != nil:
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't hide the notice",
			plainerr.TryAgain, err, "notice", id)
	default:
		writeJSONSuccess(w)
	}
	return true
}

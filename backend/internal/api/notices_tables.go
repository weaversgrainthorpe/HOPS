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
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The admin's notices while the new tables hold the data (phase 3.6c; design §2.9). Each notice is either a row of
// the store's notices (raised once, with its list, worded when shown, gone when dismissed: Dismiss deletes the
// row) or worked out each time from a fact that lasts (backups and the database's health, settings, the status
// checks, syslog, the built-in sets, the preview's banner): those are sticky and go when their cause does. Nothing
// here reads or writes the old code's armed_notices, dismissed_notices or once_markers.
//
// Not on this path, and why:
//   - the old migration's lists (tiles set to Medium, HOPS 2's settings, folders made bigger, renamed ids) and
//     Task 195's records of outside pictures: the upgrade's own list says each of them, from the data it converted;
//   - stored address keys (Task 166): a line of the upgrade's list (store.ChangeAddressHasKey);
//   - a dashboard's setting HOPS can't use: the new tables can't hold one (their checks); the upgrade lists what
//     it clamped or left out;
//   - the old manager's own reports about its copy of the old data (a restore, its notices file, the HOPS that
//     last ran it): the store's restore notices say what happened to the data in use. Its database-health facts
//     stay until Check database moves to the new tables (phase 3.6d).

// storedNoticePrefix starts the id of a notice that is a row of the store's notices (its number follows).
const storedNoticePrefix = "stored-"

// storedNotice is the wire notice for a stored one: its words name when it was raised (and a restore that failed,
// when its backup was made), and it carries those moments, so the page shows each in the Date and time style and a
// notice that has waited months never reads as new (review S4, B1).
func storedNotice(n store.ShownNotice) notice {
	out := notice{ID: storedNoticePrefix + strconv.FormatInt(n.ID, 10), Text: sentence(n.Words), Detail: n.Detail}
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
			line := noticeLine{Text: sentence(it.Words), Detail: it.Detail}
			if n.Kind == store.UpgradeNoticeKind {
				line.Group = store.LineGroup(it.LookAt) // under its small heading (owner, 2026-12-06)
			}
			if it.BackupAt != 0 && strings.Contains(line.Text, store.BackupMomentMark) {
				// The backup named as Settings › Backups shows it: its time, with its seconds (review L16).
				line.BackupAt, line.BackupAtText = hopstime.Stamp(time.UnixMilli(it.BackupAt)), store.BackupMomentMark
			}
			out.Lines = append(out.Lines, line)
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
	if n.Kind == restoredDamagedKind {
		out.Level = "error" // damage found, and not even recorded: a failure, as the stored one is (review R2, round 3)
	}
	out.Text += " (HOPS couldn't save this notice, so it is shown only until HOPS stops: " + plainOr(why, "the details are in Settings › Logs") + ".)"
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
		if err := store.RaiseNotice(context.Background(), r.storeDB, n); err != nil {
			slog.Error("notices: couldn't record a start-up notice; it is shown until HOPS stops", "component", "upgrade",
				"notice", n.Kind, "error", err)
			unsaved = append(unsaved, unsavedNotice(n, err, first+len(unsaved)))
		}
	}
	return unsaved
}

// noticesUnreadableText is said when the store's notices can't be read (never "no notices").
const noticesUnreadableText = "HOPS couldn't read its notices, so some may be missing here. Reload the page; if it keeps " +
	"happening, see Settings › Logs."

// tablesNoticeList is the admin's notices on the tables path (see above), in the order they show.
func (r *Router) tablesNoticeList(now time.Time) []notice {
	var out []notice
	if n, ok := r.lookOnlyNotice(); ok {
		out = append(out, n)
	}
	stored, err := store.ListNotices(context.Background(), r.storeDB)
	if err != nil {
		logRaw("notices: couldn't read the store's notices", err)
		out = append(out, notice{ID: "notices-unreadable", Level: "warning", Sticky: true, Text: noticesUnreadableText,
			Detail: storePlainDetail(err), Link: logsPageLink})
	}
	for _, n := range stored {
		w := storedNotice(n)
		switch n.Kind {
		case store.UpgradeNoticeKind:
			// The worked-out line is a line of the list like the others, so the notice's counts include it (review
			// B15), in its group: with the lines to look at when it asks something of the reader (R29).
			if line, lookAt, ok := r.firstCleanupLine(now); ok {
				at := len(w.Lines)
				if lookAt {
					at = n.LookAt
					n.LookAt++
				}
				w.Lines = append(w.Lines[:at], append([]noticeLine{line}, w.Lines[at:]...)...)
				w.Text = sentence(store.UpgradeNoticeWords(n.Subject, n.When, len(w.Lines), n.LookAt))
			}
		case restoredDamagedKind:
			r.restoredDamaged(&w, n)
		}
		out = append(out, w)
	}
	out = append(out, r.upgradeUnsaved...)
	if r.picturesNotice != nil {
		out = append(out, *r.picturesNotice)
	}
	if n, ok := r.journalLeftNotice(); ok {
		out = append(out, n)
	}
	out = append(out, r.backupNotices(true)...)
	if n, ok := r.cleanupWaitUnreadNotice(now); ok {
		out = append(out, n)
	}
	// Not the old code's passes over its own icons folder and backgrounds list (icon leftovers, icons with no row,
	// the Uploads name clash): the upgrade removed those files, and the pictures are the store's (review S10).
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

// restoredDamagedKind: the check at start found damage in the restored database (store.CheckRestored).
const restoredDamagedKind = "restored-damaged"

// restoredDamaged makes a restored-damaged notice what it is, a failure: red, and it can't be dismissed while the
// database's health says it is damaged, or the health can't be read, or HOPS couldn't record the damage at all
// (review S14). Phase 3.6d's red notice from the database's health replaces it.
func (r *Router) restoredDamaged(w *notice, n store.ShownNotice) {
	w.Level = "error"
	if n.Subject == "unrecorded" {
		w.Sticky = true
		return
	}
	h, err := store.ReadHealth(context.Background(), r.storeDB)
	if err != nil {
		logRaw("notices: couldn't read the database's health for the restored database's damage", err)
	}
	w.Sticky = err != nil || h.DamagedAt != 0
}

// journalLeftNotice: the journal a restore's apply writes couldn't be removed at start, and is still there (worked
// out each time: once the retry before the next restore removes it, the notice goes; review S17 c).
func (r *Router) journalLeftNotice() (notice, bool) {
	if r.upgrade.RestoreJournalLeft == "" {
		return notice{}, false
	}
	if _, err := os.Lstat(database.RestoreJournalPath(store.LiveDBPath(r.config.DataDir))); errors.Is(err, fs.ErrNotExist) {
		return notice{}, false
	}
	return notice{ID: "restore-journal-left", Level: "warning", Sticky: true, Link: logsPageLink, Detail: r.upgrade.RestoreJournalLeft,
		Text: "HOPS couldn't tidy up after the last restore. A new restore may be refused until it can; HOPS tries " +
			"again before the next restore and at each start. The details are in Settings › Logs."}, true
}

// cleanupWaitUnreadNotice: HOPS couldn't read whether an upgrade's one-day wait applies, so the automatic clean-ups
// wait a day to be safe; said until the wait is over (review S5).
func (r *Router) cleanupWaitUnreadNotice(now time.Time) (notice, bool) {
	if r.cleanupWaitUnread == "" || r.backups == nil {
		return notice{}, false
	}
	until := r.backups.Facts().CleanupWaitUntil
	if until <= now.UnixMilli() {
		return notice{}, false
	}
	at := time.UnixMilli(until)
	words := store.MomentMark // the page puts the moment there
	return withMoment(notice{ID: "backup-cleanup-wait-unread", Level: "warning", Sticky: true, Link: logsPageLink,
		Detail: r.cleanupWaitUnread,
		Text: "HOPS couldn't read whether an upgrade's one-day wait before the first automatic clean-up of your backups " +
			"applies, so its automatic clean-ups wait until " + words + " to be safe. The details are in Settings › Logs."}, at), true
}

// storePlainDetail is the technical words of a store failure, for Details.
func storePlainDetail(err error) string {
	var d interface{ Detail() string }
	if errors.As(err, &d) {
		return d.Detail()
	}
	return err.Error()
}

// firstCleanupLine: while the backups' automatic clean-ups wait after the move to one backup number (Task 172),
// the upgrade's list says until when, and how many of the oldest backups the first one will delete (worked out now:
// the list's own lines are the upgrade's facts), from the reader's side (R29). lookAt: it will delete some, or HOPS
// couldn't work out how many, so the reader may want to pin a backup first.
func (r *Router) firstCleanupLine(now time.Time) (line noticeLine, lookAt, ok bool) {
	if r.backups == nil || r.cleanupWaitUnread != "" {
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
	return noticeLine{Text: text + ".", At: hopstime.Stamp(at), AtText: atText, Group: store.LineGroup(lookAt)}, lookAt, true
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

// oldManagerStillKinds are the old manager's facts still shown on the tables path, each about what the old code
// still runs: the database's health (until Check database moves to the new tables, phase 3.6d), and its own
// database file's start-up facts (until phase 3.12 removes it).
var oldManagerStillKinds = map[string]bool{database.ProblemDatabaseDamaged: true, database.ProblemDatabaseProblems: true,
	database.ProblemDatabaseUnchecked: true, database.ProblemTempFilesLeft: true, database.ProblemJournalMode: true,
	database.ProblemAppIcons: true}

// oldManagerStill keeps the old manager's problems that are still shown on the tables path (oldManagerStillKinds).
func oldManagerStill(ps []database.BackupProblem) []database.BackupProblem {
	var out []database.BackupProblem
	for _, p := range ps {
		if oldManagerStillKinds[p.Kind] {
			out = append(out, p)
		}
	}
	return out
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
		p := store.BackupProblem{Kind: n.Kind, At: hopstime.Stamp(time.UnixMilli(n.RaisedAt)), Detail: n.Detail}
		switch n.Kind {
		case database.ProblemRestoreFailed:
			p.Reason = store.RestoreFailedReason(n)
			if n.AboutAt != 0 {
				p.BackupAt = hopstime.Stamp(time.UnixMilli(n.AboutAt))
			}
		case database.ProblemRestoreRecovered:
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
	if !ok || r.storeDB == nil {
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
			"Try again; if it keeps happening, see Settings › Logs.", err, "notice", id)
	default:
		writeJSONSuccess(w)
	}
	return true
}

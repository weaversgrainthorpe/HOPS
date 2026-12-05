package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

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

// noticeLine is one line of a notice's list: its plain words, and its technical words behind its own Details.
// At/AtText: a moment the line names, as a notice's (the page shows it in the Date and time style).
type noticeLine struct {
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
	At     string `json:"at,omitempty"`
	AtText string `json:"atText,omitempty"`
}

// storedNotice is the wire notice for a stored one.
func storedNotice(n store.ShownNotice) notice {
	out := notice{ID: storedNoticePrefix + strconv.FormatInt(n.ID, 10), Text: sentence(n.Words), Detail: n.Detail}
	if !n.Info {
		out.Level = "warning"
	}
	if !n.Inline {
		for _, it := range n.Items {
			out.Lines = append(out.Lines, noticeLine{Text: sentence(it.Words), Detail: it.Detail})
		}
	}
	return out
}

// unsavedNotice is a notice the store couldn't record, shown for this run, saying so (never dropped).
func unsavedNotice(n store.NewNotice, why error) notice {
	out := storedNotice(store.Shown(n))
	out.ID = "unsaved-" + n.Kind
	out.Sticky = true
	out.Level = "warning"
	out.Text += " (HOPS couldn't save this notice, so it is shown only until HOPS stops: " + plainOr(why, "the details are in Settings › Logs") + ".)"
	return out
}

// raiseStartNotices raises what start-up left to say in the store; what couldn't be raised is kept, shown this run.
func (r *Router) raiseStartNotices(ns []store.NewNotice) []notice {
	var unsaved []notice
	for _, n := range ns {
		if n.At == 0 {
			n.At = hopstime.NowMillis()
		}
		if err := store.RaiseNotice(context.Background(), r.storeDB, n); err != nil {
			slog.Error("notices: couldn't record a start-up notice; it is shown until HOPS stops", "component", "upgrade",
				"notice", n.Kind, "error", err)
			unsaved = append(unsaved, unsavedNotice(n, err))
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
		if n.Kind == store.UpgradeNoticeKind {
			w.Lines = append(w.Lines, r.firstCleanupLines(now)...)
		}
		out = append(out, w)
	}
	out = append(out, r.upgradeUnsaved...)
	if r.picturesNotice != nil {
		out = append(out, *r.picturesNotice)
	}
	if r.upgrade.RestoreJournalLeft != "" {
		out = append(out, notice{ID: "restore-journal-left", Level: "warning", Sticky: true, Link: logsPageLink,
			Text: "HOPS couldn't tidy up after the last restore. A new restore may be refused until it can; HOPS tries " +
				"again before the next restore and at each start. The details are in Settings › Logs."})
	}
	out = append(out, r.backupNotices(true)...)
	for _, f := range []func() (notice, bool){r.iconLeftoverNotice, r.trustedListNotice, r.iconAdoptNotice,
		r.timeZoneNotice, r.settingsUnusableNotice} {
		if n, ok := f(); ok {
			out = append(out, n)
		}
	}
	out = append(out, r.statusNotices(now)...)
	if n, ok := r.syslogNotice(now); ok {
		out = append(out, n)
	}
	for _, f := range []func() (notice, bool){r.sampleNotice, r.sampleAddNotice, r.iconSetsNotice,
		r.iconSetCategoriesNotice, r.bgUploadsClashNotice, r.listenFallbackNotice} {
		if n, ok := f(); ok {
			out = append(out, n)
		}
	}
	return out
}

// storePlainDetail is the technical words of a store failure, for Details.
func storePlainDetail(err error) string {
	var d interface{ Detail() string }
	if errors.As(err, &d) {
		return d.Detail()
	}
	return err.Error()
}

// firstCleanupLines: while the backups' automatic clean-ups wait after the move to one backup number (Task 172),
// the upgrade's list says until when, and how many of the oldest backups the first one will delete (worked out
// now: the list's own lines are the upgrade's facts).
func (r *Router) firstCleanupLines(now time.Time) []noticeLine {
	if r.backups == nil {
		return nil
	}
	until := r.backups.Facts().CleanupWaitUntil
	if until <= now.UnixMilli() {
		return nil
	}
	at := time.UnixMilli(until)
	atText := hopstime.Words(at)
	text := "The first automatic clean-up of your backups waits until " + atText + ", so you can pin any backup you " +
		"want to keep first (Settings › Backups)"
	plan, err := r.backups.Plan(context.Background())
	switch {
	case err != nil:
		logRaw("backups: couldn't work out what the first clean-up would delete", err)
		text += ". HOPS couldn't work out how many it will delete; Clean up now on Settings › Backups shows which"
	case len(plan.Delete) == 0:
		text += ". As things are now it deletes none"
	case len(plan.Delete) == 1:
		text += ". As things are now it deletes 1 backup, the oldest one not pinned"
	default:
		text += fmt.Sprintf(". As things are now it deletes %d backups, the oldest ones not pinned", len(plan.Delete))
	}
	return []noticeLine{{Text: text + ".", At: hopstime.Stamp(at), AtText: atText}}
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
			p.Reason = strings.TrimSuffix(n.Words, ".")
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

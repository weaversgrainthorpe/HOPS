package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Settings › Backups on the backups table: the list, Create backup, pin, Delete, the download archive, Add a backup
// from a file, Clean up now and the leftovers are answered by store.BackupService, on hops.db and its backups folder.
// HOPS backs the tables up when it starts, before each change to them (gate), and cleans up after each backup and
// once a day. Restoring a backup and Check database (db_check_tables.go) are the store's too.

// startBackups takes the data folder's backup service (the one start-up used, so what its backups couldn't do
// is shown) and ties it to Number of backups kept.
func (r *Router) startBackups() {
	r.backups = store.SharedBackups(r.storeDB, r.config.DataDir)
	r.backups.SetKeep(func() store.BackupKeep {
		return store.BackupKeep{Count: r.settings.Int(settings.KeyBackupCount), Unusable: settingUnusable(r.settings, settings.KeyBackupCount)}
	})
	// A restore keeps HOPS on the port and Listen on it uses now (owner, 2026-12-26).
	r.backups.SetListensAt(func() store.ListenAt {
		at := r.servingNow()
		return store.ListenAt{Port: at.Port, Listen: at.Listen}
	})
	// Start-up held the clean-ups until the number could be read (cmd/hops): it can now. After an upgrade that
	// moved 3.0/3.1's three backup settings to one number, the first automatic clean-up waits a day after it
	// (Task 172), so the upgrade's list says what it will delete first; a new install's don't wait. A record that
	// can't be read waits a day from now (never deletes on a guess), and a notice and Settings › Backups say so and
	// until when (review S5).
	until, err := store.FirstCleanupWaitUntil(context.Background(), r.storeDB)
	r.cleanupWaitUnread = false
	if err != nil {
		logRaw("backups: couldn't read when the backup settings became one number; the first clean-up waits a day", err)
		until = hopstime.NowMillis() + store.FirstCleanupWait
		r.cleanupWaitUnread = true
	}
	r.backups.SetCleanupWait(until)
}

type backupWarningKey struct{}

// backupWarning is what the backup before this change couldn't do ("" when it was made), for the change's
// answer (tenet 9: an automatic backup skipped or failed is said each time; the change still goes ahead).
func backupWarning(req *http.Request) string {
	s, _ := req.Context().Value(backupWarningKey{}).(*string)
	if s == nil {
		return ""
	}
	return *s
}

// withBackupBefore takes the backup before a change to the tables and carries what it couldn't do to the
// change's answer. done, when not nil, is called with the change's answer status once the handler is done: a
// change that went ahead runs the clean-up; a refused one (400 and up) deletes the backup made for it, so a
// refused change leaves no backup and deletes no older one (as before the rework).
func (r *Router) withBackupBefore(req *http.Request) (*http.Request, func(ctx context.Context, status int)) {
	if !tablesChange(req.Method, req.URL.Path) || importPreviewOnly(req) || addressPreviewOnly(req) {
		return req, nil
	}
	warning := ""
	unchanged := false
	made, err := r.backups.MakeBeforeChange(req.Context(), r.backupChange(req))
	if err != nil {
		var damaged *store.DatabaseDamaged
		var busy *store.BackupBusy
		// The warning rides only on a change that went ahead (a refused one answers its refusal), so each says the
		// change was made, and what to do (B8).
		const lead = "Your change was made, but HOPS couldn't make the backup it takes before each change"
		switch {
		case errors.As(err, &damaged):
			warning = lead + ": its database is damaged. " + // what the check found: in HOPS's log (review R26-3)
				"Restore a recent backup on Settings › Backups (the red notice there says which)."
		case errors.As(err, &busy):
			warning = "Your change was made, but HOPS didn't make the backup it takes before each change: " + busy.Error() +
				". The next change makes one."
		default:
			slog.Warn("the backup before a change failed", "component", "backup", "error", err)
			if advice, ok := store.BackupMakeAdvice(err); ok {
				warning = lead + ". " + advice + "; the next change makes one."
			} else {
				warning = lead + ": " + storePlain(err)
			}
		}
	}
	done := func(ctx context.Context, status int) {
		switch {
		case status >= http.StatusBadRequest || unchanged: // refused, or nothing changed (markNothingChanged)
			r.backups.ChangeRefused(ctx, made)
		case made != nil:
			r.backups.ChangeDone(ctx)
		}
		if status < http.StatusBadRequest {
			r.recheckTablesAfterChange() // in the background: a problem the change put right, its notice goes
		}
	}
	ctx := context.WithValue(req.Context(), backupWarningKey{}, &warning)
	return req.WithContext(context.WithValue(ctx, nothingChangedKey{}, &unchanged)), done
}

type nothingChangedKey struct{}

// markNothingChanged: the change went ahead but changed nothing (an import with every dashboard skipped, a preview), so the
// backup made before it goes, as a refused change's does (withBackupBefore).
func markNothingChanged(req *http.Request) {
	if p, _ := req.Context().Value(nothingChangedKey{}).(*bool); p != nil {
		*p = true
	}
}

// storePlain is a store error in plain words, as a sentence.
func storePlain(err error) string {
	var p interface{ Plain() string }
	if errors.As(err, &p) {
		return sentence(p.Plain())
	}
	return sentence(plainFailure("HOPS couldn't finish", err))
}

func backupRow(b store.ListedBackup) store.BackupRow {
	row := store.BackupRow{Name: b.FileName, Size: b.Bytes, CreatedAt: hopstime.MillisText(b.MadeAt), Reason: b.Reason,
		UpgradeTo: b.UpgradeTo, BeforeChange: b.BeforeChange, MadeAtUnknown: b.MadeAtUnknown, Pinned: b.Pinned, Damaged: b.DamagedAt != 0,
		Unchecked: b.MadeWithoutCheck, FileMissing: b.FileMissing}
	if b.AddedAt != 0 {
		row.AddedAt = hopstime.MillisText(b.AddedAt)
	}
	return row
}

// backupFactProblems are the service's facts as the problems Settings › Backups and the notices show, in the
// kinds they have always had.
func backupFactProblems(f store.BackupFacts) []store.BackupProblem {
	var out []store.BackupProblem
	one := func(b *store.BackupFact, kind string) {
		if b == nil {
			return
		}
		if kind == "" {
			kind = b.Kind
		}
		out = append(out, store.BackupProblem{Kind: kind, Trigger: b.Reason, At: hopstime.Stamp(time.UnixMilli(b.At)),
			Reason: strings.TrimSuffix(b.Why, ".")})
	}
	one(f.Backup, "")
	one(f.UpgradeBackup, dbcheck.ProblemUpgradeBackupFailed)
	one(f.TempsLeft, dbcheck.ProblemTempFilesLeft)
	if u := f.Unchecked; u != nil {
		out = append(out, store.BackupProblem{Kind: dbcheck.ProblemDatabaseUnchecked, Trigger: dbcheck.CheckBeforeBackup,
			At: hopstime.Stamp(time.UnixMilli(u.At)), Reason: u.Why, FileUnchecked: u.FileUnchecked})
	}
	if rf := f.Rotation; rf != nil {
		reason := rf.Why
		if len(rf.Failed) > 0 {
			// The page names each backup by its time and what made it (the problem's Backups, notDeleted), through the
			// one formatter; these words are for the notice, which points there: no backup's time (HOPS never writes
			// a time in words itself: review R1, round 3), never a file name.
			var whys []string
			for _, x := range rf.Failed {
				if !slices.Contains(whys, x.Why) {
					whys = append(whys, x.Why)
				}
			}
			reason = "an old backup couldn't be deleted (" + strings.Join(whys, "; ") + ")"
			if len(rf.Failed) > 1 {
				reason = counted.Text(len(rf.Failed)) + " old backups couldn't be deleted (" + strings.Join(whys, "; ") + ")"
			}
			switch {
			case rf.Deleted == 1:
				reason += "; the other one was deleted"
			case rf.Deleted > 1:
				reason += "; the other " + counted.Text(rf.Deleted) + " were deleted"
			}
		}
		out = append(out, store.BackupProblem{Kind: dbcheck.ProblemRotationFailed, At: hopstime.Stamp(time.UnixMilli(rf.At)), Reason: reason,
			Count: rf.Deleted, Backups: notDeleted(rf.Failed)})
	}
	if sw := f.Sweep; sw != nil {
		// Count: how many picture files it couldn't delete (0: the sweep couldn't run at all). The page leads
		// with the moment and the count; the reason is why, and what to do.
		p := store.BackupProblem{Kind: ProblemPictureSweep, At: hopstime.Stamp(time.UnixMilli(sw.At))}
		if sw.Failed != "" {
			// The lead ("HOPS couldn't clear out …") is the page's; the cause is in HOPS's log (logged as it failed).
			p.Reason = sweepFailedWhy
		} else {
			p.Count = len(sw.NotRemoved)
			p.Reason = sweepAdvice(sw.NotRemoved[0].Why)
		}
		out = append(out, p)
	}
	return out
}

// ProblemPictureSweep: the picture sweep couldn't run, or couldn't delete a file (the sweep's facts: on Settings ›
// Backups, and a notice since phase 3.6c).
const ProblemPictureSweep = "picture-sweep"

func sentenceOrEmpty(s string) string {
	if s == "" {
		return ""
	}
	return sentence(s)
}

func (r *Router) handleBackupsTables(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		r.listBackupsTables(w, req)
	case http.MethodPost:
		var body struct {
			Reason string `json:"reason"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, req.Body, maxSmallBodyBytes)).Decode(&body) // an empty body is a plain backup
		if body.Reason != "" && body.Reason != store.BackupByYou {
			writeDevRefusal(w, "A backup you make has no other reason than \""+store.BackupByYou+"\".", http.StatusBadRequest)
			return
		}
		made, err := r.backups.Make(req.Context(), store.BackupByYou, "")
		var damaged *store.DatabaseDamaged
		if errors.As(err, &damaged) {
			writeJSONError(w, damagedBackupText(), http.StatusConflict)
			return
		}
		if err != nil {
			slog.Error("failed to create backup", "component", "backup", "error", err)
			writeJSONError(w, "Couldn't create the backup: "+storePlain(err), http.StatusInternalServerError)
			return
		}
		writeJSON(w, store.BackupMade{Success: true, Name: made.Backup.FileName, Path: made.Backup.FileName,
			Message: "Backup created successfully", Unchecked: made.Backup.MadeWithoutCheck})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (r *Router) listBackupsTables(w http.ResponseWriter, req *http.Request) {
	list, err := r.backups.List(req.Context())
	if err != nil {
		slog.Error("failed to list backups", "component", "backup", "error", err)
		writeJSONError(w, "Couldn't list the backups: "+storePlain(err), http.StatusInternalServerError)
		return
	}
	facts := r.backups.Facts()
	now := time.Now()
	out := store.BackupsAnswer{Backups: []store.BackupRow{}, Runtime: restartRuntime(), PendingRestore: r.backups.PendingRestore(),
		Leftovers: store.BackupLeftovers{BackupFiles: []store.BackupLeftover{}, PictureFiles: []store.BackupLeftover{},
			NotBackupFiles: list.NotBackupFiles, PictureFilesError: sentenceOrEmpty(list.PictureFilesError),
			PictureFilesWait: list.PictureFilesWait}}
	for _, b := range list.Backups {
		out.Backups = append(out.Backups, backupRow(b))
	}
	for _, f := range list.FilesWithNoRow {
		out.Leftovers.BackupFiles = append(out.Leftovers.BackupFiles, store.BackupLeftover{Name: f.Name, Size: f.Bytes, SizeUnknown: f.SizeUnknown,
			SavedAt: hopstime.Stamp(f.SavedAt)})
	}
	for _, f := range list.PictureFiles {
		out.Leftovers.PictureFiles = append(out.Leftovers.PictureFiles, store.BackupLeftover{Name: f.Name, Size: f.Bytes, SizeUnknown: f.SizeUnknown})
	}
	// Old files HOPS no longer uses (phase 3.6e): the ones the upgrade's report sends the admin here for.
	out.Leftovers.OldFiles = []store.OldFile{}
	if old, err := r.backups.OldFiles(req.Context()); err != nil {
		logRaw("backups: couldn't look for the old files HOPS no longer uses", err)
		out.Leftovers.OldFilesError = sentenceOrEmpty(storePlain(err))
	} else if old != nil {
		out.Leftovers.OldFiles = old
	}
	keep := r.backups.Keep()
	out.Retention = store.BackupRetention{Count: keep.Count, Unusable: unusableWordsIf(keep.Unusable, keep.Count)}
	if facts.CleanupWaitUntil > now.UnixMilli() {
		out.Retention.CleanupWaitUntil = hopstime.MillisText(facts.CleanupWaitUntil)
		out.Retention.CleanupWaitUnread = r.cleanupWaitUnread
	}
	// The database's health (the new tables' check) and what the backup service couldn't do, in one list.
	health, _ := r.healthProblems(req.Context()) // health that can't be read: its notice, at the top of the page
	problems := append(health, backupFactProblems(facts)...)
	pending := facts.StartupPendingSince != 0
	if pending {
		out.StartupPending = true
		since := time.UnixMilli(facts.StartupPendingSince)
		out.StartupPendingSince = hopstime.Stamp(since)
		out.StartupPendingLate = startupBackupLate(since, now) // the server's own clock both times (tenet 13)
	}
	// A backup that can be restored is one whose file is there; a file with no details and a row whose file is
	// gone can't be, so a list of only those still says there are no backups (S5).
	usable := 0
	for _, b := range list.Backups {
		if !b.FileMissing {
			usable++
		}
	}
	switch {
	case list.FolderMissing && len(list.Backups) > 0:
		// Said whenever the folder is gone, rows or not: every row's file is then missing (B2).
		problems = append(problems, store.BackupProblem{Kind: ProblemNoBackups, At: hopstime.Stamp(now), Reason: "HOPS's backups folder " +
			"isn't in its data folder " + plainerr.DataFolderWhere + ", so none of the backups listed below can be restored or " +
			"downloaded. If it was moved, or the disk it is on isn't connected, put it back and reload this page. If it is gone for " +
			"good, Create backup, above, makes the folder again with a new backup."})
	case usable == 0 && !pending && facts.Backup == nil:
		reason := "There are no backups, though HOPS takes one every time it starts and before each change to your dashboards. If you didn't delete them all, check that its backups folder is still in its data folder " + plainerr.DataFolderWhere + ". Create backup, above, makes one now."
		if list.FolderMissing {
			reason = "HOPS's backups folder is missing from its data folder " + plainerr.DataFolderWhere + ", so there are no backups. Create backup, above, makes the folder again with a new backup."
		} else if len(list.Backups) > 0 || len(list.FilesWithNoRow) > 0 {
			reason = "There are no backups HOPS can restore: the ones listed are files HOPS has no details of, or backups whose " +
				"file is gone, though HOPS takes one every time it starts and before each change to your dashboards. Create backup, above, makes one now."
		}
		problems = append(problems, store.BackupProblem{Kind: ProblemNoBackups, At: hopstime.Stamp(now), Reason: reason})
	}
	// The restore's outcome, from the store's notices (phase 3.6c), first.
	out.Problems = append(append([]store.BackupProblem{}, r.storedRestoreProblems(req.Context())...), problems...)
	// Clean up now shows only when it would delete something; a count that can't be worked out isn't sent, and
	// the page shows the button (its preview says why).
	if plan, perr := r.backups.Plan(req.Context()); perr == nil {
		n := len(plan.Delete)
		out.CleanupDeletes = &n
	} else {
		logRaw("backups: couldn't work out what Clean up now would delete", perr)
	}
	// Copies of a damaged database kept aside before a restore (beside hops.db).
	if dc, err := r.backups.DamagedCopies(); err != nil {
		logRaw("backups: can't list the damaged copies", err)
		out.DamagedCopiesError = plainFailure("Couldn't look for copies of a damaged database kept in HOPS's data folder", err)
	} else {
		for _, c := range dc {
			out.DamagedCopies = append(out.DamagedCopies, store.DamagedCopy{Name: c.Name, Size: c.Bytes, CreatedAt: hopstime.Stamp(c.KeptAt),
				RestoreFailed: c.RestoreFailed})
		}
	}
	writeJSON(w, out)
}

// writeBackupStoreError answers a store error about one backup: a name no backup has (400), a backup that is no
// longer there (404), else a plain failure.
func writeBackupStoreError(w http.ResponseWriter, err error, lead string) {
	switch {
	case errors.Is(err, store.ErrNotABackupName):
		writeJSONError(w, "That isn't the name of a backup. Reload the page and pick one from the list.", http.StatusBadRequest)
	case errors.Is(err, store.ErrNoBackup), errors.Is(err, store.ErrNoLeftover):
		writeJSONError(w, "That backup is no longer there. Reload the page.", http.StatusNotFound)
	default:
		logRaw(strings.TrimRight(lead, ": "), err)
		writeJSONError(w, lead+storePlain(err), http.StatusInternalServerError)
	}
}

// handleBackupActionsTables serves /api/backups/{name} and its sentinels from the backups table; Check database
// too (phase 3.6d: db_check_tables.go).
func (r *Router) handleBackupActionsTables(w http.ResponseWriter, req *http.Request) {
	name, ok := backupNameFromPath(req.URL.Path)
	if !ok {
		writeJSONError(w, "That isn't the name of a backup. Reload the page and pick one from the list.", http.StatusBadRequest)
		return
	}
	switch name {
	case "check":
		r.handleDatabaseCheckTables(w, req)
		return
	case "pending-restore":
		r.handlePendingRestoreTables(w, req)
		return
	case "damaged-copy":
		r.handleDamagedCopyTables(w, req)
		return
	case "attic-unknown":
		// The folder of deleted pictures is gone (every picture is kept once, in the pictures folder): a file
		// nothing uses is listed under Leftover files.
		writeJSONError(w, "HOPS no longer keeps deleted pictures in a folder of their own. Reload the page.", http.StatusGone)
		return
	case "cleanup":
		r.handleBackupCleanupTables(w, req)
		return
	case "leftover":
		r.handleBackupLeftover(w, req)
		return
	case "upload":
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handleUploadBackupTables(w, req)
		return
	}
	switch req.Method {
	case http.MethodGet:
		r.handleDownloadBackupTables(w, req, name)
	case http.MethodPost:
		r.handleRestoreBackupTables(w, req, name)
	case http.MethodPatch:
		var body struct {
			Pinned *bool `json:"pinned"`
		}
		if ae := decodeBody(w, req, maxSmallBodyBytes, &body); ae != nil {
			writeAPIError(w, ae)
			return
		}
		if body.Pinned == nil {
			writeDevRefusal(w, "Say whether to pin the backup: {\"pinned\": true} or {\"pinned\": false}.", http.StatusBadRequest)
			return
		}
		if err := r.backups.SetPinned(req.Context(), name, *body.Pinned); err != nil {
			what := "Couldn't unpin the backup: "
			if *body.Pinned {
				what = "Couldn't pin the backup: "
			}
			writeBackupStoreError(w, err, what)
			return
		}
		writeJSON(w, map[string]interface{}{"success": true, "pinned": *body.Pinned})
	case http.MethodDelete:
		sw, err := r.backups.Delete(req.Context(), name)
		if err != nil {
			writeBackupStoreError(w, err, "Couldn't delete the backup: ")
			return
		}
		out := map[string]interface{}{"success": true, "message": "Backup deleted successfully"}
		if w := sweepWarning(sw, "The backup was deleted", "it"); w != "" {
			out["warning"] = w
		}
		writeJSON(w, out)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// sweepFailedWhy is why the sweep couldn't run, and what HOPS does next, after "HOPS couldn't clear out the picture
// files it no longer needs (<when>): ".
const sweepFailedWhy = "it couldn't read or change its list of pictures. It tries again at the next clean-up, and at the latest within a day"

// sweepFactNotice is the admin's notice for what the picture sweep couldn't do (phase 3.6c): sticky, it goes when a
// sweep works. It shows on every Settings page, so it says where to go and what to click, never "below" (review S6,
// B10); the count is in the page's number style.
func sweepFactNotice(f store.BackupFacts) (notice, bool) {
	sw := f.Sweep
	if sw == nil {
		return notice{}, false
	}
	at := time.UnixMilli(sw.At)
	words := store.MomentMark // the page puts the moment there
	n := notice{ID: noticeBackupPrefix + ProblemPictureSweep, Level: "warning", Sticky: true, Link: backupsPageLink}
	switch {
	case sw.Failed != "":
		n.Text = "HOPS couldn't clear out the picture files it no longer needs (" + words + "): " + sweepFailedWhy + "."
	case len(sw.NotRemoved) == 0:
		return notice{}, false
	default:
		what, it := "A picture file", "it"
		if c := len(sw.NotRemoved); c > 1 {
			what, it = counted.Text(c)+" picture files", "them"
		}
		n.Text = what + " HOPS no longer needs couldn't be deleted (" + words + "): " + sw.NotRemoved[0].Why +
			". Once that is put right, delete " + it + " on Settings › Backups: click Delete leftover pictures."
	}
	return withMoment(n, at), true
}

// sweepAdvice is why the sweep couldn't delete a picture file, and what to do (the page shows it on Settings ›
// Backups, above the leftover pictures and their Delete leftover pictures).
func sweepAdvice(why string) string {
	return why + ". Once that is put right, click Delete leftover pictures below"
}

// sweepWarning says what the picture sweep after deleting backups couldn't do ("" when it finished). lead is
// what was done ("The backup was deleted", "The 3 backups were deleted"); only is "it" or "they".
func sweepWarning(sw *store.Swept, lead, only string) string {
	switch {
	case sw == nil:
		return ""
	case sw.Failed != nil:
		return lead + ", but HOPS couldn't then remove the pictures only " + only + " needed: it couldn't read or change its " +
			"list of pictures. It tries again at the next clean-up, and at the latest within a day."
	case len(sw.NotRemoved) > 0:
		return fmt.Sprintf("%s, but HOPS couldn't delete %s only %s needed: %s.", lead,
			counted.Words(len(sw.NotRemoved), "picture file", "picture files"), only, sweepAdvice(sw.NotRemoved[0].Why))
	}
	return ""
}

// handleBackupLeftover deletes leftover files: DELETE /api/backups/leftover {"kind": "backup-file", "name":
// "..."} for one backup file, or {"kind": "picture-file", "names": [...]} for picture files, in one request (a Pi
// Zero with hundreds of them must not take hundreds of requests). Only files HOPS has no row for; anything else is
// refused, or (for pictures) counted as already gone.
func (r *Router) handleBackupLeftover(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodGet {
		if req.URL.Query().Get("kind") == store.LeftoverOldFile {
			r.downloadOldPicture(w, req)
			return
		}
		r.downloadBackupLeftover(w, req)
		return
	}
	if req.Method != http.MethodDelete {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Kind  string   `json:"kind"`
		Name  string   `json:"name"`
		Names []string `json:"names"`
	}
	if ae := decodeBody(w, req, maxLeftoverBodyBytes, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	switch body.Kind {
	case store.LeftoverBackupFile:
		err := r.backups.DeleteBackupFileWithNoRow(req.Context(), body.Name)
		switch {
		case errors.Is(err, store.ErrNoLeftover), errors.Is(err, store.ErrNotABackupName):
			writeJSONError(w, leftoverGoneText, http.StatusNotFound)
		case err != nil:
			logRaw("backups: couldn't delete a leftover file", err)
			// The store's words are the whole answer, one lead (review 3.6e-h J4): "Couldn't delete the file: why, …".
			writeJSONError(w, storePlain(err), http.StatusInternalServerError)
		default:
			writeJSON(w, map[string]interface{}{"success": true})
		}
	case store.LeftoverPictureFile:
		if len(body.Names) == 0 || len(body.Names) > maxLeftoverNames {
			writeDevRefusal(w, fmt.Sprintf("Name the picture files to delete: {\"names\": [...]}, at most %d.", maxLeftoverNames), http.StatusBadRequest)
			return
		}
		// Never while a backup file HOPS has no details of may need them (a page opened before it was put there).
		switch wait, err := r.backups.LeftoverPicturesWait(req.Context(), len(body.Names)); {
		case err != nil:
			logRaw("backups: couldn't tell whether a backup file needs the leftover pictures", err)
			writeJSONError(w, "Nothing was deleted: "+storePlain(err), http.StatusInternalServerError)
			return
		case wait != "":
			writeJSONError(w, wait, http.StatusConflict)
			return
		}
		out := store.LeftoversDeleted{Failed: []store.LeftoverNotDeleted{}}
		for _, name := range body.Names {
			err := r.backups.DeletePictureFileWithNoRow(req.Context(), name)
			switch {
			case err == nil:
				out.Deleted++
			case errors.Is(err, store.ErrNoLeftover):
				out.Gone++
			default:
				logRaw("backups: couldn't delete a leftover picture file", err)
				out.Failed = append(out.Failed, store.LeftoverNotDeleted{Name: name, Why: store.LeftoverWhy(err)})
			}
		}
		writeJSON(w, out)
	case store.LeftoverOldFile:
		err := r.backups.DeleteOldFile(req.Context(), body.Name)
		switch {
		case errors.Is(err, store.ErrOldFolderNotEmpty):
			writeJSONError(w, oldFolderNotEmptyText, http.StatusConflict)
		case errors.Is(err, store.ErrOldFolderUnreachable):
			logRaw("backups: couldn't reach the old folder of an old file", err)
			writeJSONError(w, store.OldFolderUnreachableAnswer(err, false), http.StatusConflict)
		case errors.Is(err, store.ErrNoLeftover):
			writeJSONError(w, leftoverGoneText, http.StatusNotFound)
		case err != nil:
			logRaw("backups: couldn't delete an old file", err)
			// The store's words are the whole answer, one lead, as Download's (review 3.6e-h J4): why, the file still
			// there, what to check (the data folder, or the folder a linked old folder points to) and the row's button.
			writeJSONError(w, storePlain(err), http.StatusInternalServerError)
		default:
			writeJSON(w, map[string]interface{}{"success": true})
		}
	default:
		writeDevRefusal(w, "Say which kind of leftover file to delete: \"backup-file\", \"picture-file\" or \"old-file\".", http.StatusBadRequest)
	}
}

// downloadBackupLeftover serves GET /api/backups/leftover?name=…: a backup file HOPS has no row for, as it is in
// the backups folder, so it can be added back with Add a backup from a file (3.6b review S3). This HOPS scrubs every backup
// it makes, but a .db file an older HOPS made may still hold the old scrambled password and sign-ins; adding it to HOPS
// removes them.
func (r *Router) downloadBackupLeftover(w http.ResponseWriter, req *http.Request) {
	name := req.URL.Query().Get("name")
	path, saved, err := r.backups.BackupFileWithNoRow(req.Context(), name)
	switch {
	case errors.Is(err, store.ErrNoLeftover), errors.Is(err, store.ErrNotABackupName):
		writeJSONError(w, "That file is no longer in the backups folder, or HOPS lists it now. Reload the page.", http.StatusNotFound)
		return
	case err != nil:
		logRaw("backups: couldn't find a leftover backup file", err)
		writeJSONError(w, "Couldn't download the file: "+storePlain(err), http.StatusInternalServerError)
		return
	}
	f, err := os.Open(path) // #nosec G304 -- a backup file's name, checked against the backups' pattern, in the backups folder
	if err != nil {
		logRaw("backups: couldn't open a leftover backup file", err)
		writeJSONError(w, plainFailureNext("Couldn't download the file", err, "Reload the page and try again."), http.StatusInternalServerError)
		return
	}
	defer func() { _ = f.Close() }() // only read
	fi, err := f.Stat()
	if err != nil {
		logRaw("backups: couldn't read a leftover backup file's size", err)
		writeJSONError(w, plainFailureNext("Couldn't download the file", err, "Reload the page and try again."), http.StatusInternalServerError)
		return
	}
	allowLongTransfer(w, fi.Size()) // as a backup's own download
	ext := "db"
	if strings.HasSuffix(name, ".gz") {
		ext = "db.gz"
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+hopstime.DownloadName("backup file", ext, saved, true, "")+`"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, req, "", saved, f)
}

// downloadOldPicture serves GET /api/backups/leftover?kind=old-file&name=…: an old picture file that may be the only
// copy, as it is in HOPS's data folder, so it can be added again with Upload icons or Upload backgrounds (review 3.6e
// fixes G9). Only a listed old picture file, read through the same checks as its Delete (store.OpenOldPicture). Named
// after its picture's name where HOPS knows it, else its own name (hopstime.OldPictureDownload, the browser's
// oldFileDownloadName; owner, 2026-12-10, review 3.6e-g H1, 3.6e-h J1).
func (r *Router) downloadOldPicture(w http.ResponseWriter, req *http.Request) {
	name := req.URL.Query().Get("name")
	f, _, ext, pictureName, err := r.backups.OpenOldPicture(req.Context(), name)
	switch {
	case errors.Is(err, store.ErrNoLeftover):
		writeJSONError(w, oldPictureGoneText, http.StatusNotFound)
		return
	case errors.Is(err, store.ErrOldFolderUnreachable):
		logRaw("backups: couldn't reach the old folder of an old picture", err)
		writeJSONError(w, store.OldFolderUnreachableAnswer(err, true), http.StatusConflict)
		return
	case err != nil:
		logRaw("backups: couldn't read an old picture file", err)
		// The store's words are the whole answer, one lead (review 3.6e-g H2): "Couldn't download the file: why, so
		// nothing was downloaded. What to do."
		writeJSONError(w, storePlain(err), http.StatusInternalServerError)
		return
	}
	defer func() { _ = f.Close() }() // only read
	info, err := f.Stat()
	if err != nil {
		logRaw("backups: couldn't read an old picture file", err)
		writeJSONError(w, plainFailureNext("Couldn't download the file", err, "Reload the page and try again."), http.StatusInternalServerError)
		return
	}
	allowLongTransfer(w, info.Size()) // as a backup's own download
	// Its picture's name, or its own: the one exception to the download namer (owner, 2026-12-10, review 3.6e-g H1,
	// 3.6e-h J1), said safely for the header whatever its letters (mime.FormatMediaType quotes it, or encodes it as RFC
	// 2231 asks).
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
		"filename": hopstime.OldPictureDownload(pictureName, path.Base(name), ext)}))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, req, "", info.ModTime(), f)
}

// oldPictureGoneText: the old picture file to download isn't one HOPS lists any more (the page reads the list again).
const oldPictureGoneText = "That file isn't in HOPS's data folder any more, or isn't a picture HOPS can download, so " +
	"nothing was downloaded. The list below is up to date."

// leftoverGoneText: the leftover file to delete is already gone, or HOPS uses it now (the page reads the list again).
const leftoverGoneText = "That file is already gone, or HOPS uses it now, so nothing was deleted. The list below is up to date."

// oldFolderNotEmptyText: an old folder listed as empty now has something in it, so HOPS left it (review 3.6e fixes G6);
// the page reads the list again, which lists its files one by one. The page says it of the folder, by its name.
const oldFolderNotEmptyText = "Couldn't delete the folder: it now has files in it, so HOPS left it as it was. The list below " +
	"is up to date: its files are listed one by one."

// The bounds of one request deleting picture files nothing uses.
const (
	maxLeftoverNames     = 100000
	maxLeftoverBodyBytes = 8 << 20
)

// noDownloadFile leads why a backup's download failed.
const noDownloadFile = "Couldn't make the backup file to download"

// backupDownload is the last download of a backup: ended is closed once its file is built (built: missing are the
// pictures it is without), or couldn't be (failed: why, as the download itself answered). Kept in memory only, until the
// page's question after it is answered.
type backupDownload struct {
	ended   chan struct{}
	built   bool
	missing []string
	failed  string
}

// downloadEnded is how the last download of the backup name ended, once (none: there was none): it waits for one still
// being built.
func (r *Router) downloadEnded(ctx context.Context, name string) (none backupDownload) {
	v, ok := r.backupDownloads.Load(name)
	if !ok {
		return none
	}
	d := v.(*backupDownload)
	select {
	case <-d.ended:
		r.backupDownloads.CompareAndDelete(name, d)
		return *d
	case <-ctx.Done(): // the page has gone
		return none
	}
}

func (r *Router) handleDownloadBackupTables(w http.ResponseWriter, req *http.Request, name string) {
	damagedText := "This backup is damaged and can't be downloaded. It is marked in the list on Settings › Backups; delete it there."
	if req.URL.Query().Get("images") == "1" {
		// The page asks this once it has started the download itself, a link, whose own answer it never sees: how that
		// download ended is said here, in words. The pictures are read again only when HOPS knows of no download.
		if b, berr := r.backups.ByName(req.Context(), name); berr == nil && b.DamagedAt != 0 {
			writeJSONError(w, damagedText, http.StatusUnprocessableEntity)
			return
		}
		d := r.downloadEnded(req.Context(), name)
		allowLongTransfer(w, 0) // a big backup may have taken longer to build than an answer is given
		if d.failed != "" {
			writeJSONError(w, d.failed, http.StatusUnprocessableEntity)
			return
		}
		missing := d.missing
		if !d.built {
			var err error
			if missing, err = r.backups.MissingPictures(req.Context(), name); err != nil {
				writeBackupStoreError(w, err, "Couldn't check the backup's pictures: ")
				return
			}
		}
		if missing == nil {
			missing = []string{}
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, store.BackupPicturesPlan{Missing: missing})
		return
	}
	// Named by the one namer with the backup's made time to the second, in the HOPS time zone, so the file matches
	// its row (owner 2026-12-05); the page's link names it the same way (backupDownloadName).
	b, err := r.backups.ByName(req.Context(), name)
	if err != nil {
		writeBackupStoreError(w, err, noDownloadFile+": ")
		return
	}
	d := &backupDownload{ended: make(chan struct{})}
	r.backupDownloads.Store(name, d)
	ended := sync.OnceFunc(func() { close(d.ended) })
	defer ended()
	fail := func(words string, status int) {
		if req.Context().Err() == nil { // stopped by the reader: nothing failed
			d.failed = words
		}
		writeJSONError(w, words, status)
	}
	archive := hopstime.DownloadName("backup", "zip", time.UnixMilli(b.MadeAt), true, "")
	path, missing, done, err := r.backups.BuildArchive(req.Context(), name)
	if err != nil {
		var dmg *store.DamagedBackup
		if errors.As(err, &dmg) {
			slog.Error("backup download failed: the backup is damaged", "component", "backup", "name", name, "error", err)
			fail(damagedText, http.StatusUnprocessableEntity)
			return
		}
		if errors.Is(err, store.ErrNoBackup) { // deleted this moment: the page's question says so itself
			writeBackupStoreError(w, err, noDownloadFile+": ")
			return
		}
		logRaw(noDownloadFile, err)
		msg := storePlain(err)
		if !strings.HasPrefix(msg, "Couldn't ") { // the store's words may already lead with what failed: one lead, never two
			msg = noDownloadFile + ": " + msg
		}
		fail(msg, http.StatusInternalServerError)
		return
	}
	defer done()
	f, err := os.Open(path)
	if err != nil {
		logRaw(noDownloadFile, err)
		fail(plainFailure(noDownloadFile, err), http.StatusInternalServerError)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		logRaw(noDownloadFile, err)
		fail(plainFailure(noDownloadFile, err), http.StatusInternalServerError)
		return
	}
	d.built, d.missing = true, missing
	ended()
	allowLongTransfer(w, fi.Size()) // a big backup over a slow link must not be cut off by the write timeout
	slog.Info("backup downloaded", "component", "backup", "name", name, "as", archive)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+archive+`"`)
	w.Header().Set("Cache-Control", "no-store")
	// The whole archive is on disk and its length is sent: a transfer cut short is a failed download in the
	// browser, never a short file passed off as whole.
	w.Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
	http.ServeContent(w, req, archive, fi.ModTime(), f)
}

func (r *Router) handleUploadBackupTables(w http.ResponseWriter, req *http.Request) {
	file, _, ok := r.readLimitedUpload(w, req, uploadBackup)
	if !ok {
		return
	}
	defer file.Close()
	// One limit, the whole file's: a picture inside a backup is never refused for its size (owner, 2026-12-08).
	res, err := r.backups.AddFromFile(req.Context(), file, store.UploadLimits{
		Total:     int64(r.settings.Int(uploadBackup.key)),
		SizeWords: formatMB,
	})
	if err != nil {
		var dup *store.DuplicateBackup
		if errors.As(err, &dup) {
			slog.Warn("uploaded backup refused: HOPS already has it", "component", "backup", "existing", dup.Existing.FileName)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			b := dup.Existing
			writeJSONBody(w, store.BackupAlreadyHad{Error: dup.Error() + ".", Status: http.StatusConflict, Existing: backupNamed(b)})
			return
		}
		var nu *store.NotUsableBackup
		if errors.As(err, &nu) {
			slog.Warn("uploaded backup refused", "component", "backup", "error", err)
			writeJSONError(w, "This file can't be used as a backup: "+nu.Why+". Nothing was stored.", http.StatusUnprocessableEntity)
			return
		}
		slog.Error("failed to store uploaded backup", "component", "backup", "error", err)
		writeJSONError(w, "Couldn't store the uploaded backup: "+storePlain(err), http.StatusInternalServerError)
		return
	}
	out := store.BackupAdded{Success: true, Name: res.Backup.FileName, Images: res.Pictures,
		MadeAtUnknown: res.MadeAtUnknown, Message: "Backup uploaded. It is listed with the others; restore it from there when you want to."}
	// Pictures it couldn't bring (a bare database holds none): kept without them, and said (owner "a", 2026-12-08).
	out.Warning = store.AddedWarning(res)
	writeJSON(w, out)
}

func (r *Router) handleBackupCleanupTables(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		plan, err := r.backups.Plan(req.Context())
		if err != nil {
			logRaw("backups: couldn't plan the clean-up", err)
			writeJSONError(w, "Couldn't work out which old backups can be deleted: "+storePlain(err), http.StatusInternalServerError)
			return
		}
		if plan.Held {
			writeJSONError(w, cleanupHeldText(nil), http.StatusConflict)
			return
		}
		keep := r.backups.Keep()
		out := store.BackupCleanupPlan{Deletions: []store.BackupDeletion{}, Retention: store.BackupRetention{Count: keep.Count,
			Unusable: unusableWordsIf(keep.Unusable, keep.Count)}}
		why := fmt.Sprintf("older than your newest %s backups that aren't pinned", counted.Text(keep.Count))
		for _, b := range plan.Delete {
			out.Deletions = append(out.Deletions, backupDeletion(b, why))
		}
		if n, size, perr := r.backups.PicturesOnlyFor(req.Context(), plan.Delete); perr != nil {
			logRaw("backups: couldn't count the pictures a clean-up would delete", perr)
			out.PicturesError = sentenceOrEmpty(storePlain(perr))
		} else {
			out.Pictures, out.PicturesBytes = n, size
		}
		writeJSON(w, out)
	case http.MethodPost:
		var body struct {
			Names []string `json:"names"`
		}
		if ae := decodeBody(w, req, maxSmallBodyBytes, &body); ae != nil {
			writeAPIError(w, ae)
			return
		}
		if body.Names == nil {
			body.Names = []string{}
		}
		done, err := r.backups.CleanupConfirmed(req.Context(), body.Names)
		if errors.Is(err, store.ErrCleanupWhileDamaged) {
			writeJSONError(w, cleanupHeldText(err), http.StatusConflict)
			return
		}
		out := store.BackupCleanupDone{Deleted: []string{}}
		if done != nil {
			if done.Deleted != nil {
				out.Deleted = done.Deleted
			}
			out.Pictures = len(done.PicturesRemoved)
			lead := "The backup was deleted"
			only := "it"
			if len(done.Deleted) != 1 {
				lead, only = "The "+counted.Text(len(done.Deleted))+" backups were deleted", "they"
			}
			out.Warning = sweepWarning(done.Swept, lead, only)
		}
		if err != nil {
			logRaw("backups: some old backups couldn't be deleted", err)
			out.Error = "Some old backups couldn't be deleted: " + storePlain(err)
			if done != nil {
				out.Failed = notDeleted(done.Failed)
			}
		}
		writeJSON(w, out)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// backupNamed is backup b as the page names it: by its time and what made it.
func backupNamed(b store.Backup) store.BackupNamed {
	return store.BackupNamed{Name: b.FileName, CreatedAt: hopstime.MillisText(b.MadeAt), MadeAtUnknown: b.MadeAtUnknown, Reason: b.Reason,
		UpgradeTo: b.UpgradeTo, BeforeChange: b.BeforeChange}
}

// backupDeletion is backup b in the clean-up's plan, deleted for why.
func backupDeletion(b store.Backup, why string) store.BackupDeletion {
	return store.BackupDeletion{Name: b.FileName, Why: why, Reason: b.Reason, UpgradeTo: b.UpgradeTo,
		BeforeChange: b.BeforeChange, CreatedAt: hopstime.MillisText(b.MadeAt), MadeAtUnknown: b.MadeAtUnknown, Size: b.Bytes}
}

// notDeleted is each backup a clean-up couldn't delete, as the page names it.
func notDeleted(failed []store.RotationFailure) []store.BackupNotDeleted {
	out := make([]store.BackupNotDeleted, len(failed))
	for i, f := range failed {
		out[i] = store.BackupNotDeleted{CreatedAt: hopstime.MillisText(f.MadeAt), MadeAtUnknown: f.MadeAtUnknown, Reason: f.Reason,
			UpgradeTo: f.UpgradeTo, BeforeChange: f.BeforeChange, Why: f.Why}
	}
	return out
}

// handleRestoreBackupTables stages the restore of the backup name (store.BackupService.StageRestore) and restarts
// HOPS, which applies it before it opens its database (cmd/hops, store.ApplyRestore). It replaces every
// dashboard, so it is refused while any is being edited; refused, nothing changes and the answer says why.
func (r *Router) handleRestoreBackupTables(w http.ResponseWriter, req *http.Request, name string) {
	if le := r.anyEditLeaseRefusal("Nothing was restored: ", leaseTokenOf(req)); le != nil {
		writeAPIError(w, le)
		return
	}
	hash, ok := restorePasswordHash(w, req)
	if !ok {
		return
	}
	st, err := r.backups.StageRestore(req.Context(), name, hash)
	if err != nil {
		var sbe *store.SafetyBackupFailed
		var dmg *store.DamagedBackup
		var nu *store.NotUsableBackup
		slog.Error("restore refused", "component", "backup", "name", name, "error", err)
		switch {
		case errors.As(err, &sbe):
			writeJSONError(w, safetyBackupRefusal(sbe.Err), http.StatusInternalServerError)
		case errors.Is(err, store.ErrRestoreNeedsPassword):
			writeJSONError(w, restorePasswordText, http.StatusBadRequest)
		case errors.Is(err, store.ErrRestoreBeingStaged):
			writeJSONError(w, restoreBeingStagedText, http.StatusConflict)
		case errors.As(err, &dmg):
			writeJSONError(w, "This backup is damaged and can't be restored, so nothing was restored. It is marked in the list "+
				"on Settings › Backups; delete it there.", http.StatusUnprocessableEntity)
		case errors.As(err, &nu):
			writeJSONError(w, "This backup can't be restored: "+sentence(nu.Why)+" Nothing was restored.", http.StatusUnprocessableEntity)
		case errors.Is(err, store.ErrNotABackupName), errors.Is(err, store.ErrNoBackup):
			writeBackupStoreError(w, err, "")
		default:
			// One lead, then the store's reason as its own sentence (3.6b browser review S4).
			logRaw("Couldn't restore the backup", err)
			writeJSONError(w, "Couldn't restore the backup: "+storePlain(err)+" Nothing was restored.", http.StatusInternalServerError)
		}
		return
	}
	// A damaged database kept aside instead of the safety backup (st.DamagedCopy) is listed on Settings › Backups,
	// and the restore's carry raises its notice once the restore is applied (store "damaged-before-restore").
	answer := map[string]interface{}{
		"success":    true,
		"restarting": true,
		// This start's boot id: the page waits for /api/health to answer with another (the restart that applies it).
		"bootId":  r.bootID,
		"message": "Restoring the backup: the server is restarting to apply it — it should be back in a few seconds. Everyone is signed out: sign in again once HOPS is back.",
	}
	if st.OldForm != "" {
		// Converted at the start, which may fetch the pictures it used from other addresses (3.6b review S7):
		// the page says it can take longer, and waits longer.
		answer["olderBackup"] = true
	}
	writeJSON(w, answer)
	// Applied at the next start, before the database is opened. Shut down 1 s after the answer is sent; HOPS
	// starts itself again (main.go), or the service manager does.
	go func() {
		time.Sleep(1 * time.Second)
		slog.Info("triggering shutdown after backup restore", "component", "backup", "name", name)
		r.RequestShutdown()
	}()
}

// restoreBeingStagedText answers a restore asked for while another is being got ready (Task 5.A5b, pen test B3).
const restoreBeingStagedText = "Another restore is being got ready, so this one wasn't started and nothing was restored. " +
	"Wait a few seconds: HOPS restarts by itself once that restore is ready. If it doesn't, try again."

// safetyBackupRefusal words a restore refused because its safety backup couldn't be made, with the backup's own
// cause and what to do (3.6b browser review S5).
func safetyBackupRefusal(err error) string {
	const lead = "Couldn't take a safety backup first, so nothing was restored"
	if advice, ok := store.BackupMakeAdvice(err); ok {
		inner := err // the store's failure says only its plain words: the cause is read from the error it wraps
		for next := errors.Unwrap(inner); next != nil; next = errors.Unwrap(inner) {
			inner = next
		}
		if c := plainerr.Cause(inner); c != "" {
			return lead + ": " + c + ". " + advice + ", then try again."
		}
		return lead + ". " + advice + ", then try again."
	}
	return lead + ". " + storePlain(err)
}

// handlePendingRestoreTables: DELETE cancels the restore waiting for HOPS to restart.
func (r *Router) handlePendingRestoreTables(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodDelete {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.backups.DiscardPendingRestore(); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, "No restore is waiting for HOPS to restart. Reload the page.", http.StatusNotFound)
			return
		}
		writePlainError(w, http.StatusInternalServerError, "Couldn't cancel the restore", err)
		return
	}
	writeJSON(w, map[string]interface{}{"success": true, "message": "The staged restore was discarded; nothing will be restored."})
}

// handleDamagedCopyTables serves a copy of a damaged database kept aside (?name=): GET downloads it scrubbed (or,
// with raw=1, as it is, after the page has said what it holds), DELETE deletes it.
func (r *Router) handleDamagedCopyTables(w http.ResponseWriter, req *http.Request) {
	name := req.URL.Query().Get("name")
	refuse := func(err error) { // the page says which download or delete it was
		if errors.Is(err, store.ErrNoDamagedCopy) {
			writeJSONError(w, "That damaged copy is no longer there. Reload the page.", http.StatusNotFound)
			return
		}
		slog.Error("backups: a damaged copy's download or delete failed", "component", "api", "name", name, "error", err, "detail", storeDetail(err))
		writeJSONError(w, storePlain(err), http.StatusInternalServerError)
	}
	switch req.Method {
	case http.MethodGet:
		files, err := r.backups.DamagedCopyFiles(name)
		if err != nil {
			refuse(err)
			return
		}
		if req.URL.Query().Get("raw") == "1" {
			slog.Warn("downloading a damaged copy as it is (it holds sign-in records and secret keys)", "component", "backup", "name", name)
			sendZip(w, damagedCopyDownloadName(files[0], true), files, name)
			return
		}
		// One scrub per download: its 409 is the page's "can't scrub" answer, which then asks before ?raw=1.
		scrubbed, drop, err := r.backups.ScrubbedDamagedCopy(req.Context(), name)
		var damage *store.DamageStopsScrub
		if err != nil && !errors.As(err, &damage) {
			refuse(err)
			return
		}
		if err != nil {
			slog.Warn("a damaged copy can't be scrubbed for download", "component", "backup", "name", name, "error", err)
			writeJSONError(w, "The damage stops HOPS from taking the sign-ins and secret keys out of this copy, so it wasn't downloaded. Reload the page and click "+dbcheck.DownloadButton+" on its row again to get it as it is.", http.StatusConflict)
			return
		}
		defer drop()
		sendZip(w, damagedCopyDownloadName(files[0], false), []string{scrubbed}, name)
	case http.MethodDelete:
		if err := r.backups.DeleteDamagedCopy(name); err != nil {
			var fl *store.Failure
			if errors.Is(err, store.ErrNoDamagedCopy) || errors.As(err, &fl) {
				refuse(err)
				return
			}
			writePlainError(w, http.StatusInternalServerError, "Couldn't delete the damaged copy", err)
			return
		}
		writeJSON(w, map[string]interface{}{"success": true})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// ProblemNoBackups is the listing's own problem when it is empty, which is suspect because HOPS takes a backup at
// every start and before every change (Task 162, L2). Not stored: it is worked out again with every listing.
const ProblemNoBackups = "no-backups"

// startupBackupSlow is how long the start-up backup may take before the Backups page says since when
// it has been running, and where to look.
const startupBackupSlow = 5 * time.Minute

// startupBackupLate: the start-up backup began at since and, at now (both HOPS's own clock), has taken
// longer than startupBackupSlow.
func startupBackupLate(since, now time.Time) bool { return now.Sub(since) > startupBackupSlow }

// cleanupHeldText is why Clean up now deletes nothing now (review M1, N6):
// the database is damaged (the only hold since Task 172).
func cleanupHeldText(error) string {
	return "Nothing was deleted: HOPS's database is damaged, so it keeps every older backup (one of them may be the copy you need). " +
		"Restore a recent backup first: in the list below, click " + dbcheck.RestoreButton + " on the row of the one you want."
}

// backupNameFromPath takes the {name} of /api/backups/{name}. A name with
// any further path is refused here; the name itself is checked strictly by
// the backup service.
func backupNameFromPath(p string) (string, bool) {
	name := strings.TrimPrefix(p, "/api/backups/")
	if name == "" || strings.ContainsAny(name, "/\\\x00") {
		return "", false
	}
	return name, true
}

// restorePasswordText is the refusal of a restore without a usable new admin
// password (Task 187).
var restorePasswordText = fmt.Sprintf("Choose a new admin password of %d to %d characters (fewer if it has accents or emoji) in the Restore dialog. Nothing was restored.",
	auth.MinPasswordLength, auth.MaxPasswordBytes)

// restorePasswordHash is the hash of the new admin password the Restore dialog gave (Task 187: a backup never
// holds one, so the restored HOPS takes this one); "" when none was given (the restore then refuses, saying so).
// ok false: the answer is written.
func restorePasswordHash(w http.ResponseWriter, req *http.Request) (hash string, ok bool) {
	var body struct {
		Password string `json:"password"`
	}
	if req.ContentLength != 0 {
		if ae := decodeBody(w, req, maxSmallBodyBytes, &body); ae != nil {
			writeAPIError(w, ae)
			return "", false
		}
	}
	if body.Password == "" {
		return "", true
	}
	h, herr := auth.HashNewPassword(body.Password)
	if errors.Is(herr, auth.ErrPasswordTooShort) || errors.Is(herr, auth.ErrPasswordTooLong) {
		writeJSONError(w, restorePasswordText, http.StatusBadRequest)
		return "", false
	}
	if herr != nil {
		writePlainError(w, http.StatusInternalServerError, "Couldn't set the new admin password, so nothing was restored", herr)
		return "", false
	}
	return h, true
}

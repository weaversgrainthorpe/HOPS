package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// handleBackups serves GET /api/backups (the list, plus any backup problem
// the admin must see) and POST /api/backups (a manual backup).

// startupBackupSlow is how long the start-up backup may take before the Backups page says since when
// it has been running, and where to look.
const startupBackupSlow = 5 * time.Minute

// startupBackupLate: the start-up backup began at since and, at now (both HOPS's own clock), has taken
// longer than startupBackupSlow.
func startupBackupLate(since, now time.Time) bool { return now.Sub(since) > startupBackupSlow }

func (r *Router) handleBackups(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		backups, listing, err := r.backupManager.ListBackupsChecked()
		if err != nil {
			slog.Error("failed to list backups", "component", "backup", "error", err)
			writeJSONError(w, plainFailure("Couldn't list the backups", err), http.StatusInternalServerError)
			return
		}
		problems := r.backupManager.Problems()
		if problems == nil {
			problems = []database.BackupProblem{}
		}
		pending, pendingSince := r.backupManager.StartupBackupPending()
		problems = append(problems, listingProblems(backups, listing, problems, pending, time.Now())...)
		resp := map[string]interface{}{
			"backups":   backups,
			"problems":  problems,
			"retention": r.backupManager.Retention(),
			// A restore staged but not yet applied (the server hasn't restarted).
			"pendingRestore": r.backupManager.PendingRestore(),
			// The start-up backup is still being made: an empty list says so, never "no backups".
			"startupPending": pending,
			// How this HOPS runs, so the page names the real way to restart it by hand.
			"runtime": restartRuntime(),
		}
		if pending {
			resp["startupPendingSince"] = hopstime.Stamp(pendingSince)
			// Late is the server's to say: its own start and its own now, never the browser's
			// clock against the server's (tenet 13).
			if startupBackupLate(pendingSince, time.Now()) {
				resp["startupPendingLate"] = true
			}
		}
		// Clean up now shows only when it would delete something (Task 187):
		// how many backups it would delete now. One that can't be worked out
		// isn't sent, and the page shows the button (its preview says why).
		if r.backupManager.CleanupHeld() != nil {
			resp["cleanupDeletes"] = 0 // damaged: no clean-up deletes anything (the damage notice says so)
		} else if plan, perr := r.backupManager.PlanCleanup(); perr == nil {
			resp["cleanupDeletes"] = len(plan)
		} else {
			logRaw("backups: couldn't work out what Clean up now would delete", perr)
		}
		// Damaged copies kept aside before a restore (Task 169): never hidden,
		// and a folder that can't be read is said, never shown as none.
		if dc, err := r.backupManager.ListDamagedCopies(); err != nil {
			logRaw("backups: can't list the damaged copies", err)
			resp["damagedCopiesError"] = plainFailure("Couldn't look for copies of a damaged database kept in HOPS's data folder", err)
		} else {
			resp["damagedCopies"] = dc
		}
		// Deleted images kept for older backups; an unreadable attic
		// is said, never shown as empty.
		if u, err := r.backupManager.AtticUsage(); err != nil {
			logRaw("backups: can't read the attic", err, "dir", r.backupManager.AtticDir())
			resp["atticError"] = plainFailure("Couldn't read the folder of deleted pictures kept for older backups", err)
		} else {
			resp["attic"] = u
		}
		if n, err := r.backupManager.AtticUnknownCount(); err != nil {
			logRaw("backups: can't count the unknown images", err)
			resp["atticUnknownError"] = plainFailure("Couldn't count the leftover pictures (HOPS's list of deleted pictures can't be read)", err)
		} else {
			resp["atticUnknown"] = n
		}
		writeJSON(w, resp)

	case http.MethodPost:
		var reqData struct {
			Reason string `json:"reason"`
		}
		// An empty or unreadable body is a plain manual backup.
		_ = json.NewDecoder(http.MaxBytesReader(w, req.Body, maxSmallBodyBytes)).Decode(&reqData)
		reason, err := database.SanitizeManualReason(reqData.Reason)
		if err != nil {
			writeDevRefusal(w, "Invalid backup reason: "+err.Error(), http.StatusBadRequest)
			return
		}

		made, err := r.backupManager.CreateBackupResult(r.db, reason)
		backupPath := made.Path
		var damaged *database.DamagedError
		if errors.As(err, &damaged) {
			// Refused on purpose (Task 169): what to do, in the dialog; what the check found, in the log (review R26-3).
			slog.Warn("no backup made: the database is damaged", "component", "backup", "detail", damaged.Reason)
			writeJSONError(w, damagedBackupText(), http.StatusConflict)
			return
		}
		if err != nil {
			slog.Error("failed to create backup", "component", "backup", "error", err)
			writeJSONError(w, plainFailure("Couldn't create the backup", err), http.StatusInternalServerError)
			return
		}

		resp := map[string]interface{}{
			"success": true,
			"path":    backupPath,
			"message": "Backup created successfully",
		}
		// Made while the file couldn't be checked (owner, S2): the answer says so.
		if made.Unchecked {
			resp["unchecked"] = true
		}
		writeJSON(w, resp)

	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// cleanupHeldText is why Clean up now deletes nothing now (review M1, N6):
// the database is damaged (the only hold since Task 172).
func cleanupHeldText(error) string {
	return "Nothing was deleted: HOPS's database is damaged, so it keeps every older backup (one of them may be the copy you need). " +
		"Restore a recent backup first: in the list below, click " + database.RestoreButton + " on the row of the one you want."
}

// backupNameFromPath takes the {name} of /api/backups/{name}. A name with
// any further path is refused here; the name itself is validated strictly
// by the backup manager (database.ValidateBackupName).
func backupNameFromPath(p string) (string, bool) {
	name := strings.TrimPrefix(p, "/api/backups/")
	if name == "" || strings.ContainsAny(name, "/\\\x00") {
		return "", false
	}
	return name, true
}

// writeBackupNameError maps a name/lookup error to 400/404, else 500 with msg
// (logging the raw error, unless the caller already did: logged).
func writeBackupNameError(w http.ResponseWriter, err error, msg string, logged ...bool) {
	switch {
	case errors.Is(err, database.ErrInvalidBackupName):
		writeJSONError(w, "That isn't the name of a backup. Reload the page and pick one from the list.", http.StatusBadRequest)
	case errors.Is(err, database.ErrBackupNotFound):
		writeJSONError(w, "That backup is no longer there. Reload the page.", http.StatusNotFound)
	default:
		if len(logged) == 0 || !logged[0] {
			logRaw(strings.TrimRight(msg, ": "), err)
		}
		writeJSONError(w, plainFailure(msg, err), http.StatusInternalServerError)
	}
}

// handleBackupActions handles, for /api/backups/{name}:
//
//	GET    → download the backup
//	POST   → RESTORE it (see the note in setupRoutes)
//	PATCH  → pin or unpin it ({"pinned": true|false}, Task 187)
//	DELETE → delete it
//
// and two sentinels that are never valid backup names:
//
//	GET/POST /api/backups/cleanup → preview / confirmed "Clean up now"
//	POST     /api/backups/upload  → store an uploaded backup (not restored)
//	DELETE   /api/backups/pending-restore → discard a staged restore
func (r *Router) handleBackupActions(w http.ResponseWriter, req *http.Request) {
	backupName, ok := backupNameFromPath(req.URL.Path)
	if !ok {
		writeJSONError(w, "That isn't the name of a backup. Reload the page and pick one from the list.", http.StatusBadRequest)
		return
	}
	switch backupName {
	case "pending-restore":
		if req.Method != http.MethodDelete {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := r.backupManager.DiscardPendingRestore(); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				writeJSONError(w, "No restore is waiting for HOPS to restart. Reload the page.", http.StatusNotFound)
				return
			}
			writePlainError(w, http.StatusInternalServerError, "Couldn't cancel the restore", err)
			return
		}
		writeJSON(w, map[string]interface{}{"success": true, "message": "The staged restore was discarded; nothing will be restored."})
		return
	case "cleanup":
		r.handleBackupCleanup(w, req)
		return
	case "check":
		r.handleDatabaseCheck(w, req)
		return
	case "damaged-copy":
		r.handleDamagedCopy(w, req)
		return
	case "attic-unknown":
		r.handleAtticUnknown(w, req)
		return
	case "upload":
		if req.Method != http.MethodPost {
			writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.handleUploadBackup(w, req)
		return
	}

	switch req.Method {
	case http.MethodGet:
		r.handleDownloadBackup(w, req, backupName)

	case http.MethodPost:
		r.handleRestoreBackup(w, req, backupName)

	case http.MethodPatch:
		r.handlePinBackup(w, req, backupName)

	case http.MethodDelete:
		if err := r.backupManager.DeleteBackup(backupName); err != nil {
			slog.Error("failed to delete backup", "component", "backup", "name", backupName, "error", err)
			writeBackupNameError(w, err, "Couldn't delete the backup: ")
			return
		}
		writeJSON(w, map[string]interface{}{
			"success": true,
			"message": "Backup deleted successfully",
		})

	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handlePinBackup pins or unpins a backup (Task 187): a pinned backup is kept
// until the admin deletes it and doesn't count towards Number of backups kept.
func (r *Router) handlePinBackup(w http.ResponseWriter, req *http.Request, name string) {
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
	if err := r.backupManager.SetPinned(name, *body.Pinned); err != nil {
		what := "Couldn't unpin the backup: "
		if *body.Pinned {
			what = "Couldn't pin the backup: "
		}
		writeBackupNameError(w, err, what)
		return
	}
	writeJSON(w, map[string]interface{}{"success": true, "pinned": *body.Pinned})
}

// damagedRefusal is THE refusal of a damaged backup ("restored" or
// "downloaded"), in the row's own words, saying it is marked in the list only
// when it was (review 2, R2-2, R2-3).
func damagedRefusal(verb string, e *database.DamagedBackupError) string {
	text := "This backup is damaged and can't be " + verb
	if verb == "restored" {
		text += ", so nothing was restored"
	}
	if e.Marked {
		return text + ". It is marked in the list on Settings › Backups; delete it there."
	}
	return text + ". HOPS couldn't mark it in the list (" + plainerr.Reason(e.MarkErr) + "); delete it on Settings › Backups."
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

// handleRestoreBackup stages a restore (database.BackupManager.RestoreBackup)
// and restarts the server so it is applied before the database is opened.
// It is refused, with nothing changed, when the backup is not a HOPS
// database or the safety backup of the current data cannot be taken.
func (r *Router) handleRestoreBackup(w http.ResponseWriter, req *http.Request, backupName string) {
	if r.oldDocWriteRefused(w) {
		return // the new tables hold the dashboards: a restore is the store's since phase 3.6b (backups_tables.go)
	}
	// It replaces every dashboard: refused while any is being edited.
	if le := r.anyEditLeaseRefusal("Nothing was restored: ", leaseTokenOf(req)); le != nil {
		writeAPIError(w, le)
		return
	}
	hash, ok := restorePasswordHash(w, req)
	if !ok {
		return
	}
	err := r.backupManager.RestoreBackup(r.db, backupName, hash)
	if errors.Is(err, database.ErrRestoreNeedsPassword) {
		writeJSONError(w, restorePasswordText, http.StatusBadRequest)
		return
	}
	if err != nil {
		slog.Error("restore refused", "component", "backup", "name", backupName, "error", err)
		var sbe *database.SafetyBackupError
		var ibe *database.InvalidBackupError
		var dbe *database.DamagedBackupError
		switch {
		case errors.As(err, &sbe):
			writeJSONError(w, plainFailure("Couldn't take a safety backup first, so nothing was restored", sbe.Err), http.StatusInternalServerError)
		case errors.As(err, &dbe):
			writeJSONError(w, damagedRefusal("restored", dbe), http.StatusUnprocessableEntity)
		case errors.As(err, &ibe):
			writeJSONError(w, "This backup can't be restored ("+ibe.Reason+"), so nothing was restored."+checkRefusedNext(err, true), http.StatusUnprocessableEntity)
		default:
			writeBackupNameError(w, err, "Couldn't restore the backup, so nothing was restored: ", true) // logged above
		}
		return
	}

	writeJSON(w, map[string]interface{}{
		"success":    true,
		"restarting": true,
		// This start's boot id: the page waits for /api/health to answer with another (the restart that applies it).
		"bootId":  r.bootID,
		"message": "Restoring the backup: the server is restarting to apply it — it should be back in a few seconds. Everyone is signed out: sign in again once HOPS is back.",
	})

	// The restore is applied on the next start (main.go, before the DB is
	// opened). Shut down gracefully 1 s after the response flushes; the
	// service manager (systemd / docker compose / launchd) restarts the
	// process. Documented requirement: Restart=on-failure or similar.
	go func() {
		time.Sleep(1 * time.Second)
		slog.Info("triggering shutdown after backup restore",
			"component", "backup", "name", backupName)
		r.RequestShutdown()
	}()
}

// handleDownloadBackup serves a backup as one archive: the
// database, every uploaded image it refers to, and a manifest with SHA-256s.
// The archive is built completely before anything is sent. The name is
// strictly validated (no separators, no "..", regular files only), so the
// archive name is also a safe download filename.
//
// GET /api/backups/{name}?images=1 instead answers which images the archive
// will hold and which are missing, so the UI can warn.
func (r *Router) handleDownloadBackup(w http.ResponseWriter, req *http.Request, name string) {
	if req.URL.Query().Get("images") == "1" {
		plan, err := r.backupManager.PlanBackupImages(name)
		var dbe *database.DamagedBackupError
		if errors.As(err, &dbe) {
			writeJSONError(w, damagedRefusal("downloaded", dbe), http.StatusUnprocessableEntity)
			return
		}
		if err != nil {
			writeBackupNameError(w, err, "Couldn't check the backup's images: ")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, plan)
		return
	}
	f, man, done, err := r.backupManager.BuildBackupArchive(name)
	if err != nil {
		slog.Error("backup download failed", "component", "backup", "name", name, "error", err)
		var dbe *database.DamagedBackupError
		if errors.As(err, &dbe) {
			writeJSONError(w, damagedRefusal("downloaded", dbe), http.StatusUnprocessableEntity)
			return
		}
		writeBackupNameError(w, err, "Couldn't make the backup file to download: ")
		return
	}
	defer done()
	fi, err := f.Stat()
	if err != nil {
		writePlainError(w, http.StatusInternalServerError, "Couldn't make the backup file to download", err)
		return
	}
	// The one namer, with the backup's time to the second in the HOPS time zone (owner 2026-12-05).
	archive := hopstime.DownloadName("backup", "zip", man.BackupCreatedAt, true, "")
	if len(man.Missing) > 0 || len(man.Ambiguous) > 0 {
		slog.Warn("backup downloaded without some images it refers to", "component", "backup", "name", name,
			"missing", strings.Join(man.Missing, ", "), "ambiguous", strings.Join(man.Ambiguous, ", "))
		w.Header().Set("X-HOPS-Missing-Images", strconv.Itoa(len(man.Missing)+len(man.Ambiguous)))
	}
	// A big backup over a slow link must not be cut off by the global write timeout.
	allowLongTransfer(w, fi.Size())
	slog.Info("backup downloaded", "component", "backup", "name", archive, "files", len(man.Files))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+archive+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, req, archive, fi.ModTime(), f)
}

// handleUploadBackup stores an uploaded backup as a new "…_uploaded" backup:
// a HOPS backup archive (.zip: manifest, paths, sizes and SHA-256s checked,
// images staged with it) or a legacy plain database (accepted with a
// warning). It is validated (SQLite, HOPS tables) and never restored here:
// the admin restores it like any other backup.
func (r *Router) handleUploadBackup(w http.ResponseWriter, req *http.Request) {
	file, _, ok := r.readLimitedUpload(w, req, uploadBackup)
	if !ok {
		return
	}
	defer file.Close()
	// Pictures inside a backup have their own limit (archivedPictureLimit),
	// not the one-at-a-time upload settings; one that is still too big, or
	// not usable, is left out and named below, never sinking the backup.
	res, err := r.backupManager.StoreUpload(file, database.UploadCaps{
		Total:      int64(r.settings.Int(uploadBackup.key)),
		PerImage:   r.archivedPictureLimit("backgrounds"),
		ImageLimit: r.archivedPictureLimit,
		Process:    processArchiveImage,
	})
	if err != nil {
		var ibe *database.InvalidBackupError
		if errors.As(err, &ibe) {
			slog.Warn("uploaded backup refused", "component", "backup", "error", err)
			writeJSONError(w, "This file can't be used as a backup: "+ibe.Reason+". Nothing was stored."+checkRefusedNext(err, false), http.StatusUnprocessableEntity)
			return
		}
		slog.Error("failed to store uploaded backup", "component", "backup", "error", err)
		writeJSONError(w, plainFailure("Couldn't store the uploaded backup", err), http.StatusInternalServerError)
		return
	}
	out := map[string]interface{}{
		"success": true,
		"name":    res.Name,
		"images":  res.Images,
		"missing": res.Missing,
		"skipped": res.Skipped,
		"message": "Backup uploaded. It is listed with the others; restore it from there when you want to.",
	}
	// How the backups now stand against Number of backups kept (Task 174):
	// HOPS's own count after the add, with the planner Clean up now uses. One
	// that can't be made is said (countError), never guessed.
	if cnt, cerr := r.backupManager.CountAgainstNumber(); cerr != nil {
		logRaw("backups: couldn't count the backups after an add", cerr)
		out["countError"] = plainFailure("Couldn't count the backups", cerr)
	} else {
		out["count"] = cnt
	}
	var warnings []string
	switch {
	case res.Legacy:
		warnings = append(warnings, database.LegacyUploadWarning)
	case len(res.Missing) > 0:
		warnings = append(warnings, fmt.Sprintf("This backup was made without %s it uses (%s); they will show as broken after a restore", counted.Words(len(res.Missing), "picture", "pictures"), strings.Join(res.Missing, ", ")))
	}
	if len(res.Skipped) > 0 {
		warnings = append(warnings, fmt.Sprintf("%s in this backup %s left out, and will show as broken after a restore: %s", counted.Words(len(res.Skipped), "picture", "pictures"), map[bool]string{true: "was", false: "were"}[len(res.Skipped) == 1], strings.Join(res.Skipped, "; ")))
	}
	if len(warnings) > 0 {
		out["warning"] = strings.Join(warnings, ". ")
	}
	writeJSON(w, out)
}

// handleBackupCleanup serves "Clean up now": GET returns exactly what the
// retention rules would delete now, and why; POST {"names": [...]} deletes
// those of the confirmed names that the rules still delete (re-planned, so
// nothing outside the rules is ever deleted).
func (r *Router) handleBackupCleanup(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		// Held (damaged): no preview of deletions that won't happen (review N6).
		if held := r.backupManager.CleanupHeld(); held != nil {
			writeJSONError(w, cleanupHeldText(held), http.StatusConflict)
			return
		}
		plan, err := r.backupManager.PlanCleanup()
		if err != nil {
			writePlainError(w, http.StatusInternalServerError, "Couldn't work out which old backups can be deleted", err)
			return
		}
		if plan == nil {
			plan = []database.RetentionDeletion{}
		}
		out := map[string]interface{}{"deletions": plan, "retention": r.backupManager.Retention()}
		// The deleted pictures that go with them (Task 187); one that can't be
		// worked out is said, never shown as none.
		names := make([]string, 0, len(plan))
		for _, d := range plan {
			names = append(names, d.Name)
		}
		if freed, ferr := r.backupManager.PicturesFreedBy(names); ferr != nil {
			logRaw("backups: couldn't work out which deleted pictures go with the clean-up", ferr)
			out["picturesError"] = plainFailure("Couldn't work out which pictures you deleted go with these backups", ferr)
		} else {
			out["pictures"] = freed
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
		deleted, err := r.backupManager.CleanupConfirmed(body.Names)
		if errors.Is(err, database.ErrCleanupWhileDamaged) {
			writeJSONError(w, cleanupHeldText(err), http.StatusConflict)
			return
		}
		if deleted == nil {
			deleted = []string{}
		}
		if err != nil {
			logRaw("backups: some old backups couldn't be deleted", err)
			writeJSON(w, map[string]interface{}{"deleted": deleted, "error": plainFailure("Some old backups couldn't be deleted", err)})
			return
		}
		writeJSON(w, map[string]interface{}{"deleted": deleted})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleAtticUnknown serves "Clean up unknown images":
// GET lists the attic versions no name could be matched to (after an index
// rebuild) and why HOPS keeps them by itself; POST {"ids": [...]} deletes
// those of the confirmed ids that are still unknown (re-checked; a version a
// backup's record names is never deleted).
func (r *Router) handleAtticUnknown(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		prev, err := r.backupManager.PreviewUnknownCleanup()
		if err != nil {
			writePlainError(w, http.StatusInternalServerError, "Couldn't work out which leftover pictures can be deleted", err)
			return
		}
		writeJSON(w, prev)
	case http.MethodPost:
		var body struct {
			IDs []string `json:"ids"`
		}
		if ae := decodeBody(w, req, maxSmallBodyBytes, &body); ae != nil {
			writeAPIError(w, ae)
			return
		}
		deleted, err := r.backupManager.CleanUpUnknown(body.IDs)
		if deleted == nil {
			deleted = []string{}
		}
		if err != nil {
			slog.Error("clean up unknown images", "component", "backup", "error", err)
			writeJSON(w, map[string]interface{}{"deleted": deleted, "error": plainFailure("Some leftover pictures couldn't be deleted", err)})
			return
		}
		slog.Info("cleaned up unknown images", "component", "backup", "deleted", len(deleted))
		writeJSON(w, map[string]interface{}{"deleted": deleted})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// Problems the listing itself shows (Task 162, L1/L2): backup files left out
// because they couldn't be read, and an empty list, which is suspect because
// HOPS takes a backup at every start and before every save. Not stored: they
// are read again with every listing.
const (
	ProblemBackupsUnreadable = "backups-unreadable"
	ProblemNoBackups         = "no-backups"
)

// dataFolderHow says where the data folder is shown, for every "check the folder" message.
const dataFolderHow = "About HOPS (" + plainerr.AboutButtonWhere + ") shows where the data folder is"

func listingProblems(backups []database.BackupInfo, listing database.BackupListing, known []database.BackupProblem, startupPending bool, now time.Time) []database.BackupProblem {
	var out []database.BackupProblem
	if n := len(listing.Unreadable); n > 0 {
		what := "1 backup file couldn't be read, so it isn't listed: "
		if n > 1 {
			what = counted.Text(n) + " backup files couldn't be read, so they aren't listed: "
		}
		out = append(out, database.BackupProblem{Kind: ProblemBackupsUnreadable, At: now,
			Reason: what + strings.Join(listing.Unreadable, ", ") + ". Check that HOPS can read its backups folder, in its data folder (" + dataFolderHow + ")."})
	}
	// While the start-up backup is still being made, the page says so instead (startupPending).
	if len(backups) == 0 && len(listing.Unreadable) == 0 && !startupPending {
		for _, p := range known {
			if p.Kind == database.ProblemBackupFailed {
				return out // a failed backup is already said, with its reason
			}
		}
		reason := "There are no backups, though HOPS takes one every time it starts and before every save. If you didn't delete them all, check that its backups folder is still in its data folder (" + dataFolderHow + "). Create backup, above, makes one now."
		if listing.FolderMissing {
			reason = "HOPS's backups folder is missing from its data folder, so there are no backups (" + dataFolderHow + "). Create backup, above, makes the folder again with a new backup."
		}
		out = append(out, database.BackupProblem{Kind: ProblemNoBackups, At: now, Reason: reason})
	}
	return out
}

// checkRefusedNext is what to do after a restore's or an upload's refusal when the backup's dashboards fail HOPS's own
// check (a fault in HOPS, which the refusal's own log line names): where to report it and where the details are, and for
// a restore, to choose another backup; "" for any other refusal (review 3.6c list r18, R18-4).
func checkRefusedNext(err error, restore bool) string {
	var ve *configdoc.VerifyError
	switch {
	case !errors.As(err, &ve):
		return ""
	case restore:
		return " Choose another backup to restore, and please report this one in " + plainerr.ReportWhere + ". " + plainerr.LogsHaveReason + "."
	}
	return " Please report it in " + plainerr.ReportWhere + ". " + plainerr.LogsHaveReason + "."
}

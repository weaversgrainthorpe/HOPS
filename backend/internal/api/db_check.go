package api

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The parts of Check database and its damaged copies the tables' check (db_check_tables.go) and Settings › Backups
// (backups_tables.go) share: how long a start waits for its check, a damaged copy's download, and the keys renewed
// after a factory reset kept one aside.

// startCheckWait is how long start-up waits for the start check before
// serving pages (the rule: no more than ~2 s on a Pi Zero). A check still
// running after it carries on, and its notice arrives when it is done.
var startCheckWait = 2 * time.Second

// damagedCopyDownloadName is a damaged copy's download name (the one namer, hopstime.DownloadName), with the time it
// was kept (its file's), as the page lists it: the browser's damagedCopyDownloadName gives the same.
func damagedCopyDownloadName(file string, asItIs bool) string {
	what := "damaged copy"
	if filepath.Base(file) == "hops.db"+restoreswap.FailedRestoreSuffix {
		what = "restore that failed" // the backup's unpacked file a failed restore set aside (3.6b review S2)
	}
	if asItIs {
		what += " as it is"
	}
	at := time.Now()
	if fi, err := os.Stat(file); err == nil {
		at = fi.ModTime()
	} else {
		logRaw("backups: couldn't read when a damaged copy was kept; its download is named with now", err, "file", filepath.Base(file))
	}
	return hopstime.DownloadName(what, "zip", at, true, "")
}

// sendZip sends files as the .zip archive, the first one named name inside
// it and the others (its WAL, or a set-aside restore's journal) name with their own ending. One it can't send to the
// end is a failed download (stopDownload), never a short .zip that passes for a whole one.
func sendZip(w http.ResponseWriter, archive string, files []string, name string) {
	var size int64
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil { // one that can't be read stops the download below
			size += fi.Size()
		}
	}
	allowLongTransfer(w, size) // as a backup's own download
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+archive+`"`)
	w.Header().Set("Cache-Control", "no-store")
	// The answer starts before the first read: one that fails is then an answer cut off, never HOPS out of reach.
	if err := http.NewResponseController(w).Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		stopDownload("backup", fmt.Errorf("a damaged copy (%s): %w", name, err))
	}
	zw := zip.NewWriter(w)
	for i, f := range files {
		inside := name
		if i > 0 {
			inside = name + strings.TrimPrefix(f, files[0])
		}
		if err := addFileToZip(zw, f, inside); err != nil {
			stopDownload("backup", fmt.Errorf("a damaged copy (%s): %w", name, err))
		}
	}
	if err := zw.Close(); err != nil {
		stopDownload("backup", fmt.Errorf("the end of a damaged copy (%s): %w", name, err))
	}
}

// addFileToZip adds the file at path to zw as inside.
func addFileToZip(zw *zip.Writer, path, inside string) error {
	f, err := os.Open(path) // #nosec G304 -- a damaged copy's path, from a name checked against its strict pattern in the data folder
	if err != nil {
		return err
	}
	defer f.Close() // #nosec G104 -- read-only file; nothing to lose on close
	out, err := zw.Create(inside)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, f)
	return err
}

// renewKeysAfterDamagedCopy replaces the live server keys (the CSRF key and
// the helper-update key) and ends every sign-in, so the damaged copy just kept
// aside holds only ones that no longer work, and says so in the reset's answer. Paired
// HOPS helpers don't use these keys (they keep working); an update line copied
// before now carries an update key made with the old one.
// It returns what the factory reset's answer says, in plain words, and whether the keys were made afresh.
func (r *Router) renewKeysAfterDamagedCopy() (string, bool) {
	// The keys and sign-ins are the store's (hops.db's server_secrets and sessions), which the damaged copy holds too.
	if err := r.keys.RenewSecretsAndSignOut(); err != nil {
		slog.Error("couldn't replace the server keys and sign everyone out after keeping a damaged copy", "component", "auth", "error", err)
		return "Factory reset done. HOPS kept a copy of the old, damaged database (Settings › Backups lists it), but it couldn't make new secret keys " +
			"and sign everyone out, so that copy " + store.DamagedCopyKeysStillWork + ". " + plainerr.LogsHaveReason + ".", false
	}
	r.csrfKeyMu.Lock()
	r.csrfKey = nil
	r.csrfKeyMu.Unlock()
	r.helperKeyMu.Lock()
	r.helperKey = nil
	r.helperKeyMu.Unlock()
	return "Factory reset done. Everyone was signed out and HOPS made new secret keys, because the old database was damaged (a copy of it is listed in " +
		"Settings › Backups). Sign in again. Paired HOPS helpers keep working; an update command for a helper copied before now no longer works: get a new one on " +
		"Settings › HOPS helpers (Manage › Update the helper on that computer's row).", true
}

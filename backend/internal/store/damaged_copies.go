package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
)

// Copies of a damaged database kept aside (plan phase 3.6b): a restore asked for while HOPS's database is
// damaged can't take a safety backup of it (a backup of a damaged database would be damaged too), so the
// database is copied as it is to hops.db.damaged-<UTC time> beside it (keepDamagedCopy) and the restore goes
// on. Settings › Backups lists each copy with Download and Delete; HOPS never deletes one by itself. They are
// never a backup HOPS restores.
//
// A restore that couldn't be applied at a start leaves the backup's unpacked file set aside as hops.db.restore-failed
// (with its journal or write-ahead log, if it had one). It is listed the same way, with Download and Delete (3.6b
// review S2); the next restore that fails replaces it.

// KeptDamagedCopy is one copy kept aside.
type KeptDamagedCopy struct {
	Name string
	// Bytes: the copy and its write-ahead log.
	Bytes int64
	// KeptAt: when it was kept: its name's time (UTC, ending in Z), or, for a copy an older release named in its
	// computer's clock (no Z), the file's saved date.
	KeptAt time.Time
	// RestoreFailed: the backup's unpacked file a restore that failed at a start set aside, not a damaged database.
	RestoreFailed bool
}

// ErrNoDamagedCopy: no damaged copy by that name (or not a damaged copy's name).
var ErrNoDamagedCopy = errors.New("no such damaged copy")

// damagedCopyNotLookedAt: HOPS couldn't look for a damaged copy, which is never "it is no longer there".
const damagedCopyNotLookedAt = "HOPS couldn't look for it in its data folder. " + plainerr.DataFolderCheckSentence + ", then reload the page"

// DamageStopsScrub: the damage stops HOPS from taking the sign-ins and secret keys out of a damaged copy. Only then does
// the page offer the copy as it is; any other failure to make its download is a *Failure.
type DamageStopsScrub struct{ Err error }

func (e *DamageStopsScrub) Error() string { return "the damage stopped the scrub: " + e.Err.Error() }
func (e *DamageStopsScrub) Unwrap() error { return e.Err }

var damagedCopyName = regexp.MustCompile(`^(` + regexp.QuoteMeta(liveDBName+backupname.DamagedCopyPrefix) +
	`\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}Z?(-\d+)?|` + regexp.QuoteMeta(restoreFailedName) + `)$`)

// restoreFailedName is the file a restore that failed at a start set aside (restoreswap.FailedRestoreSuffix).
const restoreFailedName = liveDBName + restoreswap.FailedRestoreSuffix

// copyCompanions are the files that may sit beside a kept copy: a damaged copy's write-ahead log; the set-aside
// restore's journal too.
func copyCompanions(name string) []string {
	if name == restoreFailedName {
		return []string{"-journal", "-wal"}
	}
	return []string{"-wal"}
}

// damagedCopyKeptAt is when the copy name (its file fi) was kept, in ms: the UTC time its name carries, else the
// file's saved date (backupSavedDate).
func damagedCopyKeptAt(name string, fi fs.FileInfo) int64 {
	stamp := strings.TrimPrefix(name, liveDBName+backupname.DamagedCopyPrefix)
	if i := strings.LastIndex(stamp, "Z-"); i >= 0 {
		stamp = stamp[:i+1] // a second copy in the same second: "…Z-2"
	}
	if ms, ok := hopstime.ParseFileStamp(stamp); ok {
		return ms
	}
	return backupSavedDate(fi)
}

// DamagedCopies lists the copies kept aside in the data folder, newest first. A data folder that can't be read
// is an error, never "none".
func (s *BackupService) DamagedCopies() ([]KeptDamagedCopy, error) {
	entries, err := os.ReadDir(s.dataDir)
	if err != nil {
		return nil, err
	}
	out := []KeptDamagedCopy{}
	for _, e := range entries {
		if !damagedCopyName.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			return nil, err
		}
		size := fi.Size()
		for _, suf := range copyCompanions(e.Name()) {
			if wi, err := os.Lstat(filepath.Join(s.dataDir, e.Name()+suf)); err == nil {
				size += wi.Size()
			}
		}
		out = append(out, KeptDamagedCopy{Name: e.Name(), Bytes: size, KeptAt: time.UnixMilli(damagedCopyKeptAt(e.Name(), fi)).UTC(),
			RestoreFailed: e.Name() == restoreFailedName})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// DamagedCopyFiles are the files of the damaged copy name: the copy, then its companions it has (copyCompanions).
func (s *BackupService) DamagedCopyFiles(name string) ([]string, error) {
	if !damagedCopyName.MatchString(name) {
		return nil, ErrNoDamagedCopy
	}
	p := filepath.Join(s.dataDir, name)
	var files []string
	for _, f := range append([]string{""}, copyCompanions(name)...) {
		fi, err := os.Lstat(p + f)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, failure(damagedCopyNotLookedAt, "looking for the damaged copy "+name+f, err)
		}
		switch {
		case err == nil && fi.Mode().IsRegular():
			files = append(files, p+f)
		case f == "":
			return nil, ErrNoDamagedCopy
		}
	}
	return files, nil
}

// DeleteDamagedCopy deletes the damaged copy name (its write-ahead log first, so a failure never leaves a log
// without its copy).
func (s *BackupService) DeleteDamagedCopy(name string) error {
	files, err := s.DamagedCopyFiles(name)
	if err != nil {
		return err
	}
	for i := len(files) - 1; i >= 0; i-- {
		if err := os.Remove(files[i]); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("deleting the damaged copy: %w", err)
		}
	}
	slog.Info("deleted a damaged copy", "component", "backup", "name", name)
	return nil
}

// ScrubbedDamagedCopy is a temporary copy of the damaged copy name, scrubbed as every backup is (no sign-ins, no
// secret keys), and what removes it. A *DamageStopsScrub: the page then offers the copy as it is, only after saying
// what it holds. Any other error: HOPS couldn't look for the copy, or make its scrubbed one (no room, say).
func (s *BackupService) ScrubbedDamagedCopy(ctx context.Context, name string) (string, func(), error) {
	files, err := s.DamagedCopyFiles(name)
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(s.Dir(), 0o700); err != nil {
		return "", nil, failure(downloadNotMade, "making the backups folder", err)
	}
	work, err := os.MkdirTemp(s.Dir(), archiveTempPrefix+"*.tmp") // swept at the next start (SweepBackupTemps)
	if err != nil {
		return "", nil, failure(downloadNotMade, "making a folder for the damaged copy's scrubbed copy", err)
	}
	drop := func() {
		if err := os.RemoveAll(work); err != nil {
			slog.Error("couldn't remove a damaged copy's scrubbed copy; it is removed at the next start", "component", "backup",
				"folder", work, "error", err)
		}
	}
	tmp := filepath.Join(work, "copy.db")
	for i, f := range files {
		dst := tmp
		if i > 0 {
			dst = tmp + strings.TrimPrefix(f, files[0]) // its companion's own ending: -journal or -wal
		}
		if err := copyTo(f, dst); err != nil {
			drop()
			return "", nil, failure(downloadNotMade, "copying the damaged copy", err)
		}
	}
	if _, err := scrubAnyForm(ctx, tmp); err != nil {
		drop()
		return "", nil, scrubStopped(err)
	}
	return tmp, drop, nil
}

// scrubStopped is err, a damaged copy's scrub that failed, as what stopped it: the damage, unless its cause is one the
// damage can't make (a full disk, a file HOPS may not use, a download the reader stopped).
func scrubStopped(err error) error {
	cause := err // a store failure's own words say only the plain part: the cause is read from what it wraps
	for next := errors.Unwrap(cause); next != nil; next = errors.Unwrap(cause) {
		cause = next
	}
	if plainerr.Cause(cause) != "" || errors.Is(err, context.Canceled) {
		return failure(downloadNotMade, "scrubbing the damaged copy", cause)
	}
	return &DamageStopsScrub{Err: err}
}

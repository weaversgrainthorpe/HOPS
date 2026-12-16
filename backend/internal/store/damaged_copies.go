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
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, ErrNoDamagedCopy
	}
	files := []string{p}
	for _, suf := range copyCompanions(name) {
		if wi, err := os.Lstat(p + suf); err == nil && wi.Mode().IsRegular() {
			files = append(files, p+suf)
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
// secret keys), and what removes it. An error: the damage stopped the scrub (or a copy failed); the page then
// offers the copy as it is only after saying what it holds.
func (s *BackupService) ScrubbedDamagedCopy(ctx context.Context, name string) (string, func(), error) {
	files, err := s.DamagedCopyFiles(name)
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(s.Dir(), 0o700); err != nil {
		return "", nil, err
	}
	work, err := os.MkdirTemp(s.Dir(), archiveTempPrefix+"*.tmp") // swept at the next start (SweepBackupTemps)
	if err != nil {
		return "", nil, err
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
			return "", nil, err
		}
	}
	if _, err := scrubAnyForm(ctx, tmp); err != nil {
		drop()
		return "", nil, err
	}
	return tmp, drop, nil
}

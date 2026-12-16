package database

import (
	"compress/gzip"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
	"io"
	"log/slog"
	"os"
	"strings"
)

// Compressed backups (Task 187, owner 2026-11-27: "Yes (Recommended)"): every
// new backup is stored gzip-compressed (Go's own compress/gzip), as
// "….db.gz", about a sixth of the size. Older ".db" backups are still listed,
// restored, downloaded and checked as they are. SQLite opens only a real
// file, so every place that reads a compressed backup unpacks it first to a
// temporary file in the backups folder (never anywhere else), removed
// afterwards whatever happens; a leftover one (a crash) is swept at the next
// start (its name starts with scrubTempPrefix).

// CompressedSuffix ends the name of a compressed backup.
const CompressedSuffix = backupname.CompressedSuffix

// isCompressedBackup reports whether the backup name (or path) is compressed.
func isCompressedBackup(name string) bool { return strings.HasSuffix(name, CompressedSuffix) }

// isBackupFileName reports whether name ends as a backup does (".db" or ".db.gz").
func isBackupFileName(name string) bool {
	return strings.HasSuffix(name, BackupSuffix) || isCompressedBackup(name)
}

// backupStem is a backup's name without ".db" or ".db.gz".
func backupStem(name string) string {
	if isCompressedBackup(name) {
		return strings.TrimSuffix(name, CompressedSuffix)
	}
	return strings.TrimSuffix(name, BackupSuffix)
}

// gzipFile writes src, compressed, to dst (created, owner-only), synced to the
// disk. On an error dst may be left: the caller removes it. A variable so tests
// can make it fail.
var gzipFile = func(src, dst string) error {
	in, err := os.Open(src) // #nosec G304 -- a server-chosen temp path in the backups folder, never user input
	if err != nil {
		return err
	}
	defer in.Close()                                                       // #nosec G104 -- read-only handle; nothing to lose on close
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- a server-chosen path in the backups folder
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(out)
	if _, err := io.Copy(zw, in); err != nil {
		out.Close() // #nosec G104 -- error path; the copy's error is returned
		return err
	}
	if err := zw.Close(); err != nil {
		out.Close() // #nosec G104 -- error path; the compressor's error is returned
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close() // #nosec G104 -- error path; the sync's error is returned
		return err
	}
	return out.Close()
}

// UnpackError: a compressed backup's own bytes are damaged (not gzip, cut
// short, or its checksum doesn't match), as against a failure to read or
// write the files (which is "couldn't check", never "damaged").
type UnpackError struct{ Err error }

func (e *UnpackError) Error() string { return "the compressed backup is damaged: " + e.Err.Error() }
func (e *UnpackError) Unwrap() error { return e.Err }

// gunzipFile writes src, unpacked, to dst (created, owner-only). The gzip
// checksum is checked at the end, so a damaged file is an *UnpackError, never
// a short copy. On an error dst may be left: the caller removes it.
func gunzipFile(src, dst string) error { return gunzipLimited(src, dst, 0) }

// errUnpacksTooBig: a compressed upload unpacks to more than its limit.
var errUnpacksTooBig = errors.New("it unpacks to more than the limit")

// gunzipLimited is gunzipFile that stops with errUnpacksTooBig once more than
// max bytes come out (max 0: no limit), so a small file that unpacks to a
// huge one (a "zip bomb") never fills the disk.
func gunzipLimited(src, dst string, max int64) error {
	in, err := os.Open(src) // #nosec G304 -- a validated backup path in the backups folder
	if err != nil {
		return err
	}
	defer in.Close() // #nosec G104 -- read-only handle; nothing to lose on close
	zr, err := gzip.NewReader(in)
	if err != nil {
		return &UnpackError{Err: err}
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) // #nosec G304 -- a server-chosen temp path in the backups folder
	if err != nil {
		return err
	}
	buf := make([]byte, 256<<10)
	var total int64
	for {
		n, rerr := zr.Read(buf)
		total += int64(n)
		if max > 0 && total > max {
			out.Close() // #nosec G104 -- error path; the refusal is returned
			return errUnpacksTooBig
		}
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close() // #nosec G104 -- error path; the write's error is returned
				return werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close() // #nosec G104 -- error path; the damage is returned
			return &UnpackError{Err: rerr}
		}
	}
	return out.Close()
}

// unpackBackupTo writes the backup at path to dst as a plain database: copied
// as it is (".db"), or unpacked (".db.gz"). A failure says which, in plain words.
func unpackBackupTo(path, dst string) error {
	if !isCompressedBackup(path) {
		return copyFile(path, dst)
	}
	if err := gunzipFile(path, dst); err != nil {
		return fmt.Errorf("the backup file couldn't be unpacked: %w", err)
	}
	return nil
}

// DamagedBackupError: a backup's own bytes are damaged, so it can't be
// restored or downloaded (Task 187 review F4). Marked says whether HOPS marked
// it damaged in the list; when it couldn't, MarkErr says why (review 2, R2-2),
// so the refusal never says "It is marked" when it isn't.
type DamagedBackupError struct {
	Marked  bool
	MarkErr error
	// Err is the technical cause, for the log only.
	Err error
}

func (e *DamagedBackupError) Error() string { return "this backup is damaged: " + e.Err.Error() }
func (e *DamagedBackupError) Unwrap() error { return e.Err }

// asDamaged turns a compressed backup's damaged bytes (an *UnpackError) into
// a *DamagedBackupError, and marks the backup damaged in the list, as Check
// database would. Any other error is returned as it is.
func (bm *BackupManager) asDamaged(name string, err error) error {
	var ue *UnpackError
	if !errors.As(err, &ue) {
		return err
	}
	out := &DamagedBackupError{Marked: true, Err: err}
	if merr := bm.markDamaged(name, true); merr != nil {
		slog.Error("a damaged backup couldn't be marked as damaged", "component", "backup", "name", name, "error", merr)
		out.Marked, out.MarkErr = false, merr
	}
	return out
}

// openBackupPlain gives the backup at path as a plain SQLite database that can
// be opened: the file itself for a ".db" backup, or a temporary unpacked copy
// in the backups folder for a ".db.gz" one. done removes the copy; it is
// always safe to call (and must be called).
func (bm *BackupManager) openBackupPlain(path string) (plain string, done func(), err error) {
	if !isCompressedBackup(path) {
		return path, func() {}, nil
	}
	if err := os.MkdirAll(bm.backupDir, 0o700); err != nil {
		return "", func() {}, err
	}
	f, err := os.CreateTemp(bm.backupDir, scrubTempPrefix+"unpack-*.tmp")
	if err != nil {
		return "", func() {}, fmt.Errorf("couldn't make room to unpack the backup: %w", err)
	}
	tmp := f.Name()
	remove := func() { os.Remove(tmp) } // #nosec G104 -- best-effort; a leftover temp is swept at start
	if err := f.Close(); err != nil {
		remove()
		return "", func() {}, err
	}
	if err := unpackBackupTo(path, tmp); err != nil {
		remove()
		return "", func() {}, err
	}
	return tmp, remove, nil
}

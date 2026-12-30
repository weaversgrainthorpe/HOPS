package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
)

// UnpackedPrefix starts the name of a backup unpacked by hand (Task 199, B2):
// "unpacked-hops-backup-….db" beside it. Its name doesn't start with
// backupname.Prefix, so Settings › Backups never lists it as a backup dated when
// it was unpacked (R3).
const UnpackedPrefix = "unpacked-"

// UnpackError: a compressed backup's own bytes are damaged (not gzip, cut
// short, or its checksum doesn't match), as against a failure to read or
// write the files (which is "couldn't check", never "damaged").
type UnpackError struct{ Err error }

func (e *UnpackError) Error() string { return "the compressed backup is damaged: " + e.Err.Error() }
func (e *UnpackError) Unwrap() error { return e.Err }

// UnpackBackupFile writes the compressed backup at src (a "….db.gz") beside
// it as a plain database ("unpacked-….db"), for putting a backup back by hand
// when HOPS can't start (`hops unpack-backup`, Task 187). check says whether the
// unpacked file is a backup HOPS can use, in either form (rework 3.6b: the
// store's check, as Settings › Backups checks one). own, when it isn't nil, gives the new file, still open, to the account
// that will use it. It never overwrites a file, and never writes through a link at either name;
// on any failure nothing is left behind. It returns the new file's path.
func UnpackBackupFile(src string, check func(path string) error, own func(made *os.File) error) (string, error) {
	if !strings.HasSuffix(src, backupname.CompressedSuffix) {
		return "", errors.New("this isn't a compressed backup (its name doesn't end in .db.gz); a .db backup can be copied as it is")
	}
	base := filepath.Base(src)
	dst := filepath.Join(filepath.Dir(src), UnpackedPrefix+base[:len(base)-len(".gz")])
	if _, err := os.Lstat(dst); err == nil {
		return "", fmt.Errorf("%s is already there, so nothing was changed", dst)
	}
	tmp := dst + ".unpack-tmp"
	// An earlier unpack that was stopped may have left its working file: it is HOPS's own, so it is replaced.
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := gunzipOwned(src, tmp, 0, own); err != nil {
		os.Remove(tmp) // #nosec G104 -- best-effort cleanup on an error path; the error is returned
		var dmg *damagedFile
		if errors.As(err, &dmg) {
			return "", &UnpackError{Err: dmg.err}
		}
		return "", err
	}
	if err := check(tmp); err != nil {
		os.Remove(tmp) // #nosec G104 -- best-effort cleanup on an error path; the error is returned
		return "", fmt.Errorf("the unpacked file isn't a sound HOPS database: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp) // #nosec G104 -- best-effort cleanup on an error path; the error is returned
		return "", err
	}
	return dst, nil
}

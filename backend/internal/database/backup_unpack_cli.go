package database

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// UnpackedPrefix starts the name of a backup unpacked by hand (Task 199, B2):
// "unpacked-hops-backup-….db" beside it. Its name doesn't start with
// BackupPrefix, so Settings › Backups never lists it as a backup dated when
// it was unpacked (R3).
const UnpackedPrefix = "unpacked-"

// UnpackBackupFile writes the compressed backup at src (a "….db.gz") beside
// it as a plain database ("unpacked-….db"), for putting a backup back by hand
// when HOPS can't start (`hops unpack-backup`, Task 187). check says whether the
// unpacked file is a backup HOPS can use, in either form (rework 3.6b: the
// store's check, as Settings › Backups checks one). It never overwrites a file;
// on any failure nothing is left behind. It returns the new file's path.
func UnpackBackupFile(src string, check func(path string) error) (string, error) {
	if !isCompressedBackup(src) {
		return "", errors.New("this isn't a compressed backup (its name doesn't end in .db.gz); a .db backup can be copied as it is")
	}
	base := filepath.Base(src)
	dst := filepath.Join(filepath.Dir(src), UnpackedPrefix+base[:len(base)-len(".gz")])
	if _, err := os.Lstat(dst); err == nil {
		return "", fmt.Errorf("%s is already there, so nothing was changed", dst)
	}
	tmp := dst + ".unpack-tmp"
	if err := gunzipFile(src, tmp); err != nil {
		os.Remove(tmp) // #nosec G104 -- best-effort cleanup on an error path; the error is returned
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

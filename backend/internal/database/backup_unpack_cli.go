package database

import (
	"errors"
	"fmt"
	"os"
)

// UnpackBackupFile writes the compressed backup at src (a "….db.gz") beside
// it as a plain database ("….db"), for putting a backup back by hand when
// HOPS can't start (`hops unpack-backup`, Task 187). It never overwrites a
// file; on any failure nothing is left behind. It returns the new file's path.
func UnpackBackupFile(src string) (string, error) {
	if !isCompressedBackup(src) {
		return "", errors.New("this isn't a compressed backup (its name doesn't end in .db.gz); a .db backup can be copied as it is")
	}
	dst := src[:len(src)-len(".gz")]
	if _, err := os.Lstat(dst); err == nil {
		return "", fmt.Errorf("%s is already there, so nothing was changed", dst)
	}
	tmp := dst + ".unpack-tmp"
	if err := gunzipFile(src, tmp); err != nil {
		os.Remove(tmp) // #nosec G104 -- best-effort cleanup on an error path; the error is returned
		return "", err
	}
	if err := validateHOPSFile(tmp, false); err != nil {
		os.Remove(tmp) // #nosec G104 -- best-effort cleanup on an error path; the error is returned
		return "", fmt.Errorf("the unpacked file isn't a sound HOPS database: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp) // #nosec G104 -- best-effort cleanup on an error path; the error is returned
		return "", err
	}
	return dst, nil
}

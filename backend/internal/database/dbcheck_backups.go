package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// PartBackups is Check database's fifth part (Task 187): every backup file is
// opened (unpacked first when compressed), given SQLite's quick check and
// checked for HOPS's tables. A damaged one is marked in the list ("This backup
// is damaged and can't be restored"), never counts towards Number of backups
// kept, and is never deleted by HOPS; a sound one loses any old mark. Only
// Check database runs it (the start check doesn't: it would slow every start).
const PartBackups = "backups"

// partBackupsWords names the part in a "couldn't check" sentence.
const partBackupsWords = "the backups"

// checkBackupFiles is the backups part. A backup deleted while the part runs
// is left out (not counted). One that couldn't be read or marked makes the
// part "couldn't check", naming it; the rest are still checked.
func (bm *BackupManager) checkBackupFiles(ctx context.Context) CheckPart {
	part := CheckPart{Part: PartBackups, State: PartOK}
	list, listing, err := bm.ListBackupsChecked()
	if err != nil {
		part.State, part.Reason = PartCouldnt, "HOPS couldn't list its backups: "+plainerr.Reason(err)
		return part
	}
	checked, damaged := 0, 0
	var couldnt []string
	// One whose details couldn't be read has no date to name it by.
	for range listing.Unreadable {
		couldnt = append(couldnt, "a backup file (its details couldn't be read)")
	}
	for _, b := range list {
		if ctx.Err() != nil {
			couldnt = append(couldnt, "the rest (the check was stopped)")
			break
		}
		bad, err := bm.checkOneBackup(b.Path)
		if errors.Is(err, os.ErrNotExist) {
			continue // deleted meanwhile
		}
		if err != nil {
			couldnt = append(couldnt, backupWords(b)+" ("+plainerr.Reason(err)+")")
			continue
		}
		checked++
		if err := bm.markDamaged(b.Name, bad); err != nil {
			couldnt = append(couldnt, backupWords(b)+" (its mark couldn't be saved: "+plainerr.Reason(err)+")")
		}
		if bad {
			damaged++
			slog.Warn("check: a backup file is damaged", "component", "backup", "name", b.Name)
		}
	}
	part.BackupsChecked = &checked
	part.Problems = damaged
	if damaged > 0 {
		part.State = PartProblems
	}
	if len(couldnt) > 0 {
		part.State = PartCouldnt
		part.Reason = fmt.Sprintf("HOPS couldn't check %d of the backups: %s", len(couldnt), joinWords(couldnt))
	}
	return part
}

// checkOneBackup reports whether the backup file at path is damaged. An error
// means it couldn't be checked (it couldn't be read, or there was no room to
// unpack it): never "damaged".
func (bm *BackupManager) checkOneBackup(path string) (damaged bool, err error) {
	f, err := os.Open(path) // #nosec G304 -- a listed backup in the backups folder
	if err != nil {
		return false, err
	}
	f.Close() // #nosec G104 -- read-only probe of readability
	plain, done, err := bm.openBackupPlain(path)
	defer done()
	var ue *UnpackError
	if errors.As(err, &ue) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	cerr := checkBackupPlain(plain)
	if cerr == nil {
		return false, nil
	}
	// A file that can't be opened or read (or went meanwhile) couldn't be
	// checked: that is never "damaged" (review F11).
	var ibe *InvalidBackupError
	if errors.Is(cerr, os.ErrNotExist) || errors.As(cerr, &ibe) && ibe.Reason == unreadableReason {
		return false, cerr
	}
	return true, nil
}

// checkBackupPlain checks an unpacked backup (a variable so tests can make it
// unreadable).
var checkBackupPlain = checkBackupFile

// backupWords names a backup in a check's words: "the backup from <when>" in
// the HOPS time zone, never its file name (review F11).
func backupWords(b BackupInfo) string { return "the backup from " + hopstime.Words(b.CreatedAt) }

// markDamaged writes or removes the damaged mark beside the backup name.
func (bm *BackupManager) markDamaged(name string, damaged bool) error {
	p := filepath.Join(bm.backupDir, name+damagedMarkSuffix)
	if damaged {
		return writePinMark(p)
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// joinWords lists items as "a", "a and b", "a, b and c".
func joinWords(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	out := items[0]
	for _, it := range items[1 : len(items)-1] {
		out += ", " + it
	}
	return out + " and " + items[len(items)-1]
}

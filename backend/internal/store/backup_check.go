package store

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// checkTempPrefix: a backup unpacked for Check database's backups part (swept at the next start: SweepBackupTemps).
const checkTempPrefix = ".checking-"

// checkBackupFiles is Check database's backups part on the new tables: every backup in the list has its file
// unpacked (when compressed) and checked as a restore checks it (SQLite's quick check, then that it is a HOPS backup
// this HOPS can read). A damaged one is marked in the list (it can't be restored or downloaded; HOPS never deletes
// it, tenet 9); a sound one loses an old mark. One that couldn't be checked (its file can't be read, no room to
// unpack it, the check was stopped) makes the part "couldn't check", naming it by when it was made and what made
// it; the rest are still checked. A backup deleted while the part runs is left out.
func (s *BackupService) checkBackupFiles(ctx context.Context) database.CheckPart {
	part := database.CheckPart{Part: database.PartBackups, State: database.PartOK}
	list, err := ListBackups(ctx, s.db)
	if err != nil {
		slog.Warn("database check: couldn't list the backups", "component", "backup", "error", err)
		part.State, part.Reason = database.PartCouldnt, "HOPS couldn't read its list of backups ("+plainerr.LogsHaveReason+")"
		return part
	}
	checked, damaged := 0, 0
	var couldnt []database.UncheckedBackup
	for i := range list {
		b := &list[i]
		if ctx.Err() != nil {
			couldnt = append(couldnt, database.UncheckedBackup{Rest: true, Why: "the check was stopped"})
			break
		}
		bad, detail, err := s.checkOneBackup(ctx, b)
		if errors.Is(err, fs.ErrNotExist) {
			if _, gerr := GetBackup(ctx, s.db, b.ID); errors.Is(gerr, ErrNoBackup) {
				continue // deleted meanwhile
			}
			couldnt = append(couldnt, uncheckedBackup(b, "its file isn't in the backups folder"))
			continue
		}
		if err != nil {
			slog.Warn("database check: couldn't check a backup", "component", "backup", "name", b.FileName, "error", err)
			couldnt = append(couldnt, uncheckedBackup(b, backupCheckWhy(err)))
			continue
		}
		var merr error
		switch {
		case bad:
			slog.Warn("database check: a backup file is damaged", "component", "backup", "name", b.FileName, "detail", detail)
			merr = MarkBackupDamaged(ctx, s.db, b.ID, s.now(), trunc(detail))
		case b.DamagedAt != 0:
			merr = ClearBackupDamaged(ctx, s.db, b.ID)
		}
		if errors.Is(merr, ErrNoBackup) {
			continue // deleted meanwhile
		}
		checked++
		if bad {
			damaged++
		}
		if merr != nil {
			slog.Warn("database check: couldn't save a backup's damaged mark", "component", "backup", "name", b.FileName, "error", merr)
			couldnt = append(couldnt, uncheckedBackup(b, "HOPS couldn't save its damaged mark in the list ("+plainerr.LogsHaveReason+")"))
		}
	}
	part.BackupsChecked = &checked
	part.Problems = damaged
	if damaged > 0 {
		part.State = database.PartProblems
	}
	if len(couldnt) > 0 {
		part.State = database.PartCouldnt
		part.Reason = "HOPS couldn't check " + counted.Text(len(couldnt)) + " of the backups"
		part.UncheckedBackups = couldnt
	}
	return part
}

// uncheckedBackup is a backup the part couldn't check, as data: when it was made (UTC with a Z; "" when not known),
// what made it (its stored reason, and the version an upgrade backup was made for), and why. The page words it with
// its one date formatter and the backups list's own words for what made it.
func uncheckedBackup(b *Backup, why string) database.UncheckedBackup {
	u := database.UncheckedBackup{Kind: b.Reason, UpgradeTo: b.UpgradeTo, Why: why}
	if !b.MadeAtUnknown && b.MadeAt > 0 {
		u.CreatedAt = hopstime.Stamp(time.UnixMilli(b.MadeAt))
	}
	return u
}

// backupCheckWhy is why a backup couldn't be checked, in plain words (the error itself goes to the log).
func backupCheckWhy(err error) string {
	var unchecked *BackupUnchecked
	var nu *NotUsableBackup
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "the check was stopped"
	case errors.Is(err, fs.ErrPermission):
		return "HOPS isn't allowed to read its file"
	case errors.As(err, &nu):
		return nu.Why
	case errors.As(err, &unchecked):
		return "HOPS couldn't check it (" + plainerr.LogsHaveReason + ")"
	}
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "no space left") {
		return "there wasn't room on the disk to unpack it"
	}
	return "HOPS couldn't read its file (" + plainerr.LogsHaveReason + ")"
}

// checkOneBackup reports whether b's file is damaged, with what was found (for the log and its mark). An error
// means it couldn't be checked: never "damaged" (3.6b review S11).
func (s *BackupService) checkOneBackup(ctx context.Context, b *Backup) (damaged bool, detail string, err error) {
	src := filepath.Join(s.Dir(), b.FileName)
	if _, err := os.Stat(src); err != nil {
		return false, "", err
	}
	plain := src
	if strings.HasSuffix(b.FileName, ".gz") {
		work, err := os.MkdirTemp(s.Dir(), checkTempPrefix+"*.tmp")
		if err != nil {
			return false, "", err
		}
		defer func() { _ = os.RemoveAll(work) }() // a leftover is swept at the next start (SweepBackupTemps)
		plain = filepath.Join(work, "backup.db")
		err = gunzipTo(src, plain, 0)
		var dmg *damagedFile
		if errors.As(err, &dmg) {
			return true, dmg.Error(), nil
		}
		if err != nil {
			return false, "", err
		}
	}
	db, err := openCopyReadOnly(plain)
	if err != nil {
		return false, "", err
	}
	problems, qerr := quickCheck(ctx, db)
	if cerr := db.Close(); cerr != nil && qerr == nil {
		qerr = cerr
	}
	switch {
	case qerr == nil && len(problems) > 0:
		return true, strings.Join(problems, "; "), nil
	case qerr != nil && database.MeansDamage(qerr):
		return true, qerr.Error(), nil
	case qerr != nil:
		return false, "", qerr
	}
	_, err = checkUploadedDatabase(ctx, plain)
	var nu *NotUsableBackup
	if errors.As(err, &nu) && strings.HasPrefix(nu.Why, "this backup is damaged") {
		return true, nu.Error(), nil
	}
	return false, "", err
}

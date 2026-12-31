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
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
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
func (s *BackupService) checkBackupFiles(ctx context.Context) dbcheck.CheckPart {
	part := dbcheck.CheckPart{Part: dbcheck.PartBackups, State: dbcheck.PartOK}
	list, err := ListBackups(ctx, s.db)
	if err != nil {
		slog.Warn("database check: couldn't list the backups", "component", "backup", "error", err)
		part.State, part.Reason = dbcheck.PartCouldnt, "HOPS couldn't read its list of backups ("+plainerr.LogsHaveReason+")"
		return part
	}
	checked, damaged := 0, 0
	files := &dbcheck.BackupFolderFiles{}
	part.Files = files
	var couldnt []dbcheck.UncheckedBackup
	for i := range list {
		b := &list[i]
		if ctx.Err() != nil {
			couldnt = append(couldnt, dbcheck.UncheckedBackup{Rest: true, Why: "the check was stopped"})
			break
		}
		bad, detail, err := s.checkOneBackup(ctx, b)
		if errors.Is(err, fs.ErrNotExist) {
			if _, gerr := GetBackup(ctx, s.db, b.ID); errors.Is(gerr, ErrNoBackup) {
				continue // deleted meanwhile
			}
			files.NoFile++ // found: it can't be restored (Settings › Backups says so on its row, with Delete)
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
	s.countFilesToDelete(ctx, files)
	if damaged > 0 || files.NoFile+files.NotListed+files.SetAside+files.OldFiles > 0 {
		part.State = dbcheck.PartProblems
	}
	var why []string
	if len(couldnt) > 0 {
		why = append(why, "HOPS couldn't check "+counted.Text(len(couldnt))+" of the backups")
		part.UncheckedBackups = couldnt
	}
	if files.Unchecked != "" {
		why = append(why, files.Unchecked)
	}
	if len(why) > 0 {
		part.State = dbcheck.PartCouldnt
		part.Reason = strings.Join(why, "; ")
	}
	return part
}

// countFilesToDelete counts, into files, what Settings › Backups lists for the admin to delete besides the backups
// (its own lists, read as that page reads them): backup files that aren't in the list, the database copies HOPS set
// aside, and the old files an upgrade left. One it couldn't look at is said (files.Unchecked), never counted as none.
func (s *BackupService) countFilesToDelete(ctx context.Context, files *dbcheck.BackupFolderFiles) {
	var couldnt []string
	if cmp, err := CompareBackupFiles(ctx, s.db, s.Dir()); err != nil {
		slog.Warn("database check: couldn't look for backup files that aren't in the list", "component", "backup", "error", err)
		couldnt = append(couldnt, "the files in the backups folder that aren't in the list")
	} else {
		files.NotListed = len(cmp.FilesWithNoRow)
	}
	if kept, err := s.DamagedCopies(); err != nil {
		slog.Warn("database check: couldn't look for the database copies HOPS set aside", "component", "backup", "error", err)
		couldnt = append(couldnt, "the copies of the database HOPS set aside")
	} else {
		files.SetAside = len(kept)
	}
	if old, err := s.OldFiles(ctx); err != nil {
		slog.Warn("database check: couldn't look for the old files", "component", "backup", "error", err)
		couldnt = append(couldnt, "the old files HOPS no longer uses")
	} else {
		files.OldFiles = len(old)
		for _, f := range old {
			if f.OwnCopy != "" {
				files.OnlyCopies++
			}
		}
	}
	if len(couldnt) > 0 {
		files.Unchecked = "HOPS couldn't look for " + andList(couldnt) + " (" + plainerr.LogsHaveReason + ")"
	}
}

// uncheckedBackup is a backup the part couldn't check, as data: when it was made (UTC with a Z; "" when not known),
// what made it (its stored reason, and the version an upgrade backup was made for), and why. The page words it with
// its one date formatter and the backups list's own words for what made it.
func uncheckedBackup(b *Backup, why string) dbcheck.UncheckedBackup {
	u := dbcheck.UncheckedBackup{Kind: b.Reason, UpgradeTo: b.UpgradeTo, BeforeChange: b.BeforeChange, Why: why}
	if !b.MadeAtUnknown && b.MadeAt > 0 {
		u.CreatedAt = hopstime.Stamp(time.UnixMilli(b.MadeAt))
	}
	return u
}

// backupCheckWhy is why a backup couldn't be checked, in plain words (the error itself goes to the log).
func backupCheckWhy(err error) string {
	var unchecked *BackupUnchecked
	var nu *NotUsableBackup
	cause := plainerr.Cause(err)
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "the check was stopped"
	case errors.Is(err, fs.ErrPermission):
		return "HOPS isn't allowed to read its file"
	case errors.As(err, &nu):
		return nu.Why
	case errors.As(err, &unchecked):
		return "HOPS couldn't check it (" + plainerr.LogsHaveReason + ")"
	case cause == "the disk is full", cause == "the disk quota is used up": // on Windows too
		return "there wasn't room on the disk to unpack it"
	}
	return "HOPS couldn't read or unpack its file (" + plainerr.LogsHaveReason + ")"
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
	case qerr != nil && dbcheck.MeansDamage(qerr):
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

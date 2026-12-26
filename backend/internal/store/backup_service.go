package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The backups list, the pin, Delete, the clean-up (rotation) and the picture sweep after it (design §2.8,
// §4.5; plan phase 3.6a). Nothing is hidden: a backup file with no row, a row whose file is gone and a
// picture file the sweep couldn't delete are each listed with Delete. What HOPS did by itself and couldn't
// finish (a backup, a clean-up, a sweep) is kept as a typed fact (BackupFacts) and shown on Settings ›
// Backups; phase 3.6c words those facts as notices.

// sharedBackups holds the one backup service of each data folder in this process: start-up (the safety backup
// before a release change, the start-up backup) and the router use the same one, so what start-up's backups
// couldn't do is shown on Settings › Backups.
var sharedBackups = struct {
	sync.Mutex
	byDir map[string]*BackupService
}{byDir: map[string]*BackupService{}}

// SharedBackups is the backup service for the database db in dataDir, made at the first call. Until the
// settings can be read (SetKeep, SetCleanupWait(0)), its automatic clean-ups wait, so start-up never deletes a
// backup by a number it couldn't read.
func SharedBackups(db *sql.DB, dataDir string) *BackupService {
	dir := filepath.Clean(dataDir)
	sharedBackups.Lock()
	defer sharedBackups.Unlock()
	if s := sharedBackups.byDir[dir]; s != nil && s.db == db {
		return s
	}
	s := NewBackupService(db, dir, NewPictures(filepath.Join(dir, "pictures")), nil)
	s.SetCleanupWait(hopstime.NowMillis() + 100*365*24*3600*1000)
	sharedBackups.byDir[dir] = s
	return s
}

// The kinds of a backup HOPS couldn't make (BackupFact.Kind).
const (
	BackupFactFailed  = "backup-failed"          // it failed; Why says why
	BackupFactBusy    = "backup-skipped-busy"    // skipped: another backup was still being made (tenet 9)
	BackupFactDamaged = "backup-refused-damaged" // refused: the database is damaged
)

// BackupFact is the latest backup of its group (the automatic and by-you ones; or the before-upgrade one)
// that couldn't be made. It goes when a later backup of that group is made.
type BackupFact struct {
	Kind   string // BackupFactFailed, BackupFactBusy or BackupFactDamaged
	Reason string // the backup's reason (BackupReasons)
	At     int64
	Why    string // plain words
	Detail string // technical, for HOPS's log
}

// RotationFailure is an old backup the clean-up couldn't delete.
type RotationFailure struct {
	FileName string
	// MadeAt, Reason and UpgradeTo: the backup, as a page names it ("the backup from <its time to the second> (<what
	// made it>)"; owner 2026-12-05), never by its file name.
	MadeAt       int64
	Reason       string
	UpgradeTo    string
	BeforeChange string // the change it came before (Backup.BeforeChange)
	// MadeAtUnknown: an added backup whose file didn't say when it was made; MadeAt is then when it was added.
	MadeAtUnknown bool
	Why           string // plain
	Detail        string // technical: logged once, when the clean-up fails (noteRotation)
}

// RotationDone is what a clean-up did.
type RotationDone struct {
	Deleted []string // file names
	Failed  []RotationFailure
	// PicturesRemoved: picture files no backup needs any more, deleted by the sweep that followed.
	PicturesRemoved []string
	// Swept: what that sweep did, with what it couldn't do (nil when nothing was deleted, so none ran).
	Swept *Swept
}

// RotationFact is the latest clean-up that couldn't finish: it couldn't be planned (Why), or some old backups
// couldn't be deleted (Failed). It goes when a later clean-up finishes.
type RotationFact struct {
	At      int64
	Why     string // set when the clean-up couldn't run at all (its technical side is logged as it fails)
	Failed  []RotationFailure
	Deleted int // how many it did delete
}

// SweepFact is the latest picture sweep that couldn't finish (design §2.4; the 1.4 review's finding 8): it
// couldn't run (Failed), or it couldn't delete some files (NotRemoved; each is also found by looking at the
// pictures folder, and listed with Delete). It goes when a later sweep finishes.
type SweepFact struct {
	At         int64
	Failed     string // plain: the sweep couldn't run at all (its technical side is logged as it fails)
	NotRemoved []NotRemoved
}

// UncheckedFact: the latest backup was made without its check of the database, and why (the backup is marked
// "made without check"). It goes when a later backup's check runs.
type UncheckedFact struct {
	At     int64
	Why    string // plain
	Detail string // technical, for HOPS's log
	// FileUnchecked: the check of the database file itself couldn't run (a new backup may be damaged).
	FileUnchecked bool
}

// BackupFacts is what HOPS's own backup work couldn't finish, as facts (worded when shown).
type BackupFacts struct {
	Backup        *BackupFact
	UpgradeBackup *BackupFact
	Unchecked     *UncheckedFact
	Rotation      *RotationFact
	Sweep         *SweepFact
	// TempsLeft: the start's sweep couldn't remove the temporary files a stopped backup, download or upload left in
	// the backups folder, a picture being added left in the pictures folder, or a stopped restore left in the data
	// folder (SweepBackupTemps). It goes when a later sweep removes them.
	TempsLeft *BackupFact
	// StartupPendingSince: the start-up backup is still being made, since then (0: it isn't).
	StartupPendingSince int64
	// CleanupWaitUntil: automatic clean-ups wait until then (0: they don't wait).
	CleanupWaitUntil int64
}

type backupFacts = BackupFacts

// Facts is a copy of the facts.
func (s *BackupService) Facts() BackupFacts {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.facts
	if f.Unchecked != nil {
		u := *f.Unchecked
		f.Unchecked = &u
	}
	if f.Rotation != nil {
		r := *f.Rotation
		r.Failed = slices.Clone(r.Failed)
		f.Rotation = &r
	}
	if f.TempsLeft != nil {
		l := *f.TempsLeft
		f.TempsLeft = &l
	}
	if f.Sweep != nil {
		w := *f.Sweep
		w.NotRemoved = slices.Clone(w.NotRemoved)
		f.Sweep = &w
	}
	return f
}

// MadeSinceStart: a backup for reason was made by this service since HOPS started (the safety backup before an
// upgrade is that start's backup: one upgrade makes one).
func (s *BackupService) MadeSinceStart(reason string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.made[reason]
}

// NoteSafetyBackupOfOlderData records that the safety backup of older data before its upgrade (OldSafetyBackup, made
// before the service can read the data) was made at this start, or a stopped earlier try's was used again, so it is
// the start's backup (MadeSinceStart): one upgrade start makes one.
func (s *BackupService) NoteSafetyBackupOfOlderData() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.made == nil {
		s.made = map[string]bool{}
	}
	s.made[backupBeforeUpgrade] = true
}

// MarkStartupPending says the start-up backup is about to be made in the background, so an empty list says
// "still being made", never "no backups".
func (s *BackupService) MarkStartupPending() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.facts.StartupPendingSince = s.now()
}

// SetCleanupWait makes the automatic clean-ups wait until the moment (0: no wait). Clean up now, the admin's
// own click, never waits. (The one-day wait after an upgrade is set by phase 3.6c's one-time record.)
func (s *BackupService) SetCleanupWait(until int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.facts.CleanupWaitUntil = until
}

// noteUnchecked keeps why the latest backup was made without its check (nil: it was checked), and logs it.
func (s *BackupService) noteUnchecked(u *UncheckedFact) {
	if u != nil {
		slog.Warn("HOPS couldn't check its database before a backup; the backup is made and marked", "component", "backup",
			"why", u.Why, "error", u.Detail)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.facts.Unchecked = u
}

// noteMade keeps the outcome of a backup as a fact.
func (s *BackupService) noteMade(reason string, err error) {
	var fact *BackupFact
	if err != nil {
		fact = &BackupFact{Kind: BackupFactFailed, Reason: reason, At: s.now(), Why: plainOf(err), Detail: err.Error()}
		var busy *BackupBusy
		var damaged *DatabaseDamaged
		var f *Failure
		switch {
		case errors.As(err, &busy):
			fact.Kind, fact.Why = BackupFactBusy, busy.Error()
		case errors.As(err, &damaged):
			// The page says "HOPS's database is damaged" from the kind; what the check found is only logged (below, and
			// where it was found), never shown (review R26-3).
			fact.Kind, fact.Why = BackupFactDamaged, ""
		case errors.As(err, &f):
			fact.Detail = f.Technical
		}
		if reason == backupBeforeUpgrade && fact.Kind == BackupFactFailed {
			// That start was refused, so Settings › Backups says it with the start-up page's step: the backup's own
			// words ("then try again", Settings › Logs) point at what a refused start can't open (review 3.12 W12).
			fact.Why = plainerr.ReasonAtStart(err)
		}
		// Its technical side, once, as it fails: Settings › Backups and a notice say it in plain words (fix round 25).
		slog.Warn("a backup couldn't be made", "component", "backup", "reason", reason, "kind", fact.Kind, "why", fact.Why,
			"detail", fact.Detail)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if reason == backupStartup {
		s.facts.StartupPendingSince = 0
	}
	if err == nil {
		if s.made == nil {
			s.made = map[string]bool{}
		}
		s.made[reason] = true
	}
	if reason == backupBeforeUpgrade {
		// Its own place: a failed safety backup before an upgrade stays said until one is made (tenet 9).
		if err != nil || s.facts.UpgradeBackup != nil {
			s.facts.UpgradeBackup = fact
		}
		return
	}
	s.facts.Backup = fact
}

// ---- the list --------------------------------------------------------------------------------------------

// BackupList is everything Settings › Backups lists.
type BackupList struct {
	Backups []ListedBackup
	// FilesWithNoRow: backup files found in the backups folder that HOPS has no details of.
	FilesWithNoRow []LeftoverFile
	// NotBackupFiles: things in the backups folder named like a backup that aren't a plain file.
	NotBackupFiles []string
	// FolderMissing: there is no backups folder (every listed backup's file is then missing).
	FolderMissing bool
	// PictureFiles: files in the pictures folder nothing has a row for (a sweep couldn't delete them, or a
	// crash left them): listed with Delete. PictureFilesError: the folder couldn't be looked in (plain words);
	// never shown as "none".
	PictureFiles      []LeftoverFile
	PictureFilesError string
	// PictureFilesWait: why PictureFiles can't be deleted yet, and what to do first ("" when they can):
	// leftoverPicturesWaitWords.
	PictureFilesWait string
}

// ListedBackup is a backup's row and whether its file is there.
type ListedBackup struct {
	Backup
	FileMissing bool
}

// LeftoverFile is a file HOPS has no row for.
type LeftoverFile struct {
	Name  string
	Bytes int64
	// SizeUnknown: its size couldn't be read (Bytes is then 0); it is still listed, with Delete.
	SizeUnknown bool
	// SavedAt: the file's saved date, zero when it couldn't be read (a backup file's download is named by it).
	SavedAt time.Time
}

// leftoverFile is the leftover at path, with its size (or that the size couldn't be read).
func leftoverFile(path string) LeftoverFile {
	f := LeftoverFile{Name: filepath.Base(path)}
	info, err := os.Lstat(path)
	if err != nil {
		f.SizeUnknown = true
		return f
	}
	f.Bytes = info.Size()
	f.SavedAt = time.UnixMilli(backupSavedDate(info)).UTC()
	return f
}

// List is the backups and the leftovers. A folder or table that can't be read is an error (couldn't check),
// never an empty list.
func (s *BackupService) List(ctx context.Context) (*BackupList, error) {
	cmp, err := CompareBackupFiles(ctx, s.db, s.Dir())
	if err != nil {
		return nil, err
	}
	rows, err := ListBackups(ctx, s.db)
	if err != nil {
		return nil, err
	}
	missing := map[int64]bool{}
	for _, b := range cmp.RowsWithNoFile {
		missing[b.ID] = true
	}
	out := &BackupList{FolderMissing: cmp.FolderMissing, NotBackupFiles: cmp.NotBackupFiles}
	for _, b := range rows {
		out.Backups = append(out.Backups, ListedBackup{Backup: b, FileMissing: missing[b.ID]})
	}
	for _, n := range cmp.FilesWithNoRow {
		out.FilesWithNoRow = append(out.FilesWithNoRow, leftoverFile(filepath.Join(s.Dir(), n)))
	}
	pics, err := s.pictureLeftovers(ctx)
	if err != nil {
		out.PictureFilesError = plainOf(err)
	}
	out.PictureFiles = pics
	out.PictureFilesWait = leftoverPicturesWaitWords(len(pics), len(out.FilesWithNoRow))
	return out, nil
}

// leftoverPicturesWaitWords is why the leftover pictures can't be deleted yet, and what to do ("" when they can be, or
// there are none): while files backup files HOPS has no details of are in its backups folder (a backup put back by hand
// doesn't know the others), a picture nothing in HOPS uses may be one of theirs, and its only copy. Adding a file again
// takes its pictures from HOPS's folder (addDatabase), but leaves the file, so each is deleted afterwards.
func leftoverPicturesWaitWords(pictures, files int) string {
	if pictures == 0 || files == 0 {
		return ""
	}
	p, f := some{pictures}, some{files}
	return counted.Words(pictures, "leftover picture", "leftover pictures") + ", which no dashboard or backup in the list uses. You can't delete " +
		p.it() + " yet: the " + f.pick("backup file", counted.Text(files)+" backup files") + " below the list, which HOPS has no details of, may need " +
		p.it() + ". " + f.pick("If you want that backup", "For each of those backups you want") + ", click " + dbcheck.DownloadButton +
		" on the file's row, then add it with Add a backup from a file. Then click " + dbcheck.DeleteButton + " on " + f.pick("the", "each") +
		" file's row, and you can delete the leftover " + p.pick("picture", "pictures") + " here."
}

// LeftoverPicturesWait is why pictures leftover pictures can't be deleted now ("" when they can), looked at again for a
// Delete asked from a page opened earlier. A backups folder that can't be read is an error, never "they can".
func (s *BackupService) LeftoverPicturesWait(ctx context.Context, pictures int) (string, error) {
	// One at a time with making and adding: a backup being made stands in the folder a moment before its row.
	s.makeMu.Lock()
	defer s.makeMu.Unlock()
	cmp, err := CompareBackupFiles(ctx, s.db, s.Dir())
	if err != nil {
		return "", err
	}
	return leftoverPicturesWaitWords(pictures, len(cmp.FilesWithNoRow)), nil
}

// pictureLeftoversFailed: the leftover pictures couldn't be looked for. It says HOPS's one data-folder sentence, as the
// old files' can't-load does (review 3.6e fixes G8; tenet 12).
const pictureLeftoversFailed = "couldn't look in the pictures folder for files nothing uses. " +
	plainerr.DataFolderCheckSentence + ", then click Retry"

// pictureLeftovers are the plain files in the pictures folder with no picture_files row. A file an add is
// still writing (a temporary name) is left out.
func (s *BackupService) pictureLeftovers(ctx context.Context) ([]LeftoverFile, error) {
	if s.pictures == nil {
		return nil, nil
	}
	entries, err := os.ReadDir(s.pictures.Dir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, failure(pictureLeftoversFailed, "reading the pictures folder", err)
	}
	known, err := strings1(ctx, s.db, pictureLeftoversFailed, "reading the pictures' rows", `SELECT sha256 FROM picture_files`)
	if err != nil {
		return nil, err
	}
	has := map[string]bool{}
	for _, sha := range known {
		has[sha] = true
	}
	var out []LeftoverFile
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !isPictureFileName(name) {
			continue
		}
		if sha, _, _ := strings.Cut(name, "."); has[sha] {
			continue
		}
		out = append(out, leftoverFile(filepath.Join(s.pictures.Dir(), name)))
	}
	return out, nil
}

// isPictureFileName: a name the pictures folder gives its files, <sha256>.<ext>.
func isPictureFileName(name string) bool {
	sha, ext, ok := strings.Cut(name, ".")
	if !ok || len(sha) != 64 || strings.ContainsFunc(sha, func(r rune) bool { return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') }) {
		return false
	}
	for _, e := range mediaExt {
		if e == ext {
			return true
		}
	}
	return false
}

// ---- one backup ------------------------------------------------------------------------------------------

// ErrNotABackupName: the name isn't a backup file's.
var ErrNotABackupName = errors.New("that isn't a backup's name")

// validBackupName: a plain backup file name, nothing that could leave the backups folder.
func validBackupName(name string) bool {
	if len(name) > 200 || name != filepath.Base(name) || strings.Contains(name, "..") || !isBackupFileName(name) {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-')
	})
}

// validLeftoverName: a name the backups folder's list of files HOPS has no details of can show (isBackupFileName), so
// each file it shows can be downloaded and deleted: one put there by hand may have a space or brackets in its name.
// Nothing that could leave the folder.
func validLeftoverName(name string) bool {
	return name == filepath.Base(name) && !strings.ContainsAny(name, `/\`) && isBackupFileName(name)
}

// notListed is ErrNoLeftover when HOPS has details of the backup file name.
func (s *BackupService) notListed(ctx context.Context, name string) error {
	list, err := readBackups(ctx, s.db, `WHERE file_name = ?`, name)
	if err != nil {
		return err
	}
	if len(list) > 0 {
		return ErrNoLeftover
	}
	return nil
}

// ByName is the backup with that file name; ErrNoBackup when no row has it, ErrNotABackupName for a name no
// backup can have.
func (s *BackupService) ByName(ctx context.Context, name string) (*Backup, error) {
	if !validBackupName(name) {
		return nil, ErrNotABackupName
	}
	list, err := readBackups(ctx, s.db, `WHERE file_name = ?`, name)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNoBackup
	}
	return &list[0], nil
}

// SetPinned is the pin button.
func (s *BackupService) SetPinned(ctx context.Context, name string, pinned bool) error {
	b, err := s.ByName(ctx, name)
	if err != nil {
		return err
	}
	return SetBackupPinned(ctx, s.db, b.ID, pinned)
}

const backupDeleteFailed = "couldn't delete the backup's file, so the backup is still listed. Check that HOPS may " +
	"change its backups folder, then try again"

// Delete deletes a backup: its file first, then its row (so a backup is never listed as gone while its file
// stands), then the pictures only it needed. A row whose file is already gone is deleted the same way. The
// sweep's own failures are kept as a fact and returned for the admin's click.
func (s *BackupService) Delete(ctx context.Context, name string) (*Swept, error) {
	b, err := s.ByName(ctx, name)
	if err != nil {
		return nil, err
	}
	if err := s.remove(filepath.Join(s.Dir(), b.FileName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, failure(backupDeleteFailed, "deleting "+b.FileName, err)
	}
	if err := DeleteBackupRow(ctx, s.db, b.ID); err != nil && !errors.Is(err, ErrNoBackup) {
		return nil, err
	}
	return s.sweep(ctx), nil
}

// ErrNoLeftover: the leftover file isn't there any more, or has a row now.
var ErrNoLeftover = errors.New("that file isn't there any more; reload the page")

// DeleteBackupFileWithNoRow deletes a backup file HOPS has no row for. A file that has a row is refused
// (ErrNoLeftover): Delete is the way to delete a backup.
func (s *BackupService) DeleteBackupFileWithNoRow(ctx context.Context, name string) error {
	if !validLeftoverName(name) {
		return ErrNotABackupName
	}
	// One at a time with making and adding: a backup being added stands in the folder a moment before its row.
	s.makeMu.Lock()
	defer s.makeMu.Unlock()
	if err := s.notListed(ctx, name); err != nil {
		return err
	}
	return s.removeLeftover(filepath.Join(s.Dir(), name))
}

// BackupFileWithNoRow is the path of the backup file name in the backups folder that HOPS has no row for (so it
// can be downloaded, then added back with Add a backup from a file: 3.6b review S3), with when it was saved.
func (s *BackupService) BackupFileWithNoRow(ctx context.Context, name string) (string, time.Time, error) {
	if !validLeftoverName(name) {
		return "", time.Time{}, ErrNotABackupName
	}
	if err := s.notListed(ctx, name); err != nil {
		return "", time.Time{}, err
	}
	p := filepath.Join(s.Dir(), name)
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !fi.Mode().IsRegular()) {
		return "", time.Time{}, ErrNoLeftover
	}
	if err != nil {
		return "", time.Time{}, err
	}
	return p, time.UnixMilli(backupSavedDate(fi)).UTC(), nil
}

// DeletePictureFileWithNoRow deletes a file in the pictures folder nothing has a row for. One that has a row
// (something uses it, or a backup needs it) is refused.
func (s *BackupService) DeletePictureFileWithNoRow(ctx context.Context, name string) error {
	if s.pictures == nil || !isPictureFileName(name) {
		return ErrNoLeftover
	}
	sha, _, _ := strings.Cut(name, ".")
	path := filepath.Join(s.pictures.Dir(), name)
	// As the sweep does: an add working on the file, or one that touched it since the row check, keeps it.
	filesMu.Lock()
	turn, busy := gens[path], inFlight[path] > 0
	filesMu.Unlock()
	if busy {
		return ErrNoLeftover
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM picture_files WHERE sha256 = ?`, sha).Scan(&n); err != nil {
		return failure(actDelete.failed("HOPS couldn't check that nothing uses it", false), "checking nothing uses "+name, err)
	}
	if n != 0 {
		return ErrNoLeftover
	}
	filesMu.Lock()
	if inFlight[path] > 0 || gens[path] != turn {
		filesMu.Unlock()
		return ErrNoLeftover
	}
	err := s.removeLeftover(path)
	filesMu.Unlock()
	if err != nil {
		return err
	}
	// It is no longer a file the last sweep couldn't delete.
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.facts.Sweep; w != nil {
		w.NotRemoved = slices.DeleteFunc(w.NotRemoved, func(nr NotRemoved) bool { return nr.File == name })
		if w.Failed == "" && len(w.NotRemoved) == 0 {
			s.facts.Sweep = nil
		}
	}
	return nil
}

// LeftoverWhy is why a leftover file couldn't be deleted, in plain words.
func LeftoverWhy(err error) string {
	if errors.Is(err, os.ErrPermission) {
		return "HOPS isn't allowed to change its data folder"
	}
	return "the disk wouldn't let HOPS delete it"
}

func (s *BackupService) removeLeftover(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		return ErrNoLeftover
	}
	// Said as an old file's Delete says it (review 3.6e-h J4, tenet 12): why, the file still there, and the row's
	// button; the folder that folder links to when its folder is a link (the backups folder on another disk, say).
	dir, lerr := os.Lstat(filepath.Dir(path))
	linked := lerr == nil && dir.Mode()&fs.ModeSymlink != 0
	if err != nil {
		return failure(actDelete.failed("HOPS couldn't read it", linked), "finding "+filepath.Base(path), err)
	}
	if err := s.remove(path); err != nil {
		return failure(actDelete.failed(deleteRefused(err), linked), "deleting "+filepath.Base(path), err)
	}
	return nil
}

// ---- the clean-up ----------------------------------------------------------------------------------------

// ErrCleanupWhileDamaged: the database is damaged, so no backup is deleted by a clean-up (tenet 9).
var ErrCleanupWhileDamaged = errors.New("HOPS's database is damaged, so it keeps every older backup until you restore one")

// Plan is what a clean-up would delete now (PlanRotation with the setting's number).
func (s *BackupService) Plan(ctx context.Context) (*RotationPlan, error) {
	return PlanRotation(ctx, s.db, s.keepNow().Count)
}

// SetKeep sets how Number of backups kept is read (start-up makes the service before the settings are open).
func (s *BackupService) SetKeep(keep func() BackupKeep) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keep = keep
}

// DefaultBackupKeep is Number of backups kept before the setting can be read, and the number HOPS uses when the saved
// one can't be used: the setting's own default, read from its definition (settings.Definitions), so it is one number
// in one place.
var DefaultBackupKeep = settingDefaultInt(settings.KeyBackupCount)

// settingDefaultInt is the default of the whole-number setting key. A definition that is missing or isn't a whole
// number is a broken build: HOPS stops at once rather than run with a number nobody chose.
func settingDefaultInt(key string) int {
	d, ok := definitionFor(key)
	if !ok {
		panic("store: no setting " + key)
	}
	n, err := strconv.Atoi(d.Default)
	if err != nil {
		panic("store: the default of " + key + " isn't a whole number: " + err.Error())
	}
	return n
}

func (s *BackupService) keepNow() BackupKeep {
	s.mu.Lock()
	keep := s.keep
	s.mu.Unlock()
	if keep == nil {
		return BackupKeep{Count: DefaultBackupKeep}
	}
	return keep()
}

// Keep is Number of backups kept, as the clean-up uses it.
func (s *BackupService) Keep() BackupKeep { return s.keepNow() }

// Rotate is the automatic clean-up (after each backup, and once a day): it deletes what Plan says, unless the
// database is damaged (held) or the clean-ups are waiting. What it couldn't do is kept as a fact.
func (s *BackupService) Rotate(ctx context.Context) (*RotationDone, error) {
	s.mu.Lock()
	wait := s.facts.CleanupWaitUntil
	s.mu.Unlock()
	if wait != 0 && s.now() < wait {
		return nil, nil
	}
	plan, err := s.Plan(ctx)
	if err != nil {
		s.noteRotation(nil, err)
		return nil, err
	}
	if plan.Held || len(plan.Delete) == 0 {
		s.noteRotation(&RotationDone{}, nil)
		return nil, nil
	}
	return s.deletePlanned(ctx, plan.Delete, nil)
}

// CleanupConfirmed is Clean up now: it deletes the named backups that a fresh plan still holds (one pinned or
// deleted since the preview is left alone). It never waits; while the database is damaged it is refused.
func (s *BackupService) CleanupConfirmed(ctx context.Context, names []string) (*RotationDone, error) {
	plan, err := s.Plan(ctx)
	if err != nil {
		return nil, err
	}
	if plan.Held {
		return nil, ErrCleanupWhileDamaged
	}
	return s.deletePlanned(ctx, plan.Delete, names)
}

// deletePlanned deletes the planned backups (only those named, when only is not nil), then sweeps the pictures.
func (s *BackupService) deletePlanned(ctx context.Context, plan []Backup, only []string) (*RotationDone, error) {
	done := &RotationDone{}
	for _, p := range plan {
		if only != nil && !slices.Contains(only, p.FileName) {
			continue
		}
		// Read again: a backup pinned since the plan is kept.
		b, err := GetBackup(ctx, s.db, p.ID)
		if errors.Is(err, ErrNoBackup) {
			continue
		}
		if err != nil {
			done.Failed = append(done.Failed, rotationFailure(p, plainOf(err), err))
			continue
		}
		if b.Pinned || b.DamagedAt != 0 {
			continue
		}
		if err := s.remove(filepath.Join(s.Dir(), b.FileName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			done.Failed = append(done.Failed, rotationFailure(*b, removeBackupWhy(err), err))
			continue
		}
		if err := DeleteBackupRow(ctx, s.db, b.ID); err != nil && !errors.Is(err, ErrNoBackup) {
			done.Failed = append(done.Failed, rotationFailure(*b, plainOf(err), err))
			continue
		}
		done.Deleted = append(done.Deleted, b.FileName)
	}
	if len(done.Deleted) > 0 {
		done.Swept = s.sweep(ctx)
		done.PicturesRemoved = done.Swept.Removed
	}
	s.noteRotation(done, nil)
	if len(done.Failed) > 0 {
		return done, failure(rotationFailedWords(done), "the clean-up", errors.New(done.Failed[0].Detail))
	}
	return done, nil
}

// rotationFailure is a backup the clean-up couldn't delete, and why.
func rotationFailure(b Backup, why string, err error) RotationFailure {
	return RotationFailure{FileName: b.FileName, MadeAt: b.MadeAt, Reason: b.Reason, UpgradeTo: b.UpgradeTo,
		BeforeChange: b.BeforeChange, MadeAtUnknown: b.MadeAtUnknown, Why: why, Detail: err.Error()}
}

// removeBackupWhy is why a backup file couldn't be deleted, in plain words.
func removeBackupWhy(err error) string {
	if errors.Is(err, os.ErrPermission) {
		return "HOPS isn't allowed to change its backups folder"
	}
	return "the disk wouldn't let HOPS delete it"
}

// rotationFailedWords says which old backups a clean-up couldn't delete, each named by when it was made, to the
// second, in the HOPS time zone (owner 2026-12-05: a backup's time always has its seconds); never by its file name.
// The page words them itself from RotationDone.Failed, in its Date and time style.
func rotationFailedWords(done *RotationDone) string {
	if len(done.Failed) == 1 {
		f := done.Failed[0]
		return "couldn't delete the old backup " + backupWhenWords(f.MadeAt, f.MadeAtUnknown) + " (" + f.Why + "). Delete it on Settings › Backups"
	}
	parts := make([]string, len(done.Failed))
	for i, f := range done.Failed {
		parts[i] = "the one " + backupWhenWords(f.MadeAt, f.MadeAtUnknown) + " (" + f.Why + ")"
	}
	return "couldn't delete " + counted.Text(len(done.Failed)) + " old backups: " + strings.Join(parts, "; ") +
		". Delete them on Settings › Backups"
}

// backupMadeWords is when a backup was made, in a message from HOPS: its date and time to the second in the HOPS
// time zone (hopstime.Words).
func backupMadeWords(ms int64) string { return hopstime.Words(time.UnixMilli(ms)) }

// backupWhenWords is a backup named by its time in a message from HOPS: "made at <time>", or, for an added backup
// whose file didn't say when it was made (madeAt is then when it was added), "added on <time> (HOPS couldn't tell
// when it was made)": never a made-up time passed off as its making time (layout review #14).
func backupWhenWords(madeAt int64, unknown bool) string {
	if unknown {
		return "added on " + backupMadeWords(madeAt) + " (HOPS couldn't tell when it was made)"
	}
	return "made at " + backupMadeWords(madeAt)
}

// noteRotation keeps what a clean-up couldn't do as a fact (Settings › Backups and a notice say it in plain words), and
// logs its technical side once, as it fails, whichever clean-up it was (after a backup, after a save, the daily one,
// Clean up now; review R24-7).
func (s *BackupService) noteRotation(done *RotationDone, err error) {
	var fact *RotationFact
	switch {
	case err != nil:
		slog.Warn("the clean-up of old backups couldn't run; it tries again after the next backup, and within a day",
			"component", "backup", "why", plainOf(err), "error", err)
		fact = &RotationFact{At: s.now(), Why: plainOf(err)}
	case done != nil && len(done.Failed) > 0:
		for _, f := range done.Failed {
			slog.Warn("the clean-up couldn't delete an old backup; it is still listed on Settings › Backups",
				"component", "backup", "backup", f.FileName, "why", f.Why, "error", f.Detail)
		}
		fact = &RotationFact{At: s.now(), Failed: slices.Clone(done.Failed), Deleted: len(done.Deleted)}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.facts.Rotation = fact
}

// Sweep runs the picture sweep (after a delete or a clean-up; and for the daily clean-up) and keeps what it
// couldn't do as a fact.
func (s *BackupService) Sweep(ctx context.Context) *Swept { return s.sweep(ctx) }

func (s *BackupService) sweep(ctx context.Context) *Swept {
	if s.pictures == nil {
		return &Swept{}
	}
	sw, _ := s.pictures.Sweep(ctx, s.db) // the same failure is sw.Failed, kept as a fact below
	var fact *SweepFact
	if sw.Failed != nil || len(sw.NotRemoved) > 0 {
		fact = &SweepFact{At: s.now(), NotRemoved: slices.Clone(sw.NotRemoved)}
		if sw.Failed != nil {
			fact.Failed = sw.Failed.What
			// Its technical side, once, as it fails (Settings › Backups and a notice say it in plain words; fix round 25).
			slog.Warn("the picture sweep couldn't run; it tries again at the next clean-up", "component", "backup",
				"what", sw.Failed.What, "detail", sw.Failed.Technical)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.facts.Sweep = fact
	return sw
}

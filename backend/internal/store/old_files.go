package store

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Old files HOPS no longer uses (phase 3.6e; review 3.6c list L2; 3.6c dispatch item 10). The upgrade removes the old
// data folder's files once their data is in the database (tidyOldFiles); one it couldn't delete, or kept where it was
// (its copy couldn't be checked), is a line of the upgrade's report that sends the admin to Settings › Backups, where
// it is listed under OldFilesHeading by its name and the folder it is in, with Delete. So is a temporary copy of a
// picture from another website that HOPS couldn't remove (outsideTempPrefix). HOPS never deletes them by itself from
// this list: Delete is the admin's.
//
// Which files: the released HOPS's own names (datafolder.go), wherever they still are, and only while nothing reads
// them. A dev build's batch-3 switch keeps the old code running on them (keepOldFiles: the old database package's
// backup manager on hops-old.db reads attic/, backups/.notices.json, backups/.images/ and the backups' .images.json
// records; the api's /icons/ and /backgrounds/ addresses, Settings › Icons and › Backgrounds' old handlers and
// backgrounds.json are read by the old code too), so there only the temporary copies are listed, until phase 3.12
// removes the switch and that code.

// OldFile is one old file (or an empty old folder) in the data folder.
// Sent as it is in Settings › Backups' list (BackupLeftovers.OldFiles).
type OldFile struct {
	// Path: in the data folder, with forward slashes ("icons/router.png"): what Delete names.
	Path string `json:"path"`
	// Name: its own name ("router.png").
	Name string `json:"name"`
	// In: the folder it is in, in the data folder ("icons"; "" for the data folder itself).
	In string `json:"in"`
	// Folder: an empty folder (a folder's files are listed, never the folder holding them).
	Folder bool  `json:"folder,omitempty"`
	Bytes  int64 `json:"size"`
	// SizeUnknown: its size couldn't be read (Bytes is then 0); it is still listed, with Delete.
	SizeUnknown bool `json:"sizeUnknown,omitempty"`
	// OwnCopy: for a file in one of the old picture folders, whether HOPS holds a sound copy of the same picture
	// (review 3.6e F3): OwnCopyNone or OwnCopyUnread when the file may be the only copy of a picture, "" otherwise.
	OwnCopy string `json:"ownCopy,omitempty"`
	// Picture: which kind of picture the file is ("icon", "background", or "picture" for one an old backup kept),
	// for a file in one of the old picture folders; "" otherwise.
	Picture string `json:"picture,omitempty"`
}

// The OwnCopy values (review 3.6e F3). The upgrade keeps an old picture file where it was when HOPS's own copy is
// missing or damaged, or the file changed or couldn't be read (ChangeCopyUnchecked); such a file may be the only copy
// of a picture the admin uploaded, so the list never calls it something that only takes disk space. The list checks
// each one itself (its bytes against HOPS's own copy), so it says the same as the upgrade's report line, also after
// the report is dismissed.
const (
	// OwnCopyNone: HOPS has no sound copy of this file's picture.
	OwnCopyNone = "none"
	// OwnCopyUnread: the file couldn't be read, so HOPS can't tell whether it has its own copy.
	OwnCopyUnread = "unread"
)

// oldPictureKinds are the old folders that hold pictures, and the kind of picture each holds.
var oldPictureKinds = []struct{ dir, kind string }{
	{oldIconsDir, "icon"}, {oldBackgroundsDir, "background"}, {oldAtticDir, "picture"},
	{oldBackupsDir + "/" + oldStagedImages, "picture"},
}

// oldFileRoots are the released HOPS's files and folders the upgrade removes (tidyOldFiles' roots).
var oldFileRoots = []string{oldBackgroundsList, oldIconsDir, oldBackgroundsDir, oldAtticDir,
	oldBackupsDir + "/" + oldNoticesFile, oldBackupsDir + "/" + oldStagedImages}

// Test seam (tenet 2: nil, and doing nothing, unless a test sets it): oldFilesInUseForTest stands in for keepOldFiles,
// so the store's tests (which run as a release build) can check a dev build's list too.
var oldFilesInUseForTest func() bool

// oldFilesInUse: the old code still reads the old data folder's files (a dev build's batch-3 switch).
func oldFilesInUse() bool {
	if oldFilesInUseForTest != nil {
		return oldFilesInUseForTest()
	}
	return keepOldFiles
}

// oldFilesFailed: the old files couldn't be looked for (the page's can't-load message, never "none").
// It names HOPS (review 3.6e F5: no "its" with nothing before it) and says HOPS's one data-folder sentence.
const oldFilesFailed = "HOPS couldn't look in its data folder for the old files it no longer uses. " +
	plainerr.DataFolderCheckSentence + ", then click Retry"

// OldFiles lists the old files, sorted by path. A folder or file that can't be looked at is an error (couldn't check),
// never a shorter list.
func (s *BackupService) OldFiles(ctx context.Context) ([]OldFile, error) {
	var out []OldFile
	found, err := filepath.Glob(filepath.Join(s.dataDir, outsideTempPrefix+"*")) // a fixed pattern: no bad-pattern error
	if err != nil {
		return nil, failure(oldFilesFailed, "looking for temporary copies", err)
	}
	for _, p := range found {
		f, err := s.oldFileAt(filepath.Base(p))
		if err != nil {
			return nil, err
		}
		if f != nil {
			out = append(out, *f)
		}
	}
	if !oldFilesInUse() {
		for _, root := range oldFileRoots {
			if err := ctx.Err(); err != nil {
				return nil, failure(oldFilesFailed, "looking for the old files", err)
			}
			got, err := s.oldFilesUnder(root)
			if err != nil {
				return nil, err
			}
			out = append(out, got...)
		}
		records, err := filepath.Glob(filepath.Join(s.dataDir, oldBackupsDir, "*"+oldImageRecord))
		if err != nil {
			return nil, failure(oldFilesFailed, "looking for the backups' old picture records", err)
		}
		for _, p := range records {
			f, err := s.oldFileAt(oldBackupsDir + "/" + filepath.Base(p))
			if err != nil {
				return nil, err
			}
			if f != nil {
				out = append(out, *f)
			}
		}
	}
	for i := range out {
		if err := ctx.Err(); err != nil {
			return nil, failure(oldFilesFailed, "checking HOPS's own copies of the old pictures", err)
		}
		if err := s.ownCopyOf(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// ownCopyOf fills in f's Picture and OwnCopy when f is a file in one of the old picture folders (never HOPS's own
// list of deleted pictures, attic/index.json): it is the only copy unless HOPS holds a picture with the same bytes,
// and that picture's file in pictures/ holds exactly those bytes.
func (s *BackupService) ownCopyOf(ctx context.Context, f *OldFile) error {
	if f.Folder || f.Path == oldAtticDir+"/"+oldAtticIndex {
		return nil
	}
	for _, k := range oldPictureKinds {
		if strings.HasPrefix(f.Path, k.dir+"/") {
			f.Picture = k.kind
		}
	}
	if f.Picture == "" {
		return nil
	}
	sha, err := fileSHA256(filepath.Join(s.dataDir, filepath.FromSlash(f.Path)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil // gone meanwhile: Delete then says the list is up to date
	}
	if err != nil {
		f.OwnCopy = OwnCopyUnread
		return nil
	}
	var media string
	err = s.db.QueryRowContext(ctx, `SELECT media_type FROM picture_files WHERE sha256 = ?`, sha).Scan(&media)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		f.OwnCopy = OwnCopyNone
		return nil
	case err != nil:
		return failure(oldFilesFailed, "checking HOPS's own copy of "+f.Path, err)
	}
	if got, err := fileSHA256(filepath.Join(s.dataDir, newPicturesDir, fileName(sha, media))); err != nil || got != sha {
		f.OwnCopy = OwnCopyNone
	}
	return nil
}

// oldFileAt is the old file at rel, nil when it isn't there (gone meanwhile) or is a folder.
func (s *BackupService) oldFileAt(rel string) (*OldFile, error) {
	info, err := os.Lstat(filepath.Join(s.dataDir, filepath.FromSlash(rel)))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, failure(oldFilesFailed, "reading "+rel, err)
	case info.IsDir():
		return nil, nil
	}
	f := oldFileOf(rel, false)
	f.Bytes = info.Size()
	return &f, nil
}

func oldFileOf(rel string, folder bool) OldFile {
	in := path.Dir(rel)
	if in == "." {
		in = ""
	}
	return OldFile{Path: rel, Name: path.Base(rel), In: in, Folder: folder}
}

// oldFilesUnder lists the files under root (a file or a folder), and each folder in it with nothing in it.
func (s *BackupService) oldFilesUnder(root string) ([]OldFile, error) {
	base := filepath.Join(s.dataDir, filepath.FromSlash(root))
	if _, err := os.Lstat(base); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, failure(oldFilesFailed, "reading "+root, err)
	}
	var out []OldFile
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(s.dataDir, p) // p is under s.dataDir
		rel = filepath.ToSlash(rel)
		if err != nil {
			return failure(oldFilesFailed, "reading "+rel, err)
		}
		if d.IsDir() {
			entries, err := os.ReadDir(p)
			if err != nil {
				return failure(oldFilesFailed, "reading "+rel, err)
			}
			if len(entries) == 0 {
				out = append(out, oldFileOf(rel, true))
			}
			return nil
		}
		f := oldFileOf(rel, false)
		if info, err := d.Info(); err != nil {
			f.SizeUnknown = true
		} else {
			f.Bytes = info.Size()
		}
		out = append(out, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// isOldFilePath: rel (forward slashes, as OldFiles gives it) is a path OldFiles may list: a temporary copy at the top of
// the data folder, or (while nothing reads them) a file or folder in one of the old roots or a backup's old record.
func isOldFilePath(rel string) bool {
	if rel == "" || strings.Contains(rel, "\\") || path.Clean(rel) != rel || path.IsAbs(rel) || rel == "." ||
		rel == ".." || strings.HasPrefix(rel, "../") {
		return false
	}
	if !strings.Contains(rel, "/") && strings.HasPrefix(rel, outsideTempPrefix) {
		return true
	}
	if oldFilesInUse() {
		return false
	}
	for _, root := range oldFileRoots {
		if rel == root || strings.HasPrefix(rel, root+"/") {
			return true
		}
	}
	dir, name := path.Split(rel)
	return dir == oldBackupsDir+"/" && strings.HasSuffix(name, oldImageRecord) && name != oldImageRecord
}

// DeleteOldFile deletes one listed old file, or an empty old folder, then each old folder it leaves empty. One already
// gone is done: nil, so the page just drops its row (review 3.6e F7; never a red alert for what the admin wanted).
// Anything else (a path OldFiles never lists, a folder with something in it) is ErrNoLeftover.
func (s *BackupService) DeleteOldFile(_ context.Context, rel string) error {
	if !isOldFilePath(rel) {
		return ErrNoLeftover
	}
	root, err := os.OpenRoot(s.dataDir) // nothing outside the data folder, even through a link in the path
	if err != nil {
		return failure(leftoverDeleteFailed, "opening the data folder", err)
	}
	defer func() { _ = root.Close() }() // only looked at and removed through
	name := filepath.FromSlash(rel)
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil // already gone: what Delete was for
	case err != nil:
		return failure(leftoverDeleteFailed, "finding "+rel, err)
	case info.IsDir():
		f, err := root.Open(name)
		if err != nil {
			return failure(leftoverDeleteFailed, "reading "+rel, err)
		}
		entries, err := f.ReadDir(1)
		_ = f.Close() // only read
		if err != nil && !errors.Is(err, io.EOF) {
			return failure(leftoverDeleteFailed, "reading "+rel, err)
		}
		if len(entries) > 0 {
			return ErrNoLeftover // something is in it: its files are listed one by one
		}
	case !info.Mode().IsRegular() && info.Mode()&fs.ModeSymlink == 0:
		return ErrNoLeftover
	}
	if h := s.hook(); h.Remove != nil {
		err = h.Remove(filepath.Join(s.dataDir, name))
	} else {
		err = root.Remove(name)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil // gone meanwhile: what Delete was for
	}
	if err != nil {
		return failure(leftoverDeleteFailed, "deleting "+rel, err)
	}
	// The old folders it leaves empty go too (each is HOPS's old folder, never the data folder or the backups folder).
	for dir := path.Dir(rel); dir != "." && dir != oldBackupsDir && isOldFilePath(dir); dir = path.Dir(dir) {
		if root.Remove(filepath.FromSlash(dir)) != nil {
			break // not empty, or it can't be removed: then it is listed as a folder with nothing in it
		}
	}
	return nil
}

package store

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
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
const oldFilesFailed = "couldn't look in its data folder for the old files it no longer uses. Check that HOPS may read its " +
	"data folder, then click Retry"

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
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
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

// DeleteOldFile deletes one listed old file, or an empty old folder, then each old folder it leaves empty. Anything
// else (a path OldFiles never lists, a folder with something in it, one already gone) is ErrNoLeftover.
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
		return ErrNoLeftover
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
		return ErrNoLeftover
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

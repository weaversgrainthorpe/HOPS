package store

import (
	"errors"
	"fmt"
	"io/fs"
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

// NotAPlainBackup: the compressed backup to unpack is a link, or isn't a file at all, and wasn't read.
type NotAPlainBackup struct{ Why string } // completes "Couldn't unpack …: "

func (e *NotAPlainBackup) Error() string { return e.Why }

// UnpackAsRoot is what UnpackBackupFile asks and does when root runs it. Each is told of files and folders as they were opened, never
// by name. May says whether the opened backup, of which nothing was read yet, may be unpacked in folder: its error is the refusal.
// Give gives the new file, still open, to the account that will use it.
type UnpackAsRoot struct {
	May  func(backup, folder fs.FileInfo) error
	Give func(made *os.File, folder fs.FileInfo) error
}

// UnpackBackupFile writes the compressed backup at src (a "….db.gz") beside
// it as a plain database ("unpacked-….db"), for putting a backup back by hand
// when HOPS can't start (`hops unpack-backup`, Task 187). check says whether the
// unpacked file is a backup HOPS can use, in either form (rework 3.6b: the
// store's check, as Settings › Backups checks one); it only reads. It finds that file by its name, so an account that can change
// the folder can show it another file: it finds honest mistakes, and root.May is what keeps a file of root's from being given
// away. root is nil when somebody else runs it. It never overwrites a file, never writes through a link at either name, and refuses a
// backup that is a link or isn't a plain file (NotAPlainBackup); on any failure nothing is left behind. It returns the new
// file's path.
//
// Another account may be able to change that folder while root works in it, so it is opened once, and each file in it is looked at,
// opened, made, removed and renamed through that: a folder or a link put in its place meanwhile is never followed (Task 9.19, R17-1).
func UnpackBackupFile(src string, check func(path string) error, root *UnpackAsRoot) (string, error) {
	if !strings.HasSuffix(src, backupname.CompressedSuffix) {
		return "", errors.New("this isn't a compressed backup (its name doesn't end in .db.gz); a .db backup can be copied as it is")
	}
	folder, err := os.OpenRoot(filepath.Dir(src))
	if err != nil {
		return "", err
	}
	defer func() { _ = folder.Close() }()
	base := filepath.Base(src)
	name := UnpackedPrefix + base[:len(base)-len(".gz")]
	tmp := name + ".unpack-tmp"
	at := func(name string) string { return filepath.Join(filepath.Dir(src), name) }
	if _, err := folder.Lstat(name); err == nil {
		return "", fmt.Errorf("%s is already there, so nothing was changed", at(name))
	}
	// An earlier unpack that was stopped may have left its working file: it is HOPS's own, so it is replaced.
	if err := folder.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	in, opened, err := openPlainBackup(folder, base)
	if err != nil {
		return "", err
	}
	defer func() { _ = in.Close() }() // read only
	var its fs.FileInfo               // the folder's, for root
	if root != nil {
		if its, err = folder.Stat("."); err != nil {
			return "", err
		}
		if err := root.May(opened, its); err != nil {
			return "", err
		}
	}
	out, err := gunzip(in, 0, func() (*os.File, error) {
		out, err := folder.OpenFile(tmp, newFileOnly, 0o600)
		return out, asOpen(err)
	})
	if out == nil {
		return "", unpackFailed(err)
	}
	if err == nil {
		err = out.Sync()
	}
	if err == nil {
		if cerr := check(at(tmp)); cerr != nil {
			err = fmt.Errorf("the unpacked file isn't a sound HOPS database: %w", cerr)
		}
	}
	if err == nil && root != nil {
		err = root.Give(out, its)
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = folder.Rename(tmp, name)
	}
	if err != nil {
		_ = folder.Remove(tmp) // best-effort cleanup on an error path; the error is returned
		return "", unpackFailed(err)
	}
	return at(name), nil
}

// unpackFailed is err as UnpackBackupFile answers it: the backup's own damage as an UnpackError.
func unpackFailed(err error) error {
	var dmg *damagedFile
	if errors.As(err, &dmg) {
		return &UnpackError{Err: dmg.err}
	}
	return err
}

// openPlainBackup opens the backup called name in folder, if it is a plain file: a link is never followed, and nothing is read or
// waited for before that is known. It also answers what the system says of the file it opened.
func openPlainBackup(folder *os.Root, name string) (*os.File, fs.FileInfo, error) {
	is, err := folder.Lstat(name)
	switch {
	case err != nil:
		return nil, nil, asOpen(err)
	case is.Mode()&fs.ModeSymlink != 0:
		return nil, nil, &NotAPlainBackup{Why: "it is a link to another file"}
	case !isPlainFile(is.Mode()):
		return nil, nil, &NotAPlainBackup{Why: "it isn't a plain file"}
	}
	f, err := folder.OpenFile(name, os.O_RDONLY|noFollow|noWait, 0)
	if err != nil {
		return nil, nil, asOpen(err)
	}
	opened, err := f.Stat()
	if err == nil && !os.SameFile(is, opened) { // another file was put in its place meanwhile
		err = &NotAPlainBackup{Why: "another file took its place while HOPS opened it"}
	}
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, opened, nil
}

// isPlainFile: neither a folder, a link, a pipe nor a device. A file in a OneDrive folder on Windows, which Go calls irregular,
// is one. (Go calls a junction there irregular too: openPlainBackup still refuses it, as an os.Root doesn't open one, whose
// address is always a full path.)
func isPlainFile(m fs.FileMode) bool { return m.Type()&^fs.ModeIrregular == 0 }

// asOpen names a failure to look at, open or make a file in an opened folder as os.Open does ("open"), for whoever words it.
func asOpen(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return &fs.PathError{Op: "open", Path: pe.Path, Err: pe.Err}
	}
	return err
}

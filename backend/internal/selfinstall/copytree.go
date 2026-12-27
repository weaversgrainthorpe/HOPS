package selfinstall

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
)

// Tree is what a data folder holds.
type Tree struct {
	Files  int       // files and links; folders aren't counted
	Bytes  int64     // the size of the files
	Newest time.Time // when a file in it last changed; zero when it has none
}

// Measure says what the data folder dir holds, and refuses one that couldn't be copied: it names a link that points
// outside dir, and anything that isn't a file, a folder or a link. HOPS may be running: a file it deletes meanwhile
// isn't counted. ErrUnfinished: a copy into dir was interrupted, so what it holds isn't whole.
//
// The folder lost+found at the top of a disk is the disk's own, never HOPS's: it is never counted, copied or moved.
func Measure(dir string) (Tree, error) {
	f, err := openFolder(dir)
	if err != nil {
		return Tree{}, err
	}
	defer f.close()
	list, err := f.scan(context.Background(), true)
	if err != nil {
		return Tree{}, err
	}
	return treeOf(list), nil
}

// CopyTree copies the data folder src to dst, which mustn't be there, or must be an empty folder (a disk mounted there,
// say). It is made under another name (dst+".new", or a folder inside dst when dst is there already), each file is
// compared with the original by SHA-256 and written to the disk, and only then does it get its name. src is only read;
// a change to it meanwhile is an error, as something is still using it. On any error, a *Leftover apart, dst is as it
// was and no part copy is left; one that couldn't be removed is named, and the next CopyTree removes it.
//
// The copy has the names, permissions and times of the original (not a link's own time, nor extra access lists). Its
// owner is whoever runs this. A link inside src is copied as a link that points to the same place in the copy.
func CopyTree(ctx context.Context, src, dst string) (Tree, error) {
	from, err := openFolder(src)
	if err != nil {
		return Tree{}, err
	}
	defer from.close()
	if dst, err = filepath.Abs(dst); err != nil {
		return Tree{}, couldnt("find", dst, err)
	}
	half := dst + ".new"
	if err := apart(from.real, dst, half); err != nil {
		return Tree{}, err
	}
	if there, err := exists(dst); err != nil {
		return Tree{}, err
	} else if there {
		return from.copyInto(ctx, dst)
	}
	if err := do.RemoveAll(half); err != nil { // from a copy that was interrupted; never taken for a whole one
		return Tree{}, couldnt("remove the unfinished copy in", half, err)
	}
	list, err := from.copyTo(ctx, half)
	if err == nil {
		err = rename(half, dst)
	}
	if err == nil {
		if err = syncDir(filepath.Dir(dst)); err != nil {
			if back := rename(dst, half); back != nil {
				return Tree{}, also(err, back)
			}
		}
	}
	if err != nil {
		if left := do.RemoveAll(half); left != nil {
			err = also(err, couldnt("remove the unfinished copy in", half, left))
		}
		return Tree{}, err
	}
	return treeOf(list), nil
}

// copyInto is CopyTree to a folder that is there and must be empty.
func (f *folder) copyInto(ctx context.Context, dst string) (Tree, error) {
	real, err := realFolder(dst)
	if err != nil {
		return Tree{}, err
	}
	if err := settle(real); err != nil {
		return Tree{}, err
	}
	if names, err := contents(real); err != nil {
		return Tree{}, err
	} else if len(names) > 0 {
		return Tree{}, &problem{"there is already something in " + named(dst), fs.ErrExist}
	}
	list, err := f.placeInside(ctx, real)
	if left := (*Leftover)(nil); err != nil && !errors.As(err, &left) {
		if back := settle(real); back != nil {
			err = also(err, back)
		}
		return Tree{}, err
	}
	return treeOf(list), err
}

// Swap puts the data folder newDir in dst's place, and what was in dst (if it is there) in aside, which mustn't be
// there. Each is renamed. When dst can't be renamed (a disk is mounted there, or it is a link to a folder elsewhere),
// its contents are copied to aside and newDir's are copied into it, each compared by SHA-256, and newDir is then
// removed; that needs room on dst's disk for both at once. What was copied belongs to whoever runs this, so the caller
// gives dst and aside their owner after a Swap, not only before it.
//
// On an error nothing has changed: dst and newDir are as they were, and the error says so by naming the folder the old
// data is whole in. That folder is dst, or aside in the one bad case: putting dst back failed too, and the new data is
// then in newDir or dst. (With nothing in dst before, it is the new data that is named.) The one error that comes with
// the swap done is a *Leftover.
//
// After a power cut partway, dst isn't there, or gives ErrUnfinished, or is whole; the next Swap or CopyTree to dst
// first puts back what was in it.
func Swap(newDir, dst, aside string) error {
	for _, p := range []*string{&newDir, &dst, &aside} {
		full, err := filepath.Abs(*p)
		if err != nil {
			return couldnt("find", *p, err)
		}
		*p = full
	}
	if info, err := os.Lstat(newDir); err != nil {
		return couldnt("use", newDir, err)
	} else if !info.IsDir() {
		return notAFolder(newDir)
	}
	if work, err := unfinished(newDir); err != nil {
		return err
	} else if work != "" && work != workDone {
		return neverFinished(newDir)
	}
	if err := apart(newDir, dst, aside); err != nil {
		return err
	}
	if err := apart(dst, aside); err != nil {
		return err
	}
	if there, err := exists(aside); err != nil {
		return err
	} else if there {
		return &problem{"there is already something in " + named(aside), fs.ErrExist}
	}
	there, err := exists(dst)
	if err != nil {
		return err
	}
	if !there {
		return renameEach([][2]string{{newDir, dst}}, "the data", newDir, dst)
	}
	real, err := realFolder(dst)
	if err != nil {
		return err
	}
	if err := settle(real); err != nil {
		return err
	}
	info, err := os.Lstat(dst)
	if err != nil {
		return couldnt("look at", dst, err)
	}
	if info.IsDir() {
		err = renameEach([][2]string{{dst, aside}, {newDir, dst}}, "the old data", dst, aside)
		if !errors.Is(err, errCantRename) {
			return err
		}
	}
	return swapInside(newDir, dst, real, aside)
}

// errCantRename: the folder itself can't be renamed, and nothing was. A mount point is EBUSY; EXDEV is a folder that
// came with a container's image.
var errCantRename = errors.New("the folder can't be renamed")

// renameEach does the renames in turn, and undoes them if one fails. what is the data the error says is whole: in
// before when all is as it was, and in after when a rename couldn't be undone.
func renameEach(steps [][2]string, what, before, after string) error {
	done, err := 0, error(nil)
	for done < len(steps) && err == nil {
		if err = rename(steps[done][0], steps[done][1]); err == nil {
			done++
		}
	}
	if done == 0 && len(steps) > 1 && (errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.EXDEV)) {
		return errCantRename
	}
	for _, s := range steps {
		for _, p := range s {
			if err == nil {
				err = syncDir(filepath.Dir(p))
			}
		}
	}
	if err == nil {
		return nil
	}
	for _, s := range slices.Backward(steps[:done]) {
		if back := rename(s[1], s[0]); back != nil {
			// The first step, undone last, is the one that moved this data; so it is still where that put it.
			return wholeIn(also(err, back), what, after)
		}
	}
	return wholeIn(err, what, before)
}

// swapInside is Swap for a dst that can't be renamed; real is dst's folder itself.
func swapInside(newDir, dst, real, aside string) error {
	const old = "the old data"
	ctx := context.Background()
	from, err := openFolder(newDir)
	if err != nil {
		return wholeIn(err, old, dst)
	}
	defer from.close()
	if _, err := CopyTree(ctx, real, aside); err != nil {
		return wholeIn(err, old, dst)
	}
	_, err = from.placeInside(ctx, real)
	var left *Leftover
	if err != nil && !errors.As(err, &left) {
		if back := settle(real); back != nil {
			return wholeIn(also(err, back), old, aside)
		}
		if extra := do.RemoveAll(aside); extra != nil {
			err = also(err, couldnt("remove the copy in", aside, extra))
		}
		return wholeIn(err, old, dst)
	}
	from.close() // Windows can't remove a folder that is open
	if err := do.RemoveAll(newDir); err != nil {
		if left == nil {
			left = &Leftover{Err: err}
		}
		left.Folders = append(left.Folders, newDir)
	}
	if left != nil {
		return left
	}
	return nil
}

// Leftover is the one error that comes with the work done: the data is in place, checked and whole, but a folder that
// was only needed on the way couldn't be removed. It holds a copy of the data.
type Leftover struct {
	Folders []string
	Err     error
}

func (l *Leftover) Error() string {
	all := make([]string, len(l.Folders))
	for i, f := range l.Folders {
		all[i] = named(f)
	}
	return "the data is in place, but a copy that is no longer needed couldn't be removed: " + why(l.Err) +
		". You can delete " + strings.Join(all, " and ")
}

func (l *Leftover) Unwrap() error { return l.Err }

// Filling a folder that can't be renamed. The new contents are copied and compared in a folder inside it, on the same
// disk, so that they then only need renaming. That folder's own name says how far it got, and changes in one step, so
// a swap that was cut off can always be undone. The database leaves first and arrives last: at no moment does the
// folder look like a whole data folder when it isn't.
const (
	workCopying  = "hops-copying.new"  // the new contents are being copied to new/; the old ones are in place
	workClearing = "hops-clearing.new" // the old contents are being moved to old/
	workFilling  = "hops-filling.new"  // the old ones are all in old/; the new ones are being moved into place
	workDone     = "hops-done.new"     // the new ones are all in place; only this folder is still to be removed

	database = "hops.db"
)

// ErrUnfinished: a copy into the folder was interrupted, so what it holds isn't whole.
var ErrUnfinished = errors.New("a copy into this folder was never finished")

func neverFinished(dir string) error {
	return &problem{"an earlier copy into " + named(dir) + " was never finished, so it isn't whole", ErrUnfinished}
}

// placeInside copies f into dst, a folder that stays, in place of what it holds. After an error that isn't a
// *Leftover, settle puts dst back.
func (f *folder) placeInside(ctx context.Context, dst string) ([]entry, error) {
	info, err := os.Stat(dst)
	if err != nil {
		return nil, couldnt("look at", dst, err)
	}
	work := filepath.Join(dst, workCopying)
	if err := mkdir(work); err != nil {
		return nil, err
	}
	list, err := f.copyTo(ctx, filepath.Join(work, "new"))
	if err != nil {
		return nil, err
	}
	// old/ keeps dst's own permissions too, and new/ has the new ones.
	if err := mkdir(filepath.Join(work, "old")); err != nil {
		return nil, err
	}
	if err := chmod(filepath.Join(work, "old"), info.Mode()); err != nil {
		return nil, err
	}
	if err := syncDir(work); err != nil {
		return nil, err
	}
	if work, err = nowAt(dst, workCopying, workClearing); err != nil {
		return nil, err
	}
	if err := moveAll(dst, filepath.Join(work, "old")); err != nil {
		return nil, err
	}
	if work, err = nowAt(dst, workClearing, workFilling); err != nil {
		return nil, err
	}
	if err := moveAll(filepath.Join(work, "new"), dst); err != nil {
		return nil, err
	}
	if err := chmod(dst, list[0].info.Mode()); err != nil {
		return nil, err
	}
	if err := syncDir(dst); err != nil {
		return nil, err
	}
	done := filepath.Join(dst, workDone)
	if err := rename(work, done); err != nil {
		return nil, err
	}
	// Until the disk has that name, a power cut can bring workFilling back, and undoing it needs all of old/.
	if err := do.SyncDir(dst); err != nil {
		return list, &Leftover{[]string{done}, err}
	}
	if err := do.RemoveAll(done); err != nil {
		return list, &Leftover{[]string{done}, err}
	}
	return list, nil
}

// settle ends a placeInside that failed or was cut off: dst holds exactly what it held before, or, once the new
// contents were all in place, those. It can itself be cut off and done again.
func settle(dst string) error {
	at, err := unfinished(dst)
	if err != nil || at == "" {
		return err
	}
	work := filepath.Join(dst, at)
	if at == workFilling {
		if err := moveAll(dst, filepath.Join(work, "new")); err != nil {
			return err
		}
		if work, err = nowAt(dst, workFilling, workClearing); err != nil {
			return err
		}
		at = workClearing
	}
	if at == workClearing {
		old := filepath.Join(work, "old")
		info, err := os.Stat(old)
		if err != nil && !errors.Is(err, fs.ErrNotExist) { // not there: settled before, and cut off while removing work
			return couldnt("look at", old, err)
		}
		if err == nil {
			if err := moveAll(old, dst); err != nil {
				return err
			}
			if err := chmod(dst, info.Mode()); err != nil {
				return err
			}
		}
		if err := syncDir(dst); err != nil {
			return err
		}
	}
	if err := do.RemoveAll(work); err != nil {
		return couldnt("remove the unfinished copy in", work, err)
	}
	return syncDir(dst)
}

// unfinished is the name of the work folder in dir, "" if there is none.
func unfinished(dir string) (string, error) {
	for _, n := range []string{workCopying, workClearing, workFilling, workDone} {
		if there, err := exists(filepath.Join(dir, n)); err != nil || there {
			return n, err
		}
	}
	return "", nil
}

// nowAt renames the work folder in dst from one stage's name to the next, and has the disk keep it.
func nowAt(dst, from, to string) (string, error) {
	work := filepath.Join(dst, to)
	if err := rename(filepath.Join(dst, from), work); err != nil {
		return "", err
	}
	return work, syncDir(dst)
}

// moveAll renames everything in from into to, one of which is inside the other. The database is the first to leave
// the data folder and the last to arrive in it.
func moveAll(from, to string) error {
	names, err := contents(from)
	if err != nil {
		return err
	}
	if i := slices.Index(names, database); i >= 0 {
		names = slices.Delete(names, i, i+1)
		if inside(from, to) {
			names = slices.Insert(names, 0, database)
		} else {
			names = append(names, database)
		}
	}
	for _, n := range names {
		if err := rename(filepath.Join(from, n), filepath.Join(to, n)); err != nil {
			return err
		}
	}
	if err := syncDir(to); err != nil {
		return err
	}
	return syncDir(from)
}

// contents is every name in a data folder that is part of the data.
func contents(dir string) ([]string, error) {
	all, err := os.ReadDir(dir)
	if err != nil {
		return nil, couldnt("read the folder", dir, err)
	}
	var names []string
	for _, e := range all {
		if !notData(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// notData: a name at the top of a data folder that isn't part of the data: the disk's own folder, and this program's.
func notData(name string) bool {
	switch name {
	case "lost+found", workCopying, workClearing, workFilling, workDone:
		return true
	}
	return false
}

// folder is a data folder being read. Everything in it is opened through root, so that no link in it can lead out of
// it, even one that is put there meanwhile.
type folder struct {
	name string // as it was given, for messages
	real string // with every link followed
	root *os.Root
}

func openFolder(dir string) (*folder, error) {
	name, err := filepath.Abs(dir)
	if err != nil {
		return nil, couldnt("find", dir, err)
	}
	real, err := realFolder(name)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(real)
	if err != nil {
		return nil, couldnt("read the folder", name, err)
	}
	return &folder{name, real, root}, nil
}

// close is safe to call twice. The folder was only read, so there is nothing a failure to close it could lose.
func (f *folder) close() { _ = f.root.Close() }

func (f *folder) path(rel string) string { return filepath.Join(f.name, rel) }

// entry is one file, folder or link of a data folder.
type entry struct {
	rel  string // its name from the data folder, "." for that itself
	info fs.FileInfo
	link string            // for a link: where it points
	sum  [sha256.Size]byte // for a file: of the content that was copied
}

// scan lists the folder, each folder before what is in it, and refuses anything that can't be copied. live: HOPS may be
// running, so something that was there a moment ago and isn't now is left out; otherwise that is an error.
func (f *folder) scan(ctx context.Context, live bool) ([]entry, error) {
	var list []entry
	var visit func(rel string) error
	visit = func(rel string) error {
		gone := func(err error) bool { return live && rel != "." && errors.Is(err, fs.ErrNotExist) }
		if err := ctx.Err(); err != nil {
			return couldnt("read", f.path(rel), err)
		}
		info, err := f.root.Lstat(rel)
		if gone(err) {
			return nil
		} else if err != nil {
			return couldnt("read", f.path(rel), err)
		}
		switch e := (entry{rel: rel, info: info}); {
		case info.Mode().IsRegular():
			list = append(list, e)
		case info.Mode()&fs.ModeSymlink != 0:
			if e.link, err = f.linkText(rel); gone(err) {
				return nil
			} else if err != nil {
				return err
			}
			list = append(list, e)
		case info.IsDir():
			names, err := f.names(rel)
			if gone(err) {
				return nil
			} else if err != nil {
				return couldnt("read the folder", f.path(rel), err)
			}
			list = append(list, e)
			do.Listed(f.path(rel))
			for _, n := range names {
				if rel != "." || !notData(n) {
					if err := visit(filepath.Join(rel, n)); err != nil {
						return err
					}
				} else if n != workDone && strings.HasSuffix(n, ".new") {
					return neverFinished(f.name)
				}
			}
		default:
			return &problem{named(f.path(rel)) + " isn't a file, a folder or a link, so it can't be copied", errors.ErrUnsupported}
		}
		return nil
	}
	err := visit(".")
	return list, err
}

func (f *folder) names(rel string) ([]string, error) {
	d, err := f.root.Open(rel)
	if err != nil {
		return nil, err
	}
	names, err := d.Readdirnames(-1)
	slices.Sort(names)
	return names, errors.Join(err, d.Close())
}

// linkText is what the link rel says in a copy. It refuses one that points outside the folder, where the new HOPS
// couldn't write.
func (f *folder) linkText(rel string) (string, error) {
	at := f.path(rel)
	text, err := f.root.Readlink(rel)
	if err != nil {
		return "", couldnt("read the link", at, err)
	}
	to, err := filepath.EvalSymlinks(filepath.Join(f.real, rel))
	if errors.Is(err, fs.ErrNotExist) { // it points to nothing; that is no harm, if it is inside
		to = text
		if !filepath.IsAbs(to) {
			to = filepath.Join(f.real, filepath.Dir(rel), to)
		}
		to, err = resolve(to)
	}
	if err != nil {
		return "", couldnt("follow the link", at, err)
	}
	if !inside(f.real, to) {
		return "", &problem{"the link " + named(at) + " points to " + named(to) + ", outside the data folder " + named(f.name),
			errors.ErrUnsupported}
	}
	// One that names the original folder, in full or by going out of it and back in, would leave the copy using the
	// original's files.
	if filepath.IsAbs(text) || !filepath.IsLocal(filepath.Join(filepath.Dir(rel), text)) {
		text, err = filepath.Rel(filepath.Join(f.real, filepath.Dir(rel)), to)
		if err != nil {
			return "", couldnt("follow the link", at, err)
		}
	}
	return text, nil
}

// copyTo copies the folder to to, which mustn't be there, and compares the 2.
func (f *folder) copyTo(ctx context.Context, to string) ([]entry, error) {
	list, err := f.scan(ctx, false)
	if err != nil {
		return nil, err
	}
	// Nobody else may look in until the permissions are set, at the end. Links come after what they point to, as
	// Windows needs, and a folder's time after everything in it.
	for i := range list {
		switch e := &list[i]; {
		case e.info.IsDir():
			err = mkdir(filepath.Join(to, e.rel))
		case e.info.Mode().IsRegular():
			err = f.copyFile(ctx, e, filepath.Join(to, e.rel))
		}
		if err != nil {
			return nil, err
		}
	}
	for _, e := range list {
		if e.info.Mode()&fs.ModeSymlink != 0 {
			if err := os.Symlink(e.link, filepath.Join(to, e.rel)); err != nil {
				return nil, couldnt("copy the link", f.path(e.rel), err)
			}
		}
	}
	for _, e := range slices.Backward(list) {
		if !e.info.IsDir() {
			continue
		}
		dir := filepath.Join(to, e.rel)
		if err := syncDir(dir); err != nil {
			return nil, err
		}
		if err := chmod(dir, e.info.Mode()); err != nil {
			return nil, err
		}
		if err := os.Chtimes(dir, time.Time{}, e.info.ModTime()); err != nil {
			return nil, couldnt("set the time of", dir, err)
		}
	}
	do.Copied(to)
	return list, f.compare(ctx, list, to)
}

// copyFile copies one file, a piece at a time, and keeps the sum of what it read.
func (f *folder) copyFile(ctx context.Context, e *entry, to string) error {
	out, err := do.Create(to)
	if err != nil {
		return couldnt("make", to, err)
	}
	defer func() { _ = out.Close() }() // on the way out with an error; the close that counts is below
	e.sum, err = f.read(ctx, *e, func(piece []byte) error {
		if _, err := out.Write(piece); err != nil {
			return couldnt("copy", f.path(e.rel), err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := chmod(to, e.info.Mode()); err != nil {
		return err
	}
	if err := os.Chtimes(to, time.Time{}, e.info.ModTime()); err != nil {
		return couldnt("set the time of", to, err)
	}
	if err := errors.Join(do.Sync(out), out.Close()); err != nil {
		return couldnt("copy", f.path(e.rel), err)
	}
	return nil
}

// read gives each piece of the file e to each, and returns the sum of it all.
func (f *folder) read(ctx context.Context, e entry, each func([]byte) error) (sum [sha256.Size]byte, err error) {
	at := f.path(e.rel)
	in, err := f.root.Open(e.rel)
	if err != nil {
		return sum, couldnt("read", at, err)
	}
	defer func() { _ = in.Close() }() // it was only read
	h, piece := sha256.New(), make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return sum, couldnt("copy", at, err)
		}
		n, err := in.Read(piece)
		h.Write(piece[:n])
		if werr := each(piece[:n]); werr != nil {
			return sum, werr
		}
		if errors.Is(err, io.EOF) {
			return [sha256.Size]byte(h.Sum(nil)), nil
		}
		if err != nil {
			return sum, couldnt("read", at, err)
		}
	}
}

// compare reads the original again, and then the copy, and wants both to be what was copied.
func (f *folder) compare(ctx context.Context, list []entry, to string) error {
	if rel, err := f.differs(ctx, list, true); err != nil {
		return err
	} else if rel != "" {
		return changed(f.path(rel))
	}
	made, err := openFolder(to)
	if err != nil {
		return err
	}
	defer made.close()
	if rel, err := made.differs(ctx, list, false); err != nil {
		return err
	} else if rel != "" {
		return &problem{"the copy of " + named(f.path(rel)) + " isn't the same as the original", errDifferent}
	}
	return nil
}

var (
	errChanged   = errors.New("it changed while it was being copied")
	errDifferent = errors.New("the copy is different")
)

func changed(path string) error {
	return &problem{named(path) + " changed while it was being copied, so something is still using this folder", errChanged}
}

// differs is the first name in the folder, now, that isn't as it is in list; "" when all are. original: it is the
// folder that was copied, so a file with another time was written to, and a link is as it was read.
func (f *folder) differs(ctx context.Context, list []entry, original bool) (string, error) {
	scanned, err := f.scan(ctx, false)
	if err != nil {
		return "", err
	}
	now := make(map[string]entry, len(scanned))
	for _, e := range scanned {
		now[e.rel] = e
	}
	for _, was := range list {
		e, there := now[was.rel]
		if !there || e.info.Mode() != was.info.Mode() || e.link != was.link {
			return was.rel, nil
		}
		delete(now, was.rel)
		if !was.info.Mode().IsRegular() {
			continue
		}
		if e.info.Size() != was.info.Size() || original && !e.info.ModTime().Equal(was.info.ModTime()) {
			return was.rel, nil
		}
		sum, err := f.read(ctx, e, func([]byte) error { return nil })
		if err != nil {
			return "", err
		}
		if sum != was.sum {
			return was.rel, nil
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(now)) {
		return rel, nil // it wasn't there before
	}
	return "", nil
}

func treeOf(list []entry) Tree {
	var t Tree
	for _, e := range list {
		if e.info.IsDir() {
			continue
		}
		t.Files++
		if e.info.Mode().IsRegular() {
			t.Bytes += e.info.Size()
			if e.info.ModTime().After(t.Newest) {
				t.Newest = e.info.ModTime()
			}
		}
	}
	return t
}

// FreeSpace is how many bytes can still be written to the disk dir is on, or will be on when dir isn't there yet.
func FreeSpace(dir string) (int64, error) {
	at, err := filepath.Abs(dir)
	for err == nil {
		var n int64
		if n, err = freeBytes(at); err == nil {
			return n, nil
		}
		if up := filepath.Dir(at); errors.Is(err, fs.ErrNotExist) && up != at {
			at, err = up, nil
		}
	}
	return 0, couldnt("find out how much room there is on the disk of", dir, err)
}

// realFolder is the folder path with every link followed.
func realFolder(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", couldnt("read the folder", path, err)
	}
	if info, err := os.Stat(real); err != nil {
		return "", couldnt("read the folder", path, err)
	} else if !info.IsDir() {
		return "", notAFolder(path)
	}
	return real, nil
}

// resolve is path with the links in it followed, as far as it is there.
func resolve(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if up := filepath.Dir(path); errors.Is(err, fs.ErrNotExist) && up != path {
		real, err = resolve(up)
		return filepath.Join(real, filepath.Base(path)), err
	}
	return real, err
}

// inside: p is dir, or somewhere in it.
func inside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && filepath.IsLocal(rel)
}

// apart is an error when one of the folders is src, or is in it, or has it in it.
func apart(src string, others ...string) error {
	a, err := resolve(src)
	if err != nil {
		return couldnt("find", src, err)
	}
	for _, o := range others {
		b, err := resolve(o)
		if err != nil {
			return couldnt("find", o, err)
		}
		if inside(a, b) || inside(b, a) {
			return &problem{named(src) + " and " + named(o) + " have to be 2 separate folders, neither inside the other", errors.ErrUnsupported}
		}
	}
	return nil
}

// exists: something is there, be it a link that points to nothing. Not being able to look is an error, never "no".
func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, couldnt("look at", path, err)
	}
	return true, nil
}

// do is each change made to the disk, so that a test can make any one of them fail; Listed and Copied do nothing but
// let a test change a folder at that moment.
var do = struct {
	Rename    func(from, to string) error
	Mkdir     func(dir string, mode fs.FileMode) error
	Create    func(file string) (*os.File, error)
	Chmod     func(path string, mode fs.FileMode) error
	RemoveAll func(path string) error
	Sync      func(file *os.File) error
	SyncDir   func(dir string) error
	Listed    func(dir string)
	Copied    func(to string)
}{
	Rename: os.Rename,
	Mkdir:  os.Mkdir,
	Create: func(file string) (*os.File, error) {
		return os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- in a folder this program has just made
	},
	Chmod:     os.Chmod,
	RemoveAll: os.RemoveAll,
	Sync:      (*os.File).Sync,
	SyncDir:   restoreswap.SyncDir,
	Listed:    func(string) {},
	Copied:    func(string) {},
}

func rename(from, to string) error {
	if err := do.Rename(from, to); err != nil {
		return &problem{"couldn't rename " + named(from) + " to " + named(to) + ": " + why(err), err}
	}
	return nil
}

func mkdir(dir string) error {
	err := do.Mkdir(dir, 0o700)
	if errors.Is(err, fs.ErrNotExist) {
		return &problem{"couldn't make the folder " + named(dir) + ": the folder it goes in isn't there", err}
	}
	if err != nil {
		return couldnt("make the folder", dir, err)
	}
	return nil
}

func chmod(path string, mode fs.FileMode) error {
	if err := do.Chmod(path, mode&(fs.ModePerm|fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky)); err != nil {
		return couldnt("set the permissions of", path, err)
	}
	return nil
}

func syncDir(dir string) error {
	if err := do.SyncDir(dir); err != nil {
		return couldnt("finish writing the folder", dir, err)
	}
	return nil
}

// problem is an error in words for the admin. The cause isn't in the words as the system wrote it, but is kept for
// errors.Is: syscall.ENOSPC (on Windows too), fs.ErrPermission, fs.ErrNotExist, fs.ErrExist, context.Canceled.
type problem struct {
	text  string
	cause error
}

func (p *problem) Error() string        { return p.text }
func (p *problem) Unwrap() error        { return p.cause }
func (p *problem) Is(target error) bool { return target == syscall.ENOSPC && diskFull(p.cause) }

// couldnt is the one shape of a failure: couldnt("read", "/x", err) is `couldn't read "/x": the disk is full`.
func couldnt(what, path string, err error) error {
	return &problem{"couldn't " + what + " " + named(path) + ": " + why(err), err}
}

func notAFolder(path string) error {
	return &problem{named(path) + " isn't a folder", syscall.ENOTDIR}
}

// also is a failure followed by another, while putting things back after it.
func also(err, then error) error {
	return &problem{err.Error() + ". Then this failed too: " + then.Error(), errors.Join(err, then)}
}

// wholeIn adds where the data is.
func wholeIn(err error, what, dir string) error {
	return &problem{err.Error() + ". Nothing is lost: " + what + " is whole in " + named(dir), err}
}

// why is the cause in plain words, or the system's own when it isn't a common one: nobody could act on "unknown".
func why(err error) string {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "it was stopped"
	case errors.Is(err, syscall.ENOSPC), diskFull(err):
		return "the disk is full"
	case errors.Is(err, syscall.EDQUOT):
		return "the disk quota is used up"
	case errors.Is(err, syscall.EROFS):
		return "the disk is read-only"
	case errors.Is(err, fs.ErrPermission):
		return "this computer doesn't allow it"
	case errors.Is(err, fs.ErrNotExist):
		return "it isn't there"
	case errors.Is(err, fs.ErrExist):
		return "there is already something there"
	}
	for { // without the call and the path, which the message has said
		in := errors.Unwrap(err)
		if in == nil {
			return fmt.Sprintf("this computer's reason is %q", err.Error())
		}
		err = in
	}
}

// named is a name in quote marks, with any character in it that wouldn't show, or that a terminal would act on,
// spelled out.
func named(s string) string {
	if !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsGraphic(r) }) {
		return strconv.Quote(s)
	}
	return `"` + s + `"`
}

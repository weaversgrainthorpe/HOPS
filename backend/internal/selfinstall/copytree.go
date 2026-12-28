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
	Bytes  int64     // the size of the files, as they are listed; Room is what to compare with FreeSpace
	Newest time.Time // when a file in it last changed; zero when it has none
	// Room is what a copy needs on a disk: every file rounded up to whole blocks of 4 KB, and 4 KB more for each file,
	// folder and link.
	Room int64
	// Backups is the part of Room that is in HOPS's folder with backups, at the top.
	Backups int64
	// LeftOut is what isn't part of the data and isn't empty, or couldn't be looked into: the disk's own lost+found. It
	// isn't in the numbers above, nor in a copy.
	LeftOut []string
	// Relinked is how many links name the original folder, in full or by going out of it and back in. In a copy they
	// are written anew, to point to the same place in the copy.
	Relinked int
}

// Measure says what the data folder dir holds, and refuses one that couldn't be copied: it names a link that points
// outside dir, and anything that isn't a file, a folder or a link. HOPS may be running: a file it deletes meanwhile
// isn't counted. ErrUnfinished: a copy into dir was interrupted, so what it holds isn't whole.
//
// The folder lost+found at the top of a disk is the disk's own, never HOPS's: it is never counted, copied or moved. One
// that isn't empty is in LeftOut.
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
	return list.tree(), nil
}

// CopyTree copies the data folder src to dst, which mustn't be there, or must be an empty folder (a disk mounted there,
// say). It is made under another name (dst+".new", or a folder inside dst when dst is there already), each file is
// compared with the original by SHA-256 and written to the disk, and only then does it get its name. src is only read;
// a change to it meanwhile is an error, as something is still using it. On any error, a *Leftover apart, dst is as it
// was and no part copy is left; one that couldn't be removed is named, and the next CopyTree removes it.
//
// The copy has the names, the times and the 9 ordinary permissions (read, write and run) of the original. Not copied: the
// set-uid, set-gid and sticky bits, a link's own time, access lists and other extended attributes. Its owner is whoever
// runs this, and nobody else can look into it until it has been compared. A link inside src is copied as a link that
// points to the same place in the copy. Tree says what was left out, and how many links were written anew.
//
// comparing, unless it is nil, is called once: when everything is copied and the comparing begins, which takes about as
// long again.
func CopyTree(ctx context.Context, src, dst string, comparing func()) (Tree, error) {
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
	if err := Settle(dst); err != nil {
		return Tree{}, err
	}
	if there, err := exists(dst); err != nil {
		return Tree{}, err
	} else if there {
		return from.copyInto(ctx, dst, comparing)
	}
	if err := do.RemoveAll(half); err != nil { // from a copy that was interrupted; never taken for a whole one
		return Tree{}, couldnt("remove the unfinished copy in", half, err)
	}
	list, err := from.copyTo(ctx, half, comparing)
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
	return list.tree(), nil
}

// copyInto is CopyTree to a folder that is there and must be empty.
func (f *folder) copyInto(ctx context.Context, dst string, comparing func()) (Tree, error) {
	real, err := realFolder(dst)
	if err != nil {
		return Tree{}, err
	}
	if names, err := contents(real); err != nil {
		return Tree{}, err
	} else if len(names) > 0 {
		return Tree{}, &problem{"there is already something in " + named(dst), fs.ErrExist}
	}
	list, err := f.placeInside(ctx, real, comparing)
	if left := (*Leftover)(nil); err != nil && !errors.As(err, &left) {
		if back := settle(real); back != nil {
			err = also(err, back)
		}
		return Tree{}, err
	}
	return list.tree(), err
}

// Swap puts the data folder newDir in dst's place, and what was in dst (if it is there) in aside, which mustn't be
// there. Each is renamed. When dst can't be renamed (a disk is mounted there, or it is a link to a folder elsewhere),
// its contents are copied to aside and newDir's are copied into it, each compared by SHA-256, and newDir is then
// removed. That needs free, on dst's disk, the Room of newDir, as what is in dst stays until the end; and, on aside's
// disk, the Room of dst. (When both are on one disk, the 2 together.) Where dst came with a container's image, its disk needs
// the Room of dst once more: renaming one of the image's files writes a copy of it. What was copied belongs to whoever runs this, so
// the caller gives dst and aside their owner after a Swap, not only before it. dst's own lost+found stays in it.
//
// On an error nothing has changed: dst and newDir are as they were, and the error says so by naming the folder the old
// data is whole in. That folder is dst, or aside in the one bad case: putting dst back failed too, and the new data is
// then in newDir or dst. (With nothing in dst before, it is the new data that is named.) The one error that comes with
// the swap done is a *Leftover: a newDir that was copied and can't be renamed, to be removed, always gives one.
//
// After a power cut partway, dst isn't there (aside and newDir are then both whole), or gives ErrUnfinished, or is whole.
// The next Swap or CopyTree to dst, or Settle, first puts back what was in it. Run again with the same 3 folders, Swap
// does that much and then may refuse, as aside is there: it can't know that nothing else has put it there.
func Swap(newDir, dst, aside string) error {
	for _, p := range []*string{&newDir, &dst, &aside} {
		full, err := filepath.Abs(*p)
		if err != nil {
			return couldnt("find", *p, err)
		}
		*p = full
	}
	if err := Settle(dst); err != nil {
		return err
	}
	for _, dir := range []string{newDir, aside} {
		if err := clearUnneeded(dir); err != nil {
			return err
		}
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

// errCantRename: one of the folders can't be renamed, and nothing is (any other rename is undone). A mount point is
// EBUSY; EXDEV is a folder that came with a container's image.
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
	copyInstead := len(steps) > 1 && done < len(steps) && (errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.EXDEV))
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
	if copyInstead {
		return errCantRename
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
	if left, err := from.leftOut(); err != nil {
		return wholeIn(err, old, dst)
	} else if left != "" { // newDir is removed at the end
		return wholeIn(&problem{named(left) + " isn't part of HOPS's data and isn't empty, so it won't be copied, or deleted. " +
			"Move it somewhere else first", errors.ErrUnsupported}, old, dst)
	}
	if _, err := CopyTree(ctx, real, aside, nil); err != nil {
		return wholeIn(err, old, dst)
	}
	_, err = from.placeInside(ctx, real, nil)
	var left *Leftover
	if err != nil && !errors.As(err, &left) {
		if back := settle(real); back != nil {
			return wholeIn(also(err, back), old, aside)
		}
		if still, extra := discard(aside); extra != nil {
			err = also(err, couldnt("remove the copy in", still, extra))
		}
		return wholeIn(err, old, dst)
	}
	from.close() // Windows can't remove a folder that is open
	if left != nil && left.Unconfirmed {
		left.Folders = append(left.Folders, newDir)
		return left
	}
	if still, err := discard(newDir); err != nil {
		if left == nil {
			left = &Leftover{Err: err}
		}
		left.Folders = append(left.Folders, still)
	}
	if left != nil {
		return left
	}
	return nil
}

// unneeded ends the name a data folder gets before it is removed, so that one that is only partly removed can't be taken
// for a data folder.
const unneeded = ".unneeded"

// discard removes the data folder dir. On an error, still is where it is now: dir, whole, or under its other name.
func discard(dir string) (still string, err error) {
	gone := dir + unneeded
	if err := do.Rename(dir, gone); err != nil {
		return dir, err
	}
	// Until the disk has that name, a power cut can bring the first one back.
	if err := do.SyncDir(filepath.Dir(dir)); err != nil {
		return gone, err
	}
	return gone, do.RemoveAll(gone)
}

// clearUnneeded removes what a discard that was cut off left of dir, or of a folder beside it named after it, such as
// dir.previous.
func clearUnneeded(dir string) error {
	all, err := os.ReadDir(filepath.Dir(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return couldnt("read the folder", filepath.Dir(dir), err)
	}
	for _, e := range all {
		if strings.HasPrefix(e.Name(), filepath.Base(dir)+".") && strings.HasSuffix(e.Name(), unneeded) {
			p := filepath.Join(filepath.Dir(dir), e.Name())
			if err := do.RemoveAll(p); err != nil {
				return couldnt("remove the copy that is no longer needed in", p, err)
			}
		}
	}
	return nil
}

// Leftover is the one error that comes with the work done: the data is in place, checked and whole, but a folder that
// was only needed on the way is still there. It holds a copy of the data.
type Leftover struct {
	Folders []string
	Err     error
	// Unconfirmed: the disk didn't say that it has kept the change, so the folders were kept on purpose. A power cut
	// could still undo it. Otherwise, they couldn't be removed.
	Unconfirmed bool
}

func (l *Leftover) Error() string {
	all := make([]string, len(l.Folders))
	for i, f := range l.Folders {
		all[i] = named(f)
	}
	folders := strings.Join(all, " and ")
	if l.Unconfirmed {
		return "the data is in place, but the disk didn't confirm that it has kept it: " + why(l.Err) +
			". Nothing was deleted: the copies used on the way are still in " + folders +
			". Restart this computer, check that HOPS opens with everything in it, and then you can delete them"
	}
	return "the data is in place, but a copy that is no longer needed couldn't be removed: " + why(l.Err) +
		". You can delete " + folders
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

	database  = "hops.db"
	lostFound = "lost+found"
)

// LinkOut refuses a link in a data folder that points outside it, where the new HOPS couldn't write.
type LinkOut struct{ Link, Target, Folder string }

func (l *LinkOut) Error() string {
	return "the link " + named(l.Link) + " points to " + named(l.Target) + ", outside the data folder " + named(l.Folder)
}

func (l *LinkOut) Unwrap() error { return errors.ErrUnsupported }

// NotAFile refuses a pipe, a socket or a device in a data folder: there is nothing in one to copy.
type NotAFile struct{ Path string }

func (n *NotAFile) Error() string {
	return named(n.Path) + " isn't a file, a folder or a link, so it can't be copied"
}

func (n *NotAFile) Unwrap() error { return errors.ErrUnsupported }

// ErrUnfinished: a copy into the folder was interrupted, so what it holds isn't whole.
var ErrUnfinished = errors.New("a copy into this folder was never finished")

func neverFinished(dir string) error {
	return &problem{"an earlier copy into " + named(dir) + " was never finished, so it isn't whole", ErrUnfinished}
}

// placeInside copies f into dst, a folder that stays, in place of what it holds. After an error that isn't a
// *Leftover, settle puts dst back.
func (f *folder) placeInside(ctx context.Context, dst string, comparing func()) (*listing, error) {
	info, err := os.Stat(dst)
	if err != nil {
		return nil, couldnt("look at", dst, err)
	}
	work := filepath.Join(dst, workCopying)
	if err := mkdir(work); err != nil {
		return nil, err
	}
	list, err := f.copyTo(ctx, filepath.Join(work, "new"), comparing)
	if err != nil {
		return nil, err
	}
	// old/ keeps dst's own permissions too, and new/ has the new ones.
	if err := mkdir(filepath.Join(work, "old")); err != nil {
		return nil, err
	}
	if err := chmodAll(filepath.Join(work, "old"), info.Mode()); err != nil {
		return nil, err
	}
	if err := syncDir(work); err != nil {
		return nil, err
	}
	if work, err = nowAt(dst, workCopying, workClearing); err != nil {
		return nil, err
	}
	if err := moveAll(dst, filepath.Join(work, "old"), work); err != nil {
		return nil, err
	}
	if work, err = nowAt(dst, workClearing, workFilling); err != nil {
		return nil, err
	}
	if err := moveAll(filepath.Join(work, "new"), dst, work); err != nil {
		return nil, err
	}
	if err := chmod(dst, list.entries[0].info.Mode()); err != nil {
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
		return list, &Leftover{Folders: []string{done}, Err: err, Unconfirmed: true}
	}
	if err := do.RemoveAll(done); err != nil {
		return list, &Leftover{Folders: []string{done}, Err: err}
	}
	return list, nil
}

// Settle puts the data folder dst right when a Swap or CopyTree into it was cut off: it then holds exactly what it held
// before, or, if the new data was all in place, that. nil: it is whole now, or there was nothing to put right, or no dst.
// It then clears what is left of a folder beside dst that was being removed; if only that fails, the error names it.
func Settle(dst string) error {
	dst, err := filepath.Abs(dst)
	if err != nil {
		return couldnt("find", dst, err)
	}
	if there, err := exists(dst); err != nil {
		return err
	} else if !there {
		return clearUnneeded(dst)
	}
	real, err := realFolder(dst)
	if err != nil {
		return err
	}
	if _, err := unfinished(real); err != nil {
		return err // nothing has been touched
	}
	err = settle(real)
	if err == nil {
		return clearUnneeded(dst)
	}
	const all = ". Nothing is lost: all of the data is in "
	at, aerr := unfinished(real)
	if aerr == nil && (at == workClearing || at == workFilling) && !emptyOrGone(filepath.Join(real, at, "old")) {
		return &problem{err.Error() + all + named(dst) + ", some of it in the folder " + named(filepath.Join(real, at)) +
			", so don't delete that", err}
	}
	return &problem{err.Error() + all + named(dst), err}
}

// emptyOrGone is false when it can't be told.
func emptyOrGone(dir string) bool {
	in, err := os.ReadDir(dir)
	return err == nil && len(in) == 0 || errors.Is(err, fs.ErrNotExist)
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
		if err := moveAll(dst, filepath.Join(work, "new"), work); err != nil {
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
			if err := moveAll(old, dst, work); err != nil {
				return err
			}
			if err := chmodAll(dst, info.Mode()); err != nil {
				return err
			}
		}
	}
	// The disk has to have it all, and the name of the stage, before anything is removed: a power cut could otherwise
	// bring back an earlier stage, with part of what undoing it needs gone.
	if err := syncDir(dst); err != nil {
		return err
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

// moveAll moves everything in from into to, one of which is inside the other; work is the work folder. The database is
// the first to leave the data folder and the last to arrive in it.
func moveAll(from, to, work string) error {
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
		if err := move(filepath.Join(from, n), filepath.Join(to, n), work); err != nil {
			return err
		}
	}
	if err := syncDir(to); err != nil {
		return err
	}
	return syncDir(from)
}

// move renames from to to. A folder that came with a container's image can't be renamed (EXDEV), though the files in it
// can: then to is made, and what is in from is moved into it, and so on down. (The system writes a copy of an image's file
// to rename it, which needs room, but it does that by itself and in one step.) So when this is cut off, each file is in
// one of the 2, and moving either way finishes it: to is then there already.
func move(from, to, work string) error {
	err := rename(from, to)
	if !errors.Is(err, syscall.EXDEV) && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, lerr := os.Lstat(from)
	if lerr != nil || !info.IsDir() {
		return err
	}
	there, err := exists(to)
	if err != nil {
		return err
	}
	if !there {
		// It gets its owner and permissions before it gets its name, so one that is there always has them.
		made := filepath.Join(work, "folder.new")
		if err := do.RemoveAll(made); err != nil {
			return couldnt("remove the unfinished folder", made, err)
		}
		if err := mkdir(made); err != nil {
			return err
		}
		if err := do.Own(made, info); err != nil {
			return couldnt("set the owner of", made, err)
		}
		if err := chmodAll(made, info.Mode()); err != nil {
			return err
		}
		if err := rename(made, to); err != nil {
			return err
		}
	}
	in, err := os.ReadDir(from)
	if err != nil {
		return couldnt("read the folder", from, err)
	}
	for _, e := range in {
		if err := move(filepath.Join(from, e.Name()), filepath.Join(to, e.Name()), work); err != nil {
			return err
		}
	}
	if err := syncDir(to); err != nil {
		return err
	}
	if err := do.Remove(from); err != nil { // only ever an empty folder
		return couldnt("remove the empty folder", from, err)
	}
	return nil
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
	case lostFound, workCopying, workClearing, workFilling, workDone:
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
	anew bool              // for a link: that isn't what the original says
	sum  [sha256.Size]byte // for a file: of the content that was copied
}

// listing is a data folder, and the path of its lost+found when that isn't empty.
type listing struct {
	entries []entry
	leftOut string
}

// scan lists the folder, each folder before what is in it, and refuses anything that can't be copied. live: HOPS may be
// running, so something that was there a moment ago and isn't now is left out; otherwise that is an error.
func (f *folder) scan(ctx context.Context, live bool) (*listing, error) {
	list := &listing{}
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
		do.Looked(f.path(rel))
		if isJunction(info) {
			return f.junction(rel)
		}
		switch e := (entry{rel: rel, info: info}); {
		case info.Mode().IsRegular():
			list.entries = append(list.entries, e)
		case info.Mode()&fs.ModeSymlink != 0:
			if e.link, e.anew, err = f.linkText(rel); gone(err) {
				return nil
			} else if err != nil {
				return err
			}
			list.entries = append(list.entries, e)
		case info.IsDir():
			names, err := f.names(rel, info)
			if gone(err) {
				return nil
			} else if errors.Is(err, errChanged) {
				return changed(f.path(rel), live)
			} else if err != nil {
				return couldnt("read the folder", f.path(rel), err)
			}
			list.entries = append(list.entries, e)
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
			return &NotAFile{f.path(rel)}
		}
		return nil
	}
	if err := visit("."); err != nil {
		return nil, err
	}
	var err error
	list.leftOut, err = f.leftOut()
	return list, err
}

// leftOut is the path of the folder's lost+found, "" when it has none or that is empty. One that can't be looked into
// may hold something.
func (f *folder) leftOut() (string, error) {
	info, err := f.root.Lstat(lostFound)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", couldnt("look at", f.path(lostFound), err)
	}
	if info.IsDir() {
		if names, err := f.names(lostFound, info); err == nil && len(names) == 0 {
			return "", nil
		}
	}
	return f.path(lostFound), nil
}

// open opens what was listed as was. errChanged: something else is there now. Opening a pipe would wait, for ever, for
// something to write to it, so that is never waited for.
func (f *folder) open(rel string, was fs.FileInfo) (*os.File, error) {
	in, err := f.root.OpenFile(rel, os.O_RDONLY|dontWait, 0)
	if err != nil {
		return nil, err
	}
	info, err := in.Stat()
	if err == nil && (info.Mode().Type() != was.Mode().Type() || !os.SameFile(info, was)) {
		err = errChanged
	}
	if err != nil {
		_ = in.Close() // nothing was read from it
		return nil, err
	}
	return in, nil
}

// names is what is in the folder rel, which was listed as was.
func (f *folder) names(rel string, was fs.FileInfo) ([]string, error) {
	d, err := f.open(rel, was)
	if err != nil {
		return nil, err
	}
	names, err := d.Readdirnames(-1)
	slices.Sort(names)
	return names, errors.Join(err, d.Close())
}

// linkText is what the link rel says in a copy. It refuses one that points outside the folder, where the new HOPS
// couldn't write. anew: that isn't what the original says.
func (f *folder) linkText(rel string) (text string, anew bool, err error) {
	at := f.path(rel)
	text, err = f.root.Readlink(rel)
	if err != nil {
		return "", false, couldnt("read the link", at, err)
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
		return "", false, couldnt("follow the link", at, err)
	}
	if !inside(f.real, to) {
		return "", false, &LinkOut{at, to, f.name}
	}
	// One that names the original folder, in full or by going out of it and back in, would leave the copy using the
	// original's files.
	if filepath.IsAbs(text) || !filepath.IsLocal(filepath.Join(filepath.Dir(rel), text)) {
		anew = true
		text, err = filepath.Rel(filepath.Join(f.real, filepath.Dir(rel)), to)
		if err != nil {
			return "", false, couldnt("follow the link", at, err)
		}
	}
	return text, anew, nil
}

// copyTo copies the folder to to, which mustn't be there, and compares the 2; comparing is as for CopyTree.
func (f *folder) copyTo(ctx context.Context, to string, comparing func()) (*listing, error) {
	list, err := f.scan(ctx, false)
	if err != nil {
		return nil, err
	}
	// Links come after what they point to, as Windows needs, and a folder's permissions and time after everything in
	// it. The top folder's come after the comparison: until then, nobody else may look in.
	for i := range list.entries {
		switch e := &list.entries[i]; {
		case e.info.IsDir():
			err = mkdir(filepath.Join(to, e.rel))
		case e.info.Mode().IsRegular():
			err = f.copyFile(ctx, e, to)
		}
		if err != nil {
			return nil, err
		}
	}
	for _, e := range list.entries {
		if e.info.Mode()&fs.ModeSymlink != 0 {
			if err := os.Symlink(e.link, filepath.Join(to, e.rel)); err != nil {
				return nil, couldntCopy(f.path(e.rel), to, err)
			}
		}
	}
	for _, e := range slices.Backward(list.entries) {
		if e.info.IsDir() && e.rel != "." {
			if err := finishFolder(filepath.Join(to, e.rel), e.info); err != nil {
				return nil, err
			}
		}
	}
	do.Copied(to)
	if comparing != nil {
		comparing()
	}
	if err := f.compare(ctx, list, to); err != nil {
		return nil, err
	}
	return list, finishFolder(to, list.entries[0].info)
}

// finishFolder gives a copied folder the permissions and time of the original, and then has the disk keep it.
func finishFolder(dir string, was fs.FileInfo) error {
	if err := chmod(dir, was.Mode()); err != nil {
		return err
	}
	if err := os.Chtimes(dir, time.Time{}, was.ModTime()); err != nil {
		return couldnt("set the time of", dir, err)
	}
	return syncDir(dir)
}

// copyFile copies one file into the copy in dir, a piece at a time, and keeps the sum of what it read.
func (f *folder) copyFile(ctx context.Context, e *entry, dir string) error {
	to := filepath.Join(dir, e.rel)
	out, err := do.Create(to)
	if err != nil {
		return couldnt("make", to, err)
	}
	defer func() { _ = out.Close() }() // on the way out with an error; the close that counts is below
	e.sum, err = f.read(ctx, *e, func(piece []byte) error {
		if _, err := out.Write(piece); err != nil {
			return couldntCopy(f.path(e.rel), dir, err)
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
		return couldntCopy(f.path(e.rel), dir, err)
	}
	return nil
}

// read gives each piece of the file e to each, and returns the sum of it all.
func (f *folder) read(ctx context.Context, e entry, each func([]byte) error) (sum [sha256.Size]byte, err error) {
	at := f.path(e.rel)
	in, err := f.open(e.rel, e.info)
	if errors.Is(err, errChanged) {
		return sum, changed(at, false)
	}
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
func (f *folder) compare(ctx context.Context, list *listing, to string) error {
	if rel, err := f.differs(ctx, list, true); err != nil {
		return err
	} else if rel != "" {
		return changed(f.path(rel), false)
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
	errChanged   = errors.New("it changed")
	errDifferent = errors.New("the copy is different")
)

// changed names what wasn't left alone. measured: it was only being measured.
func changed(path string, measured bool) error {
	doing := "copied"
	if measured {
		doing = "measured"
	}
	return &problem{named(path) + " changed while it was being " + doing + ", so something is still using this folder", errChanged}
}

// differs is the first name in the folder, now, that isn't as it is in list; "" when all are. original: it is the
// folder that was copied, so a file with another time was written to. Otherwise it is the copy, whose top folder doesn't
// have its permissions yet.
func (f *folder) differs(ctx context.Context, list *listing, original bool) (string, error) {
	scanned, err := f.scan(ctx, false)
	if err != nil {
		return "", err
	}
	now := make(map[string]entry, len(scanned.entries))
	for _, e := range scanned.entries {
		now[e.rel] = e
	}
	for _, was := range list.entries {
		e, there := now[was.rel]
		if !there || e.info.Mode().Type() != was.info.Mode().Type() || e.link != was.link {
			return was.rel, nil
		}
		if e.info.Mode().Perm() != was.info.Mode().Perm() && (original || was.rel != ".") {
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

func (l *listing) tree() Tree {
	const block = 4096
	var t Tree
	if l.leftOut != "" {
		t.LeftOut = []string{l.leftOut}
	}
	for _, e := range l.entries {
		room := int64(block)
		if e.info.Mode().IsRegular() {
			room += (e.info.Size() + block - 1) / block * block
		}
		t.Room += room
		if top, _, _ := strings.Cut(filepath.ToSlash(e.rel), "/"); top == "backups" {
			t.Backups += room
		}
		if e.info.IsDir() {
			continue
		}
		t.Files++
		if e.anew {
			t.Relinked++
		}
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
// Compare it with a Tree's Room, not its Bytes.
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

// do is each change made to the disk, so that a test can make any one of them fail; Looked and Copied do nothing but
// let a test change a folder at that moment.
var do = struct {
	Rename    func(from, to string) error
	Mkdir     func(dir string, mode fs.FileMode) error
	Create    func(file string) (*os.File, error)
	Chmod     func(path string, mode fs.FileMode) error
	RemoveAll func(path string) error
	Sync      func(file *os.File) error
	SyncDir   func(dir string) error
	Remove    func(path string) error
	Own       func(path string, like fs.FileInfo) error
	Looked    func(path string)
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
	Remove:    os.Remove,
	Own:       ownAs,
	Looked:    func(string) {},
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

// chmod is for a copy, which root owns: a set-uid file in it would run as root. So it sets the 9 ordinary permissions only.
func chmod(path string, mode fs.FileMode) error { return chmodAll(path, mode.Perm()) }

// chmodAll is for a folder that stays, or is moved: it keeps the rest of what its owner set too.
func chmodAll(path string, mode fs.FileMode) error {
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

// couldntCopy names the folder the copy goes to as well: a full disk is that one's.
func couldntCopy(path, to string, err error) error {
	return &problem{"couldn't copy " + named(path) + " to " + named(to) + ": " + why(err), err}
}

func notAFolder(path string) error {
	return &problem{named(path) + " isn't a folder", syscall.ENOTDIR}
}

// also is a failure followed by another, while putting things back after it.
func also(err, then error) error {
	return &problem{err.Error() + ". Then this failed too: " + then.Error(), errors.Join(err, then)}
}

// whole is a failure, and where the data is after it.
type whole struct {
	problem
	failure error // without where the data is
}

// wholeIn adds where the data is.
func wholeIn(err error, what, dir string) error {
	return &whole{problem{err.Error() + ". Nothing is lost: " + what + " is whole in " + named(dir), err}, err}
}

// why is the cause in plain words, or the system's own when it isn't a common one: nobody could act on "unknown".
func why(err error) string {
	said := (*inWords)(nil)
	switch {
	case errors.As(err, &said):
		return said.text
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

// inWords is a cause that is in words for the admin already, which say more than the system's own reason.
type inWords struct {
	text  string
	cause error
}

func (w *inWords) Error() string { return w.text }
func (w *inWords) Unwrap() error { return w.cause }

// named is a name in quote marks, with any character in it that wouldn't show, or that a terminal would act on,
// spelled out.
func named(s string) string {
	if !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsGraphic(r) }) {
		return strconv.Quote(s)
	}
	return `"` + s + `"`
}

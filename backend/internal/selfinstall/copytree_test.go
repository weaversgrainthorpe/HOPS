package selfinstall

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// tempDir is t.TempDir() by its real name (on a Mac, the temporary folder is reached through a link).
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	return dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var longAgo = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// put writes a file (and the folders it is in) with a mode and a time of its own.
func put(t *testing.T, dir, name, content string, mode fs.FileMode, at time.Time) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	must(t, os.MkdirAll(filepath.Dir(p), 0o750))
	must(t, os.WriteFile(p, []byte(content), 0o600))
	must(t, os.Chmod(p, mode))
	must(t, os.Chtimes(p, at, at))
}

// dataFolder makes a data folder like a real one: 6 files, an empty folder, a file with nothing in it, names with
// spaces and accents, several modes, and times long ago, folders included. mark is in its database.
func dataFolder(t *testing.T, dir, mark string) {
	t.Helper()
	put(t, dir, "hops.db", "database "+mark, 0o600, longAgo.Add(3*time.Hour))
	put(t, dir, "hops.db-wal", "log "+mark, 0o600, longAgo.Add(2*time.Hour))
	put(t, dir, "icons/deep/er/one.png", strings.Repeat(mark, 100_000), 0o644, longAgo)
	put(t, dir, "icons/ spaced 'name' é.svg", "<svg/>", 0o640, longAgo.Add(time.Hour))
	put(t, dir, "icons/nothing.svg", "", 0o444, longAgo)
	put(t, dir, mark+".txt", mark, 0o600, longAgo)
	must(t, os.Mkdir(filepath.Join(dir, "backups"), 0o700))
	for _, d := range []string{"backups", "icons/deep/er", "icons/deep", "icons", "."} {
		must(t, os.Chtimes(filepath.Join(dir, filepath.FromSlash(d)), longAgo, longAgo))
	}
	must(t, os.Chmod(filepath.Join(dir, "icons"), 0o755))
	must(t, os.Chmod(dir, 0o750))
}

// snapshot is everything about a folder that a copy keeps: every name with its kind, mode, time and content.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	must(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			to, err := os.Readlink(p)
			if err != nil {
				return err
			}
			all[rel] = "link to " + to
		case info.IsDir():
			all[rel] = fmt.Sprint(info.Mode(), info.ModTime().UTC())
		default:
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			all[rel] = fmt.Sprintf("%v %v %x", info.Mode(), info.ModTime().UTC(), sha256.Sum256(b))
		}
		return nil
	}))
	return all
}

// sameTree fails the test unless got is exactly want. The folder's own time is left out when it says so: a folder that
// can't be renamed is filled, which is a change to it.
func sameTree(t *testing.T, what string, got, want map[string]string, ownTime bool) {
	t.Helper()
	if d := difference(got, want, ownTime); d != "" {
		t.Errorf("%s isn't the same: %s", what, d)
	}
}

func difference(got, want map[string]string, ownTime bool) string {
	names := slices.Sorted(maps.Keys(want))
	for n := range got {
		if _, ok := want[n]; !ok {
			names = append(names, n)
		}
	}
	for _, n := range names {
		g, w := got[n], want[n]
		if n == "." && !ownTime {
			g, _, _ = strings.Cut(g, " ")
			w, _, _ = strings.Cut(w, " ")
		}
		if g != w {
			return fmt.Sprintf("%q is %q, want %q", n, g, w)
		}
	}
	return ""
}

func absent(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is there (%v), want nothing", p, err)
		}
	}
}

func names(t *testing.T, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one naming %q", words)
	}
	for _, w := range words {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("the error doesn't name %q: %v", w, err)
		}
	}
}

// seams puts the real steps back when the test ends.
func seams(t *testing.T) {
	t.Helper()
	was := do
	t.Cleanup(func() { do = was })
}

// quick is for a test that copies hundreds of times: nothing waits for the disk.
func quick(t *testing.T) {
	t.Helper()
	seams(t)
	do.Sync = func(*os.File) error { return nil }
	do.SyncDir = func(string) error { return nil }
}

func TestCopyTree_SameBytes(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "old data"), filepath.Join(dir, "hops")
	dataFolder(t, src, "a")
	got, err := CopyTree(t.Context(), src, dst)
	must(t, err)
	sameTree(t, "the copy", snapshot(t, dst), snapshot(t, src), true)
	want := Tree{Files: 6, Bytes: int64(len("database a") + len("log a") + 100_000 + len("<svg/>") + 1), Newest: longAgo.Add(3 * time.Hour)}
	if got.Files != want.Files || got.Bytes != want.Bytes || !got.Newest.Equal(want.Newest) {
		t.Errorf("CopyTree = %+v, want %+v", got, want)
	}
	measured, err := Measure(src)
	must(t, err)
	if measured != got {
		t.Errorf("Measure = %+v, CopyTree = %+v", measured, got)
	}
	absent(t, dst+".new")
}

// The data folder may itself be a link to where the data really is.
func TestCopyTree_FolderIsALink(t *testing.T) {
	dir := tempDir(t)
	real, src, dst := filepath.Join(dir, "disk", "hops"), filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, real, "a")
	link(t, real, src)
	_, err := CopyTree(t.Context(), src, dst)
	must(t, err)
	sameTree(t, "the copy", snapshot(t, dst), snapshot(t, real), true)
}

// link makes a link (on Windows, that takes an administrator, or Developer Mode turned on).
func link(t *testing.T, to, at string) {
	t.Helper()
	must(t, os.Symlink(to, at))
}

func TestCopyTree_SourceUntouched(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	before := snapshot(t, src)
	_, err := CopyTree(t.Context(), src, dst)
	must(t, err)
	sameTree(t, "the original", snapshot(t, src), before, true)
}

// stops is a context that is cancelled the nth time it is looked at, so a stop falls at every point of a copy.
type stops struct {
	context.Context
	left int
}

func (s *stops) Err() error {
	if s.left--; s.left < 0 {
		return context.Canceled
	}
	return nil
}

func TestCopyTree_StoppedPartway(t *testing.T) {
	quick(t)
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	before := snapshot(t, src)
	for n := 0; ; n++ {
		_, err := CopyTree(&stops{t.Context(), n}, src, dst)
		if err == nil {
			if n < 20 {
				t.Errorf("a stop was looked for only %d times, less than once a file and a step", n)
			}
			break
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("stopped at look %d: %v, want context.Canceled", n, err)
		}
		absent(t, dst, dst+".new")
	}
	sameTree(t, "the original", snapshot(t, src), before, true)
}

// Whatever step fails, dst is as it was: not there, or the empty folder it was.
func TestCopyTree_FailsBetweenItsSteps(t *testing.T) {
	quick(t)
	real := do
	for _, there := range []bool{false, true} {
		for fail := 1; ; fail++ {
			dir := tempDir(t)
			src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "hops")
			dataFolder(t, src, "a")
			before := snapshot(t, src)
			if there {
				must(t, os.MkdirAll(filepath.Join(dst, "lost+found"), 0o700))
			}
			failed := false
			everyStep(func(n int) error {
				if n == fail {
					failed = true
					return syscall.ENOSPC
				}
				return nil
			})
			_, err := CopyTree(t.Context(), src, dst)
			do = real
			sameTree(t, "the original", snapshot(t, src), before, true)
			if !failed {
				must(t, err)
				break
			}
			if !errors.Is(err, syscall.ENOSPC) {
				t.Errorf("step %d: %v, want ENOSPC", fail, err)
			}
			if left := (*Leftover)(nil); errors.As(err, &left) {
				if d := difference(withoutWork(snapshot(t, dst)), snapshot(t, src), false); d != "" && !strings.HasPrefix(d, `"lost+found"`) {
					t.Errorf("step %d: %v, but %s", fail, err, d)
				}
				continue
			}
			absent(t, dst+".new")
			if !there {
				absent(t, dst)
			} else if names, err := os.ReadDir(dst); err != nil || len(names) != 1 {
				t.Errorf("step %d: the empty folder now holds %v (%v)", fail, names, err)
			}
		}
	}
}

func TestCopyTree_ChangedWhileCopying(t *testing.T) {
	for _, c := range []struct {
		what, named string
		change      func(t *testing.T, src string)
	}{
		{"other content", "hops.db", func(t *testing.T, src string) { put(t, src, "hops.db", "database b", 0o600, longAgo.Add(3*time.Hour)) }},
		{"touched", "hops.db", func(t *testing.T, src string) { put(t, src, "hops.db", "database a", 0o600, longAgo) }},
		{"longer", "hops.db-wal", func(t *testing.T, src string) { put(t, src, "hops.db-wal", "log a, and more", 0o600, longAgo) }},
		{"new file", "hops.db-journal", func(t *testing.T, src string) { put(t, src, "hops.db-journal", "", 0o600, longAgo) }},
		{"deleted", "a.txt", func(t *testing.T, src string) { must(t, os.Remove(filepath.Join(src, "a.txt"))) }},
	} {
		t.Run(c.what, func(t *testing.T) {
			seams(t)
			dir := tempDir(t)
			src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
			dataFolder(t, src, "a")
			do.Copied = func(string) { c.change(t, src) }
			_, err := CopyTree(t.Context(), src, dst)
			names(t, err, `"`+filepath.Join(src, c.named)+`"`, "changed")
			absent(t, dst, dst+".new")
		})
	}
}

// A copy that isn't what was read (a bad disk) is found, and isn't blamed on the original.
func TestCopyTree_CopyIsDifferent(t *testing.T) {
	for _, c := range []struct {
		what  string
		spoil func(t *testing.T, half string)
	}{
		{"content", func(t *testing.T, half string) { put(t, half, "a.txt", "b", 0o600, longAgo) }},
		{"missing", func(t *testing.T, half string) { must(t, os.Remove(filepath.Join(half, "a.txt"))) }},
	} {
		t.Run(c.what, func(t *testing.T) {
			seams(t)
			dir := tempDir(t)
			src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
			dataFolder(t, src, "a")
			do.Copied = func(half string) { c.spoil(t, half) }
			_, err := CopyTree(t.Context(), src, dst)
			names(t, err, `"`+filepath.Join(src, "a.txt")+`"`, "isn't the same as the original")
			absent(t, dst, dst+".new")
		})
	}
}

func TestCopyTree_LeftoverNew(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	put(t, dst+".new", "from-before.txt", "old", 0o600, longAgo)
	put(t, dst+".new", "hops.db", "old", 0o600, longAgo)
	_, err := CopyTree(t.Context(), src, dst)
	must(t, err)
	sameTree(t, "the copy", snapshot(t, dst), snapshot(t, src), true)
	absent(t, dst+".new")
}

// A copy never goes over data that is there, or into the folder it is read from.
func TestCopyTree_Refuses(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data.new"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	dataFolder(t, dst, "b")
	a, b := snapshot(t, src), snapshot(t, dst)
	_, err := CopyTree(t.Context(), src, dst)
	names(t, err, `"`+dst+`"`)
	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("a copy onto other data: %v, want fs.ErrExist", err)
	}
	for _, to := range []string{src, filepath.Join(src, "in", "side"), filepath.Join(src, "inside"), filepath.Join(dir, "data")} {
		_, err := CopyTree(t.Context(), src, to)
		names(t, err, `"`+src+`"`)
	}
	_, err = CopyTree(t.Context(), filepath.Join(dir, "missing"), filepath.Join(dir, "x"))
	names(t, err, `"`+filepath.Join(dir, "missing")+`"`)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no such folder: %v, want fs.ErrNotExist", err)
	}
	_, err = CopyTree(t.Context(), filepath.Join(src, "hops.db"), filepath.Join(dir, "x"))
	names(t, err, "isn't a folder")
	sameTree(t, "the original", snapshot(t, src), a, true)
	sameTree(t, "the other data", snapshot(t, dst), b, true)
	absent(t, filepath.Join(dir, "x"), filepath.Join(dir, "x.new"), dst+".new")
}

func TestMeasure_LinkOutside(t *testing.T) {
	dir := tempDir(t)
	src := filepath.Join(dir, "data")
	dataFolder(t, src, "a")
	put(t, dir, "elsewhere/pictures/x.png", "x", 0o600, longAgo)
	at := filepath.Join(src, "icons", "mine")
	for _, to := range []string{filepath.Join(dir, "elsewhere", "pictures"), "../../elsewhere/pictures", "../../elsewhere/gone", "../../data-too"} {
		link(t, to, at)
		where := to
		if !filepath.IsAbs(to) {
			where = filepath.Join(src, "icons", to)
		}
		_, err := Measure(src)
		names(t, err, `"`+at+`"`, `"`+where+`"`)
		_, err = CopyTree(t.Context(), src, filepath.Join(dir, "copy"))
		names(t, err, `"`+at+`"`, `"`+where+`"`)
		absent(t, filepath.Join(dir, "copy"), filepath.Join(dir, "copy.new"))
		must(t, os.Remove(at))
	}
}

// A link inside is copied as a link, and in the copy it points to the copy: one that names the original folder in full
// would leave the new HOPS reading and changing the old one's data.
func TestCopyTree_LinkInside(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	link(t, filepath.Join("icons", "deep"), filepath.Join(src, "near"))
	link(t, filepath.Join("er", "gone"), filepath.Join(src, "icons", "deep", "nowhere"))
	link(t, filepath.Join(src, "icons", "deep"), filepath.Join(src, "backups", "full"))
	link(t, filepath.Join("..", "..", "data", "a.txt"), filepath.Join(src, "backups", "round"))
	got, err := CopyTree(t.Context(), src, dst)
	must(t, err)
	if got.Files != 10 {
		t.Errorf("Files = %d, want 10: 6 files and 4 links", got.Files)
	}
	want := snapshot(t, src)
	want[filepath.Join("backups", "full")] = "link to " + filepath.Join("..", "icons", "deep")
	want[filepath.Join("backups", "round")] = "link to " + filepath.Join("..", "a.txt")
	sameTree(t, "the copy", snapshot(t, dst), want, true)
}

// HOPS is running while its data is measured: a file it deletes meanwhile isn't there, and isn't a failure.
func TestMeasure_FileGoneMeanwhile(t *testing.T) {
	seams(t)
	src := filepath.Join(tempDir(t), "data")
	dataFolder(t, src, "a")
	do.Listed = func(dir string) {
		if dir == src {
			_ = os.Remove(filepath.Join(src, "hops.db-wal"))
		}
	}
	got, err := Measure(src)
	must(t, err)
	if got.Files != 5 {
		t.Errorf("Files = %d, want 5", got.Files)
	}
}

func TestMeasure_NotThere(t *testing.T) {
	dir := tempDir(t)
	_, err := Measure(filepath.Join(dir, "missing"))
	names(t, err, `"`+filepath.Join(dir, "missing")+`"`)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no such folder: %v, want fs.ErrNotExist", err)
	}
}

func TestFreeSpace(t *testing.T) {
	dir := tempDir(t)
	n, err := FreeSpace(dir)
	must(t, err)
	if n <= 0 {
		t.Errorf("FreeSpace = %d", n)
	}
	// A folder that isn't made yet: the disk it will be on.
	if _, err := FreeSpace(filepath.Join(dir, "not", "yet")); err != nil {
		t.Errorf("a folder that isn't there yet: %v", err)
	}
}

// swapping is one Swap about to happen: the old data in dst, the new in newDir.
type swapping struct {
	newDir, dst, aside string
	new, old           map[string]string
	mount              bool // dst is a mount point: it can't be renamed, and nothing can be renamed across it
}

func newSwapping(t *testing.T, mount bool) *swapping {
	t.Helper()
	dir := tempDir(t)
	s := &swapping{newDir: filepath.Join(dir, "hops.new"), dst: filepath.Join(dir, "hops"), aside: filepath.Join(dir, "hops.previous"), mount: mount}
	dataFolder(t, s.newDir, "new")
	dataFolder(t, s.dst, "old")
	s.new, s.old = snapshot(t, s.newDir), snapshot(t, s.dst)
	must(t, os.Chmod(s.newDir, 0o700))
	s.new = snapshot(t, s.newDir)
	if mount {
		must(t, os.Mkdir(filepath.Join(s.dst, "lost+found"), 0o700)) // the disk's own, as ext4 makes it
		do.Rename = asMount(s.dst, do.Rename)
	}
	return s
}

// asMount is rename as it is when dir is a mount point.
func asMount(dir string, rename func(from, to string) error) func(from, to string) error {
	on := func(p string) bool { return strings.HasPrefix(p, dir+string(filepath.Separator)) }
	return func(from, to string) error {
		switch {
		case from == dir || to == dir:
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EBUSY}
		case on(from) != on(to):
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
		}
		return rename(from, to)
	}
}

// at is the folder as it is, without the disk's own lost+found.
func (s *swapping) at(t *testing.T, dir string) map[string]string {
	t.Helper()
	m := snapshot(t, dir)
	delete(m, "lost+found")
	return m
}

func (s *swapping) swapped(t *testing.T) {
	t.Helper()
	sameTree(t, "what was put in place", s.at(t, s.dst), s.new, !s.mount)
	sameTree(t, "what was set aside", s.at(t, s.aside), s.old, !s.mount)
	absent(t, s.newDir, s.aside+".new")
}

func TestSwap(t *testing.T) {
	s := newSwapping(t, false)
	must(t, Swap(s.newDir, s.dst, s.aside))
	s.swapped(t)
}

func TestSwap_NothingThere(t *testing.T) {
	s := newSwapping(t, false)
	must(t, os.RemoveAll(s.dst))
	must(t, Swap(s.newDir, s.dst, s.aside))
	sameTree(t, "what was put in place", s.at(t, s.dst), s.new, true)
	absent(t, s.newDir, s.aside)
}

// With nothing in dst, the data to be put there is whole under the name the error gives.
func TestSwap_NothingThereFails(t *testing.T) {
	quick(t)
	real := do
	for _, stays := range []bool{false, true} {
		for fail := 1; ; fail++ {
			s := newSwapping(t, false)
			must(t, os.RemoveAll(s.dst))
			failed := false
			everyStep(func(n int) error {
				if n == fail || stays && n > fail {
					failed = true
					return syscall.EIO
				}
				return nil
			})
			err := Swap(s.newDir, s.dst, s.aside)
			do = real
			if !failed {
				must(t, err)
				break
			}
			names(t, err, "whole in ", syscall.EIO.Error())
			whole := s.newDir
			if !strings.Contains(err.Error(), "whole in \""+whole+`"`) {
				whole = s.dst
				names(t, err, "whole in \""+whole+`"`)
			}
			sameTree(t, "the data", s.at(t, whole), s.new, true)
		}
	}
}

func TestSwap_MountPoint(t *testing.T) {
	seams(t)
	s := newSwapping(t, true)
	must(t, Swap(s.newDir, s.dst, s.aside))
	s.swapped(t)
	if _, err := os.Stat(filepath.Join(s.dst, "lost+found")); err != nil {
		t.Errorf("the disk's own lost+found: %v", err)
	}
	// And back again, as go-back does.
	must(t, Swap(s.aside, s.dst, s.newDir))
	sameTree(t, "what was put back", s.at(t, s.dst), s.old, false)
	sameTree(t, "what was set aside", s.at(t, s.newDir), s.new, false)
}

// The data folder is a link to a folder on another disk: the data stays on that disk, and the link stays.
func TestSwap_FolderIsALink(t *testing.T) {
	s := newSwapping(t, false)
	real := filepath.Join(filepath.Dir(s.dst), "disk")
	must(t, os.Rename(s.dst, real))
	link(t, real, s.dst)
	must(t, Swap(s.newDir, s.dst, s.aside))
	sameTree(t, "what was put in place", s.at(t, real), s.new, false)
	sameTree(t, "what was set aside", s.at(t, s.aside), s.old, false)
	if to, err := os.Readlink(s.dst); err != nil || to != real {
		t.Errorf("the link is now %q (%v)", to, err)
	}
}

func TestCopyTree_MountPoint(t *testing.T) {
	seams(t)
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "hops")
	dataFolder(t, src, "a")
	must(t, os.MkdirAll(filepath.Join(dst, "lost+found"), 0o700))
	do.Rename = asMount(dst, do.Rename)
	_, err := CopyTree(t.Context(), src, dst)
	must(t, err)
	got := snapshot(t, dst)
	delete(got, "lost+found")
	sameTree(t, "the copy", got, snapshot(t, src), false)
	absent(t, dst+".new")
}

func TestSwap_Refuses(t *testing.T) {
	s := newSwapping(t, false)
	put(t, s.aside, "hops.db", "older still", 0o600, longAgo)
	older := snapshot(t, s.aside)
	err := Swap(s.newDir, s.dst, s.aside)
	names(t, err, `"`+s.aside+`"`)
	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("aside is taken: %v, want fs.ErrExist", err)
	}
	sameTree(t, "what was in aside", snapshot(t, s.aside), older, true)
	must(t, os.RemoveAll(s.aside))
	missing := filepath.Join(filepath.Dir(s.dst), "missing")
	err = Swap(missing, s.dst, s.aside)
	names(t, err, `"`+missing+`"`)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no new folder: %v, want fs.ErrNotExist", err)
	}
	sameTree(t, "dst", snapshot(t, s.dst), s.old, true)
	absent(t, s.aside)
}

// everyStep calls each, before every change to the disk, with the change's number, and fails it with what each answers.
func everyStep(each func(n int) error) {
	n, was := 0, do
	step := func() error { n++; return each(n) }
	do.Rename = func(from, to string) error {
		if err := step(); err != nil {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
		}
		return was.Rename(from, to)
	}
	do.Mkdir = func(dir string, mode fs.FileMode) error {
		if err := step(); err != nil {
			return &fs.PathError{Op: "mkdir", Path: dir, Err: err}
		}
		return was.Mkdir(dir, mode)
	}
	do.Create = func(file string) (*os.File, error) {
		if err := step(); err != nil {
			return nil, &fs.PathError{Op: "open", Path: file, Err: err}
		}
		return was.Create(file)
	}
	do.Chmod = func(p string, mode fs.FileMode) error {
		if err := step(); err != nil {
			return &fs.PathError{Op: "chmod", Path: p, Err: err}
		}
		return was.Chmod(p, mode)
	}
	do.RemoveAll = func(p string) error { // a name at a time, as it really is
		inIt, _ := os.ReadDir(p)
		for _, e := range inIt {
			if err := step(); err != nil {
				return &fs.PathError{Op: "unlinkat", Path: filepath.Join(p, e.Name()), Err: err}
			}
			if err := was.RemoveAll(filepath.Join(p, e.Name())); err != nil {
				return err
			}
		}
		if err := step(); err != nil {
			return &fs.PathError{Op: "unlinkat", Path: p, Err: err}
		}
		return was.RemoveAll(p)
	}
	do.Sync = func(file *os.File) error {
		if err := step(); err != nil {
			return &fs.PathError{Op: "sync", Path: file.Name(), Err: err}
		}
		return was.Sync(file)
	}
	do.SyncDir = func(dir string) error {
		if err := step(); err != nil {
			return &fs.PathError{Op: "sync", Path: dir, Err: err}
		}
		return was.SyncDir(dir)
	}
}

// ways are the 2 ways a swap is done: by renaming, and, for a mount point, by copying.
var ways = map[string]bool{"renamed": false, "mount point": true}

func TestSwap_FailsBetweenItsSteps(t *testing.T) {
	for way, mount := range ways {
		// Only that step fails, or that one and every one after it (so putting things back fails too).
		for _, stays := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, stays broken %v", way, stays), func(t *testing.T) {
				for fail := 1; ; fail++ {
					if swapFailsAt(t, mount, stays, fail) {
						break
					}
				}
			})
		}
	}
}

// swapFailsAt makes step fail of a swap fail, and checks what is left. It says whether the swap had fewer steps.
func swapFailsAt(t *testing.T, mount, stays bool, fail int) (last bool) {
	quick(t)
	real := do
	s := newSwapping(t, mount)
	last = true
	everyStep(func(n int) error {
		if n == fail || stays && n > fail {
			last = false
			return syscall.ENOSPC
		}
		return nil
	})
	err := Swap(s.newDir, s.dst, s.aside)
	do = real
	var left *Leftover
	switch {
	case last:
		must(t, err)
		s.swapped(t)
	case err == nil:
		t.Errorf("step %d failed and nothing was said", fail)
	case errors.As(err, &left):
		// It is done, and the error names each folder that stayed.
		if d := difference(withoutWork(s.at(t, s.dst)), s.new, false); d != "" {
			t.Errorf("step %d: %v, but in place %s", fail, err, d)
		}
		sameTree(t, "what was set aside", s.at(t, s.aside), s.old, false)
		if len(left.Folders) == 0 {
			t.Errorf("step %d: no folder named: %v", fail, err)
		}
		for _, f := range left.Folders {
			names(t, err, `"`+f+`"`)
		}
	default:
		if !errors.Is(err, syscall.ENOSPC) {
			t.Errorf("step %d: %v, want the cause kept", fail, err)
		}
		// The new data too: where it was, or already in place when putting it back is what failed.
		at := s.newDir
		if _, serr := os.Lstat(at); stays && serr != nil {
			at = s.dst
		}
		if d := difference(s.at(t, at), s.new, false); d != "" {
			t.Errorf("step %d: the new data in %s: %s", fail, at, d)
		}
		// The old data is whole under a name the error gives; and when only 1 step failed, it is back in place.
		whole := ""
		for _, dir := range []string{s.dst, s.aside} {
			if _, serr := os.Lstat(dir); serr != nil || !strings.Contains(err.Error(), "whole in \""+dir+`"`) {
				continue
			}
			if d := difference(s.at(t, dir), s.old, false); d != "" {
				t.Errorf("step %d: the error says %s is whole, but %s\n%v", fail, dir, d, err)
			}
			whole = dir
		}
		if whole == "" || !stays && whole != s.dst {
			t.Errorf("step %d: the old data is whole in %q: %v", fail, whole, err)
		}
		if !stays {
			absent(t, s.aside, s.aside+".new")
		}
	}
	return last
}

// withoutWork leaves out what a finished swap couldn't clear away.
func withoutWork(m map[string]string) map[string]string {
	for n := range m {
		if strings.HasPrefix(n, workDone) {
			delete(m, n)
		}
	}
	return m
}

// A power cut at any step: the folder is whole, or can't be taken for whole; and the next swap puts it right.
func TestSwap_PowerCut(t *testing.T) {
	type cut struct{}
	// cutAt runs f until its change number at, and says whether it got to the end.
	cutAt := func(at int, f func()) (finished bool) {
		mounted := do
		defer func() {
			do = mounted
			if r := recover(); r != nil {
				if _, ok := r.(cut); !ok {
					panic(r)
				}
			}
		}()
		everyStep(func(n int) error {
			if n == at {
				panic(cut{})
			}
			return nil
		})
		f()
		return true
	}
	for way, mount := range ways {
		t.Run(way, func(t *testing.T) {
			quick(t)
			real := do
			for at := 1; ; at++ {
				do = real
				s := newSwapping(t, mount)
				if cutAt(at, func() { must(t, Swap(s.newDir, s.dst, s.aside)) }) {
					break
				}
				// look: dst is whole, or isn't taken for whole.
				look := func() error {
					_, err := Measure(s.dst)
					now := map[string]string{}
					if err == nil {
						now = withoutWork(s.at(t, s.dst))
					}
					switch {
					case errors.Is(err, ErrUnfinished):
						// Anything that goes by the database alone finds it only when everything that goes with it is there.
						now := s.at(t, s.dst)
						maps.DeleteFunc(now, func(n, _ string) bool { return n == "." || strings.HasPrefix(n, "hops-") })
						whole := func(m map[string]string) bool {
							m = maps.Clone(m)
							delete(m, ".")
							return maps.Equal(now, m)
						}
						if _, there := now[database]; there && !whole(s.old) && !whole(s.new) {
							t.Errorf("cut at step %d: the database is there without all that goes with it", at)
						}
					case errors.Is(err, fs.ErrNotExist):
					case err != nil:
						t.Fatalf("cut at step %d: %v", at, err)
					case difference(now, s.old, false) != "" && difference(now, s.new, false) != "":
						t.Errorf("cut at step %d: a mixture is taken for a whole data folder", at)
					}
					return err
				}
				if errors.Is(look(), fs.ErrNotExist) { // between the 2 renames: both folders are whole beside it
					sameTree(t, "what was set aside", s.at(t, s.aside), s.old, true)
					sameTree(t, "the new folder", s.at(t, s.newDir), s.new, true)
					continue
				}
				// The power goes again and again while that is put right; every other time, that is left to the next swap.
				for n := 0; at%2 == 0 && !cutAt(7, func() { must(t, settle(s.dst)) }); n++ {
					_ = look()
					if n > 100 {
						t.Fatalf("cut at step %d: it never gets put right", at)
					}
				}
				if at%2 == 0 {
					must(t, look())
				}
				// The next run, with a third folder: whatever it finds in dst is whole when it sets it aside.
				third, aside := s.dst+".third", s.dst+".aside"
				dataFolder(t, third, "third")
				want := snapshot(t, third)
				must(t, Swap(third, s.dst, aside))
				sameTree(t, "the third", s.at(t, s.dst), want, false)
				kept := withoutWork(s.at(t, aside))
				if difference(kept, s.old, false) != "" && difference(kept, s.new, false) != "" {
					t.Errorf("cut at step %d: the next swap set a mixture aside", at)
				}
			}
		})
	}
}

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
	"reflect"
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
	got, err := CopyTree(t.Context(), src, dst, nil)
	must(t, err)
	sameTree(t, "the copy", snapshot(t, dst), snapshot(t, src), true)
	want := Tree{Files: 6, Bytes: int64(len("database a") + len("log a") + 100_000 + len("<svg/>") + 1), Newest: longAgo.Add(3 * time.Hour)}
	if got.Files != want.Files || got.Bytes != want.Bytes || !got.Newest.Equal(want.Newest) {
		t.Errorf("CopyTree = %+v, want %+v", got, want)
	}
	measured, err := Measure(src)
	must(t, err)
	if !reflect.DeepEqual(measured, got) {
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
	_, err := CopyTree(t.Context(), src, dst, nil)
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
	_, err := CopyTree(t.Context(), src, dst, nil)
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
		_, err := CopyTree(&stops{t.Context(), n}, src, dst, nil)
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
			_, err := CopyTree(t.Context(), src, dst, nil)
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
			_, err := CopyTree(t.Context(), src, dst, nil)
			names(t, err, `"`+filepath.Join(src, c.named)+`"`, "changed")
			absent(t, dst, dst+".new")
		})
	}
}

// comparing is called once, when everything is copied and before anything is compared; a stop or a difference from then on
// ends as it always does. there: dst is an empty folder that stays, such as a mounted disk.
func TestCopyTree_SaysWhenItCompares(t *testing.T) {
	for _, there := range []bool{false, true} {
		for _, then := range []string{"works", "stopped", "different"} {
			t.Run(fmt.Sprintf("%s, there: %v", then, there), func(t *testing.T) {
				seams(t)
				dir := tempDir(t)
				src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "hops")
				dataFolder(t, src, "a")
				if there {
					must(t, os.Mkdir(dst, 0o750))
					do.Rename = asMount(dst, do.Rename)
				}
				before := snapshot(t, src)
				half := ""
				do.Copied = func(to string) { half = to }
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				times := 0
				_, err := CopyTree(ctx, src, dst, func() {
					times++
					if half == "" {
						t.Fatal("it was called before everything was copied")
					}
					copied := snapshot(t, half)
					copied["."] = before["."] // closed to others until it is compared
					sameTree(t, "the copy", copied, before, false)
					switch then {
					case "stopped":
						cancel()
					case "different":
						put(t, half, "a.txt", "b", 0o600, longAgo)
					}
				})
				if times != 1 {
					t.Errorf("it was called %d times, want 1", times)
				}
				sameTree(t, "the original", snapshot(t, src), before, true)
				switch then {
				case "works":
					must(t, err)
					sameTree(t, "the copy", snapshot(t, dst), before, false)
					return
				case "stopped":
					if !errors.Is(err, context.Canceled) {
						t.Errorf("%v, want context.Canceled", err)
					}
				case "different":
					if !errors.Is(err, errDifferent) {
						t.Errorf("%v, want errDifferent", err)
					}
				}
				absent(t, dst+".new")
				if !there {
					absent(t, dst)
				} else if names, err := os.ReadDir(dst); err != nil || len(names) != 0 {
					t.Errorf("the empty folder now holds %v (%v)", names, err)
				}
			})
		}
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
			_, err := CopyTree(t.Context(), src, dst, nil)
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
	_, err := CopyTree(t.Context(), src, dst, nil)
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
	_, err := CopyTree(t.Context(), src, dst, nil)
	names(t, err, `"`+dst+`"`)
	if !errors.Is(err, fs.ErrExist) {
		t.Errorf("a copy onto other data: %v, want fs.ErrExist", err)
	}
	for _, to := range []string{src, filepath.Join(src, "in", "side"), filepath.Join(src, "inside"), filepath.Join(dir, "data")} {
		_, err := CopyTree(t.Context(), src, to, nil)
		names(t, err, `"`+src+`"`)
	}
	_, err = CopyTree(t.Context(), filepath.Join(dir, "missing"), filepath.Join(dir, "x"), nil)
	names(t, err, `"`+filepath.Join(dir, "missing")+`"`)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no such folder: %v, want fs.ErrNotExist", err)
	}
	_, err = CopyTree(t.Context(), filepath.Join(src, "hops.db"), filepath.Join(dir, "x"), nil)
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
		_, err = CopyTree(t.Context(), src, filepath.Join(dir, "copy"), nil)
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
	got, err := CopyTree(t.Context(), src, dst, nil)
	must(t, err)
	if got.Relinked != 2 {
		t.Errorf("Relinked = %d, want 2: the 2 that named the original folder", got.Relinked)
	}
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
	do.Looked = func(p string) {
		if p == filepath.Join(src, "hops.db") { // so the log beside it has been listed, and not looked at yet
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
	way                string
}

// The ways a swap is done.
const (
	renamed = "renamed"
	mount   = "mount point"     // dst can't be renamed, and nothing can be renamed across its edge
	image   = "container image" // no folder that was in dst at the start can be renamed at all
)

var ways = []string{renamed, mount, image}

func newSwapping(t *testing.T, way string) *swapping {
	t.Helper()
	dir := tempDir(t)
	s := &swapping{newDir: filepath.Join(dir, "hops.new"), dst: filepath.Join(dir, "hops"), aside: filepath.Join(dir, "hops.previous"), way: way}
	dataFolder(t, s.newDir, "new")
	dataFolder(t, s.dst, "old")
	s.new, s.old = snapshot(t, s.newDir), snapshot(t, s.dst)
	must(t, os.Chmod(s.newDir, 0o700))
	s.new = snapshot(t, s.newDir)
	switch way {
	case mount:
		must(t, os.Mkdir(filepath.Join(s.dst, "lost+found"), 0o700)) // the disk's own, as ext4 makes it
		do.Rename = asMount(s.dst, do.Rename)
	case image:
		do.Rename = asImage(t, s.dst, do.Rename)
		s.new, s.old = withoutFolderTimes(s.new), withoutFolderTimes(s.old)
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

// asImage is rename as it is when dir came with a container's image: its files can be renamed, but not its folders.
func asImage(t *testing.T, dir string, rename func(from, to string) error) func(from, to string) error {
	t.Helper()
	folders := map[string]fs.FileInfo{}
	must(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		info, err := d.Info()
		folders[filepath.Base(p)] = info
		return err
	}))
	return func(from, to string) error {
		if was, known := folders[filepath.Base(from)]; known {
			if info, err := os.Lstat(from); err == nil && os.SameFile(info, was) {
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
			}
		}
		return rename(from, to)
	}
}

// withoutFolderTimes: a folder that is moved a file at a time is a new folder, with a new time.
func withoutFolderTimes(m map[string]string) map[string]string {
	for n, is := range m {
		if strings.HasPrefix(is, "d") {
			m[n], _, _ = strings.Cut(is, " ")
		}
	}
	return m
}

// at is the folder as it is, without the disk's own lost+found.
func (s *swapping) at(t *testing.T, dir string) map[string]string {
	t.Helper()
	m := snapshot(t, dir)
	delete(m, "lost+found")
	if s.way == image {
		return withoutFolderTimes(m)
	}
	return m
}

func (s *swapping) swapped(t *testing.T) {
	t.Helper()
	sameTree(t, "what was put in place", s.at(t, s.dst), s.new, s.way == renamed)
	sameTree(t, "what was set aside", s.at(t, s.aside), s.old, s.way == renamed)
	absent(t, s.newDir, s.aside+".new")
}

func TestSwap(t *testing.T) {
	s := newSwapping(t, renamed)
	must(t, Swap(s.newDir, s.dst, s.aside))
	s.swapped(t)
}

func TestSwap_NothingThere(t *testing.T) {
	s := newSwapping(t, renamed)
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
			s := newSwapping(t, renamed)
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
	s := newSwapping(t, mount)
	must(t, Swap(s.newDir, s.dst, s.aside))
	s.swapped(t)
	if _, err := os.Stat(filepath.Join(s.dst, "lost+found")); err != nil {
		t.Errorf("the disk's own lost+found: %v", err)
	}
	// And back again.
	must(t, Swap(s.aside, s.dst, s.newDir))
	sameTree(t, "what was put back", s.at(t, s.dst), s.old, false)
	sameTree(t, "what was set aside", s.at(t, s.newDir), s.new, false)
}

// The data folder is a link to a folder on another disk: the data stays on that disk, and the link stays.
func TestSwap_FolderIsALink(t *testing.T) {
	s := newSwapping(t, renamed)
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
	_, err := CopyTree(t.Context(), src, dst, nil)
	must(t, err)
	got := snapshot(t, dst)
	delete(got, "lost+found")
	sameTree(t, "the copy", got, snapshot(t, src), false)
	absent(t, dst+".new")
}

func TestSwap_Refuses(t *testing.T) {
	s := newSwapping(t, renamed)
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
	do.Remove = func(p string) error {
		if err := step(); err != nil {
			return &fs.PathError{Op: "remove", Path: p, Err: err}
		}
		return was.Remove(p)
	}
	do.Own = func(p string, like fs.FileInfo) error {
		if err := step(); err != nil {
			return &fs.PathError{Op: "chown", Path: p, Err: err}
		}
		return was.Own(p, like)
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

func TestSwap_FailsBetweenItsSteps(t *testing.T) {
	for _, way := range ways {
		// Only that step fails, or that one and every one after it (so putting things back fails too).
		for _, stays := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, stays broken %v", way, stays), func(t *testing.T) {
				for fail := 1; ; fail++ {
					if swapFailsAt(t, way, stays, fail) {
						break
					}
				}
			})
		}
	}
}

// swapFailsAt makes step fail of a swap fail, and checks what is left. It says whether the swap had fewer steps.
func swapFailsAt(t *testing.T, way string, stays bool, fail int) (last bool) {
	quick(t)
	real := do
	s := newSwapping(t, way)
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
			if _, serr := os.Lstat(f); serr != nil {
				t.Errorf("step %d: %v, but %v", fail, err, serr)
			}
		}
		s.wholeOrNotThere(t, fmt.Sprint("step ", fail))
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
			absent(t, s.aside, s.aside+".new", s.aside+".unneeded")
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

type cut struct{}

// cutAt runs f until its change number at, and says whether it got to the end.
func cutAt(at int, f func()) (finished bool) {
	was := do
	defer func() {
		do = was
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

// A power cut at any step: the folder is whole, or can't be taken for whole; and the next swap puts it right.
func TestSwap_PowerCut(t *testing.T) {
	for _, way := range ways {
		t.Run(way, func(t *testing.T) {
			quick(t)
			real := do
			for at := 1; ; at++ {
				do = real
				s := newSwapping(t, way)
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
				for n := 0; at%2 == 0 && !cutAt(12, func() { must(t, Settle(s.dst)) }); n++ {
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
				if way == image {
					withoutFolderTimes(want)
				}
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

// The same swap, run again after a power cut: dst is put right before anything can refuse it.
func TestSwap_SameAgainAfterPowerCut(t *testing.T) {
	for _, way := range ways {
		t.Run(way, func(t *testing.T) {
			quick(t)
			real := do
			for at := 1; ; at++ {
				do = real
				s := newSwapping(t, way)
				if cutAt(at, func() { must(t, Swap(s.newDir, s.dst, s.aside)) }) {
					break
				}
				err := Swap(s.newDir, s.dst, s.aside)
				if err != nil && !errors.Is(err, fs.ErrExist) && !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("cut at step %d: the same again: %v", at, err)
				}
				_, merr := Measure(s.dst)
				if errors.Is(merr, fs.ErrNotExist) && way == renamed { // between the 2 renames
					sameTree(t, "what was set aside", s.at(t, s.aside), s.old, true)
					sameTree(t, "the new folder", s.at(t, s.newDir), s.new, true)
					continue
				}
				if merr != nil {
					t.Errorf("cut at step %d: the same again left dst: %v", at, merr)
					continue
				}
				now := s.at(t, s.dst)
				isNew := difference(now, s.new, false) == ""
				if err == nil && !isNew || !isNew && difference(now, s.old, false) != "" {
					t.Errorf("cut at step %d: the same again (%v) left a mixture", at, err)
				}
			}
		})
	}
}

func TestSettle_NothingToDo(t *testing.T) {
	s := newSwapping(t, renamed)
	must(t, Settle(filepath.Join(filepath.Dir(s.dst), "missing")))
	must(t, Settle(s.dst))
	sameTree(t, "dst", snapshot(t, s.dst), s.old, true)
}

// unfinishedSwap leaves dst as a power cut does in the middle of moving the new data in.
func unfinishedSwap(t *testing.T) *swapping {
	t.Helper()
	s := newSwapping(t, mount)
	was := do
	do.Rename = func(from, to string) error {
		if filepath.Base(from) == "icons" && filepath.Dir(to) == s.dst {
			panic(cut{})
		}
		return was.Rename(from, to)
	}
	func() {
		defer func() { do = was; _ = recover() }()
		must(t, Swap(s.newDir, s.dst, s.aside))
	}()
	if at, err := unfinished(s.dst); err != nil || at != workFilling {
		t.Fatalf("dst is at %q (%v), want %q", at, err, workFilling)
	}
	return s
}

// When putting an unfinished folder right fails too, the error says where the data is.
func TestSwap_RepairFails(t *testing.T) {
	quick(t)
	s := unfinishedSwap(t)
	do.Rename = func(from, to string) error { return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EIO} }
	src := s.dst + ".other"
	dataFolder(t, src, "x")
	_, cerr := CopyTree(t.Context(), src, s.dst, nil)
	for _, err := range []error{Settle(s.dst), Swap(s.newDir, s.dst, s.dst+".aside"), cerr} {
		names(t, err, "Nothing is lost", `"`+s.dst+`"`, `"`+filepath.Join(s.dst, workFilling)+`"`)
		if !errors.Is(err, syscall.EIO) {
			t.Errorf("%v, want the cause kept", err)
		}
	}
}

// The set-uid, set-gid and sticky bits aren't copied: root owns the copy, and a program that runs as its owner would
// run as root. The other permissions are.
func TestCopyTree_SpecialBits(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	must(t, os.Chmod(filepath.Join(src, "a.txt"), 0o755|fs.ModeSetuid|fs.ModeSetgid))
	must(t, os.Chmod(filepath.Join(src, "icons"), 0o755|fs.ModeSticky))
	_, err := CopyTree(t.Context(), src, dst, nil)
	must(t, err)
	for n, want := range map[string]fs.FileMode{"a.txt": 0o755, "icons": 0o755 | fs.ModeDir} {
		info, err := os.Lstat(filepath.Join(dst, n))
		must(t, err)
		if info.Mode() != want {
			t.Errorf("%s is %v in the copy, want %v", n, info.Mode(), want)
		}
	}
}

// A mount point's own permissions are all put back when the swap fails, those bits too.
func TestSwap_MountPointKeepsItsBits(t *testing.T) {
	quick(t)
	s := newSwapping(t, mount)
	must(t, os.Chmod(s.dst, 0o750|fs.ModeSticky))
	was := do.Rename
	do.Rename = func(from, to string) error {
		if filepath.Base(to) == workDone {
			return syscall.EIO
		}
		return was(from, to)
	}
	names(t, Swap(s.newDir, s.dst, s.aside), "whole in")
	info, err := os.Stat(s.dst)
	must(t, err)
	if want := 0o750 | fs.ModeSticky | fs.ModeDir; info.Mode() != want {
		t.Errorf("dst is %v, want %v", info.Mode(), want)
	}
}

// Nobody else can look into a copy until it has been compared.
func TestCopyTree_ClosedUntilCompared(t *testing.T) {
	quick(t)
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	must(t, os.Chmod(src, 0o755))
	looked := 0
	do.Looked = func(p string) {
		if inside(dst+".new", p) {
			looked++
			if info, err := os.Stat(dst + ".new"); err != nil || info.Mode().Perm() != 0o700 {
				t.Errorf("while %s is compared, the copy is %v (%v), want 0700", p, info.Mode(), err)
			}
		}
	}
	_, err := CopyTree(t.Context(), src, dst, nil)
	must(t, err)
	if looked < 10 {
		t.Errorf("only %d names of the copy were looked at", looked)
	}
	if info, err := os.Stat(dst); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("the finished copy is %v (%v), want 0755", info.Mode(), err)
	}
}

// The last thing done to each folder of a copy is having the disk keep it, permissions and time included.
func TestCopyTree_FoldersWrittenLast(t *testing.T) {
	quick(t)
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	kept := map[string]string{}
	do.SyncDir = func(p string) error {
		if rel, err := filepath.Rel(dst+".new", p); err == nil && filepath.IsLocal(rel) {
			kept[rel] = snapshot(t, p)["."]
		}
		return nil
	}
	_, err := CopyTree(t.Context(), src, dst, nil)
	must(t, err)
	for n, is := range snapshot(t, src) {
		if strings.HasPrefix(is, "d") && kept[n] != is {
			t.Errorf("folder %q was last written to the disk as %q, want %q", n, kept[n], is)
		}
	}
}

// What is in the disk's own lost+found isn't copied, and that is said; an empty one is nothing to mention.
func TestTree_LeftOut(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "data"), filepath.Join(dir, "copy")
	dataFolder(t, src, "a")
	lost := filepath.Join(src, "lost+found")
	must(t, os.Mkdir(lost, 0o700))
	check := func(what string, want []string) {
		t.Helper()
		measured, err := Measure(src)
		must(t, err)
		copied, err := CopyTree(t.Context(), src, dst, nil)
		must(t, err)
		if !slices.Equal(measured.LeftOut, want) || !slices.Equal(copied.LeftOut, want) {
			t.Errorf("%s: LeftOut = %q measured and %q copied, want %q", what, measured.LeftOut, copied.LeftOut, want)
		}
		if measured.Files != 6 {
			t.Errorf("%s: Files = %d, want 6", what, measured.Files)
		}
		absent(t, filepath.Join(dst, "lost+found"))
		must(t, os.RemoveAll(dst))
	}
	check("empty", nil)
	put(t, lost, "#12345", "found by a disk check", 0o600, longAgo)
	check("with a file in it", []string{lost})
	must(t, os.RemoveAll(lost))
	put(t, src, "lost+found", "a file of that name", 0o600, longAgo)
	check("not a folder", []string{lost})
}

// A swap by copying removes newDir at the end, so it refuses one with something it wouldn't copy.
func TestSwap_WontRemoveWhatItDoesntCopy(t *testing.T) {
	quick(t)
	s := newSwapping(t, mount)
	put(t, s.newDir, "lost+found/#12345", "found by a disk check", 0o600, longAgo)
	before := snapshot(t, s.newDir)
	names(t, Swap(s.newDir, s.dst, s.aside), `"`+filepath.Join(s.newDir, "lost+found")+`"`, `whole in "`+s.dst+`"`)
	sameTree(t, "the new folder", snapshot(t, s.newDir), before, true)
	sameTree(t, "dst", s.at(t, s.dst), s.old, false)
	absent(t, s.aside)
}

// A folder that has to be made anew to move what is in it belongs to whoever had it.
func TestSwap_FolderMadeAnewKeepsItsOwner(t *testing.T) {
	quick(t)
	s := newSwapping(t, image)
	owned := map[string]bool{}
	do.Own = func(_ string, like fs.FileInfo) error { owned[like.Name()] = true; return nil }
	must(t, Swap(s.newDir, s.dst, s.aside))
	s.swapped(t)
	for _, n := range []string{"icons", "deep", "er", "backups"} {
		if !owned[n] {
			t.Errorf("the folder %q was made anew without its owner", n)
		}
	}
}

// Only the new folder can't be renamed: what was done is undone, and it is copied.
func TestSwap_NewFolderCantBeRenamed(t *testing.T) {
	quick(t)
	s := newSwapping(t, renamed)
	was := do.Rename
	do.Rename = func(from, to string) error {
		if from == s.newDir {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
		}
		return was(from, to)
	}
	// Nor can it get another name to be removed under, so it stays, whole.
	err := Swap(s.newDir, s.dst, s.aside)
	if left := (*Leftover)(nil); !errors.As(err, &left) || !slices.Equal(left.Folders, []string{s.newDir}) {
		t.Errorf("%v, want a *Leftover with %s", err, s.newDir)
	}
	sameTree(t, "what was put in place", s.at(t, s.dst), s.new, false)
	sameTree(t, "what was set aside", s.at(t, s.aside), s.old, false)
	sameTree(t, "the new folder", s.at(t, s.newDir), s.new, true)
}

// The disk didn't say that it has the swap: nothing is removed, and the words don't say that removing failed.
func TestSwap_DiskDidntConfirm(t *testing.T) {
	quick(t)
	s := newSwapping(t, mount)
	do.SyncDir = func(dir string) error {
		if _, err := os.Lstat(filepath.Join(s.dst, workDone)); err == nil {
			return &fs.PathError{Op: "sync", Path: dir, Err: syscall.EIO}
		}
		return nil
	}
	err := Swap(s.newDir, s.dst, s.aside)
	left := (*Leftover)(nil)
	if !errors.As(err, &left) || !left.Unconfirmed {
		t.Fatalf("%#v, want an unconfirmed *Leftover", err)
	}
	names(t, err, `"`+s.newDir+`"`, `"`+filepath.Join(s.dst, workDone)+`"`)
	if strings.Contains(err.Error(), "removed") {
		t.Errorf("nothing was to be removed: %v", err)
	}
	sameTree(t, "the new folder", s.at(t, s.newDir), s.new, true)
	sameTree(t, "what was put in place", withoutWork(s.at(t, s.dst)), s.new, false)
}

// Room is what a copy takes on a disk: whole blocks of 4 KB, and one for each file, folder and link.
func TestTree_Room(t *testing.T) {
	src := filepath.Join(tempDir(t), "data")
	must(t, os.Mkdir(src, 0o700))
	put(t, src, "a", "", 0o600, longAgo)
	put(t, src, "b", "x", 0o600, longAgo)
	put(t, src, "c", strings.Repeat("x", 4096), 0o600, longAgo)
	put(t, src, "d/e", strings.Repeat("x", 4097), 0o600, longAgo)
	got, err := Measure(src)
	must(t, err)
	if want := int64(4096 * (0 + 1 + 1 + 2 + 6)); got.Room != want {
		t.Errorf("Room = %d, want %d", got.Room, want)
	}
}

// Backups is what of that is in the folder backups at the top, and in no other.
func TestTree_Backups(t *testing.T) {
	src := filepath.Join(tempDir(t), "data")
	must(t, os.Mkdir(src, 0o700))
	put(t, src, "backups/a", strings.Repeat("x", 4097), 0o600, longAgo)
	put(t, src, "backups/b/c", "x", 0o600, longAgo)
	put(t, src, "backups-old", "x", 0o600, longAgo)
	put(t, src, "pictures/backups/d", "x", 0o600, longAgo)
	got, err := Measure(src)
	must(t, err)
	if want := int64(4096 * (1 + 3 + 1 + 2)); got.Backups != want {
		t.Errorf("Backups = %d, want %d", got.Backups, want)
	}
}

// wholeOrNotThere: newDir and aside each hold everything, or aren't there under that name.
func (s *swapping) wholeOrNotThere(t *testing.T, when string) {
	t.Helper()
	for dir, want := range map[string]map[string]string{s.newDir: s.new, s.aside: s.old} {
		if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if d := difference(s.at(t, dir), want, false); d != "" {
			t.Errorf("%s: %s is there and isn't whole: %s", when, dir, d)
		}
	}
}

// A power cut while a folder that isn't needed any more is being removed: what is left of it can't be taken for a data
// folder, and the next Settle clears it. The swap is done (newDir is removed), or fails at its last step (aside is).
func TestSwap_PowerCutWhileRemoving(t *testing.T) {
	for _, way := range ways {
		for _, fails := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, fails %v", way, fails), func(t *testing.T) {
				quick(t)
				real := do
				cleared := 0
				for at := 1; ; at++ {
					do = real
					s := newSwapping(t, way)
					usual := do.Rename
					do.Rename = func(from, to string) error {
						if fails && filepath.Base(to) == workDone {
							return syscall.EIO
						}
						return usual(from, to)
					}
					if cutAt(at, func() { _ = Swap(s.newDir, s.dst, s.aside) }) {
						break
					}
					s.wholeOrNotThere(t, fmt.Sprint("cut at step ", at))
					unneeded := func() []string {
						all, err := filepath.Glob(filepath.Join(filepath.Dir(s.dst), "*.unneeded"))
						must(t, err)
						return all
					}
					cleared += len(unneeded())
					must(t, Settle(s.dst))
					absent(t, unneeded()...)
				}
				if way != renamed && cleared == 0 {
					t.Error("no cut fell while a folder was being removed")
				}
			})
		}
	}
}

// Swap and CopyTree clear one too, when dst isn't even there.
func TestUnneeded_ClearedByTheNext(t *testing.T) {
	s := newSwapping(t, renamed)
	other := filepath.Join(filepath.Dir(s.dst), "somewhere")
	dataFolder(t, other, "x")
	must(t, os.RemoveAll(s.dst))
	left := []string{s.newDir + ".unneeded", s.aside + ".unneeded", other + ".unneeded"}
	for _, l := range left[:2] {
		put(t, l, "hops.db", "part of it", 0o600, longAgo)
	}
	_, err := CopyTree(t.Context(), other, s.dst, nil)
	must(t, err)
	absent(t, left...)
	for _, l := range left {
		put(t, l, "hops.db", "part of it", 0o600, longAgo)
	}
	must(t, Swap(other, s.dst, s.aside))
	absent(t, left...)
	// Someone else's folder is never touched.
	mine := filepath.Join(filepath.Dir(s.dst), "hopscotch.unneeded")
	put(t, mine, "x", "x", 0o600, longAgo)
	must(t, Settle(s.dst))
	if _, err := os.Stat(mine); err != nil {
		t.Error(err)
	}
}

// Before what was in dst is removed for good, the disk has to have the name that says the new data is all in place: it
// might otherwise bring back the name before that, and undoing that needs all of the old data.
func TestSettle_DoneIsWrittenFirst(t *testing.T) {
	seams(t)
	dst := filepath.Join(tempDir(t), "hops")
	dataFolder(t, dst, "new")
	work := filepath.Join(dst, workDone)
	dataFolder(t, filepath.Join(work, "old"), "old")
	var calls []string
	refuse := error(syscall.EIO)
	syncs, removes := do.SyncDir, do.RemoveAll
	do.SyncDir = func(p string) error {
		calls = append(calls, "sync "+p)
		if refuse != nil {
			return refuse
		}
		return syncs(p)
	}
	do.RemoveAll = func(p string) error { calls = append(calls, "remove "+p); return removes(p) }
	if err := Settle(dst); !errors.Is(err, syscall.EIO) {
		t.Errorf("the disk refused: %v, want EIO", err)
	}
	if want := []string{"sync " + dst}; !slices.Equal(calls, want) {
		t.Errorf("the disk refused: %q, want %q", calls, want)
	}
	calls, refuse = nil, nil
	must(t, Settle(dst))
	if want := []string{"sync " + dst, "remove " + work, "sync " + dst}; !slices.Equal(calls, want) {
		t.Errorf("%q, want %q", calls, want)
	}
}

// Everything is back in dst, and only the work folder couldn't be removed: nothing in it is needed.
func TestSettle_OnlyRemovingFails(t *testing.T) {
	quick(t)
	s := unfinishedSwap(t)
	do.RemoveAll = func(p string) error { return &fs.PathError{Op: "unlinkat", Path: p, Err: syscall.EIO} }
	err := Settle(s.dst)
	names(t, err, `Nothing is lost: all of the data is in "`+s.dst+`"`)
	if strings.Contains(err.Error(), "some of it") || strings.Contains(err.Error(), "don't delete") {
		t.Errorf("the old data is all back, but: %v", err)
	}
}

// The disk has the other name before anything in the folder goes; when it doesn't say so, nothing goes.
func TestDiscard_RenamedOnTheDiskFirst(t *testing.T) {
	seams(t)
	dir := filepath.Join(tempDir(t), "hops.new")
	dataFolder(t, dir, "a")
	whole := snapshot(t, dir)
	syncs := do.SyncDir
	do.SyncDir = func(string) error { return syscall.EIO }
	still, err := discard(dir)
	if still != dir+unneeded || !errors.Is(err, syscall.EIO) {
		t.Errorf("the disk refused: %q, %v", still, err)
	}
	sameTree(t, "the folder", snapshot(t, dir+unneeded), whole, true)
	absent(t, dir)
	must(t, os.Rename(dir+unneeded, dir))
	do.SyncDir = syncs
	_, err = discard(dir)
	must(t, err)
	absent(t, dir, dir+unneeded)
}

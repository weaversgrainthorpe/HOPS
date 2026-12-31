package store

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// bytesRead is how many bytes this program has read so far (Linux counts them).
func bytesRead(t *testing.T) int64 {
	t.Helper()
	raw, err := os.ReadFile("/proc/self/io")
	if err != nil {
		t.Fatal("this Linux doesn't count what a program reads: ", err)
	}
	m := regexp.MustCompile(`rchar: (\d+)`).FindSubmatch(raw)
	if m == nil {
		t.Fatalf("no count in %q", raw)
	}
	n, err := strconv.ParseInt(string(m[1]), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Task 9.01's review, note 2: a Pi Zero reads a backup's pictures slowly, so a download reads each picture once while it
// is copied in, and at most twice when one of them turns out to have been changed.
func TestADownloadReadsEachPictureOnce(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	const size = 4 << 20
	shas := []string{f.sha}
	for _, name := range []string{"a", "b", "c"} {
		b := pngBytes(name + strings.Repeat("x", size))
		if _, err := f.p.AddIcon(ctx, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: name}); err != nil {
			t.Fatal(err)
		}
		shas = append(shas, fingerprint(b))
	}
	b := f.make(t, backupByYou)
	reads := func() (times float64, missing []string) {
		t.Helper()
		before := bytesRead(t)
		_, missing, done, err := f.s.BuildArchive(ctx, b.FileName)
		if err != nil {
			t.Fatal(err)
		}
		done()
		return float64(bytesRead(t)-before) / (3 * size), missing
	}
	if times, missing := reads(); times > 1.5 || len(missing) != 0 {
		t.Errorf("each picture is read %.1f times, left out %v; want once, and none", times, missing)
	}
	slices.Sort(shas)
	last := shas[len(shas)-1]
	if last == f.sha { // the small one: change the big one before it
		last = shas[len(shas)-2]
	}
	path := filepath.Join(f.p.Dir(), last+".png")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 1
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if times, missing := reads(); times > 2.2 || !slices.Equal(missing, []string{last + ".png"}) {
		t.Errorf("each picture is read %.1f times, left out %v; want at most twice, and the changed one", times, missing)
	}
}

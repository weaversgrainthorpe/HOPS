package store

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"hash/crc32"
	"math"
	"slices"
	"strings"
	"testing"
)

// rezipDeclaring writes the entries as a new archive, stored as they are, each declaring the size declared[name]
// gives it (its true size when not listed): a crafted archive's central directory can say anything.
func rezipDeclaring(t *testing.T, entries map[string][]byte, declared map[string]uint64) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		b := entries[name]
		size, ok := declared[name]
		if !ok {
			size = uint64(len(b))
		}
		w, err := zw.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Store, CRC32: crc32.ChecksumIEEE(b),
			CompressedSize64: uint64(len(b)), UncompressedSize64: size})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Task 5.A4b §0.2: an archive whose entries declare sizes that add up past what a 64-bit count holds (so the sum
// wraps round to a small number) is refused as too large, in the words an honest oversized archive gets; nothing
// is stored and nothing is left behind.
func TestAnArchiveWhoseDeclaredSizesWrapIsRefusedAsTooLarge(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	b := f.make(t, backupByYou)
	entries := zipEntries(t, buildArchive(t, f, b.FileName))
	pic := "pictures/" + f.sha + ".png"
	if entries[pic] == nil {
		t.Fatalf("the fixture's archive has no picture: %v", keysOf(entries))
	}
	var others uint64
	for name, e := range entries {
		if name != pic {
			others += uint64(len(e))
		}
	}
	// The picture declares what brings the sum back round to 1 byte past the others: well under any limit.
	wrap := math.MaxUint64 - others + 2
	if got := others + wrap; got >= others {
		t.Fatalf("the sizes don't wrap: %d", got)
	}
	before := count(t, f.db, `SELECT count(*) FROM backups`)
	_, err := f.s.AddFromFile(ctx, bytes.NewReader(rezipDeclaring(t, entries, map[string]uint64{pic: wrap})), testLimits)
	wantNotUsable(t, err, "the archive's contents are larger than")
	wantNotUsable(t, err, "Largest backup you can upload, in Settings › Global settings › Uploads")
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != before {
		t.Fatalf("%d backups after the refusal, want %d", n, before)
	}
	if got := backupFilesIn(t, f.s.Dir()); !slices.Equal(got, []string{b.FileName}) {
		t.Fatalf("files left behind: %v", got)
	}

	// Two entries that each declare more than half of what a count holds wrap the same way.
	half := uint64(math.MaxUint64/2 + 1)
	_, err = f.s.AddFromFile(ctx, bytes.NewReader(rezipDeclaring(t, entries, map[string]uint64{pic: half, archiveManifest: half})), testLimits)
	wantNotUsable(t, err, "the archive's contents are larger than")

	// An honest archive still comes in (the fixture's own backup is already there, so a copy with a fresh
	// fingerprint is refused only as a duplicate, never as too large).
	_, err = f.s.AddFromFile(ctx, bytes.NewReader(rezipDeclaring(t, entries, nil)), testLimits)
	if err != nil {
		var nu *NotUsableBackup
		if errors.As(err, &nu) && strings.Contains(nu.Why, "larger than") {
			t.Fatalf("an honest archive was refused as too large: %v", err)
		}
	}
}

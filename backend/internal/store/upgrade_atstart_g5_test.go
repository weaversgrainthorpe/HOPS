package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
)

// Review 3.6e fixes G5: a store failure met inside the upgrade, as the can't-start page says it. Each sentence says
// once that nothing changed, names what HOPS was doing in the reader's words, and gives the data-folder advice only
// for a cause on the disk or in the data folder; a fault in HOPS itself says so (the page then asks for a report).
func TestAStoreFailureInsideTheUpgradeReadsAsOneSentence(t *testing.T) {
	u := &upgrade{release: "3.2.0", backedUp: true}
	full := &os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}
	const lead = "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: "
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"a picture HOPS couldn't write, the disk full", failure(pictureWriteFailed, "writing the picture's file", full),
			lead + "HOPS couldn't save a picture from your old data (check the disk HOPS keeps its data on has room)"},
		{"a picture HOPS couldn't write, the folder read-only", failure(pictureWriteFailed, "writing the picture's file",
			&os.PathError{Op: "open", Path: "x", Err: syscall.EROFS}), lead + "HOPS couldn't save a picture from your old data " +
			"(check that HOPS is allowed to use its data folder and that the disk it is on is working)"},
		{"a picture's row HOPS couldn't add", failure(addFailed, "adding the picture's row", errors.New("disk I/O error")),
			lead + "HOPS couldn't save a picture from your old data (check that HOPS is allowed to use its data folder " +
				"and that the disk it is on is working)"},
		{"the list of removed pictures", failure(removalFailed, "adding the list", full),
			lead + "HOPS couldn't record the list of removed pictures (check the disk HOPS keeps its data on has room)"},
	} {
		f := u.fail(UpgradeFailConvert, c.err)
		if want := c.want + ". " + copyInBackups; f.What != want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, f.What, want)
		}
	}
}

// A fault in HOPS itself (a picture brought in with no way in HOPS knows, an adder used after its transaction ended)
// is said as one, with no data-folder advice: nothing the admin can put right there. The page's own step asks for a
// report.
func TestAFaultInHOPSInsideTheUpgradeIsSaidAsOne(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	u := &upgrade{release: "3.2.0", backedUp: true}
	var faults []error
	err := f.p.WithPictures(ctx, f.db, func(_ *sql.Tx, add *Adder) error {
		_, err := add.Icon(NewPicture{AddedBy: "nowhere HOPS knows", Bytes: pngBytes("x"), Name: "X"})
		faults = append(faults, err)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var late *Adder
	if err := f.p.WithPictures(ctx, f.db, func(_ *sql.Tx, add *Adder) error { late = add; return nil }); err != nil {
		t.Fatal(err)
	}
	_, lateErr := late.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("y"), Name: "Y"})
	faults = append(faults, lateErr)
	want := "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: HOPS couldn't save a picture " +
		"from your old data. This is a fault in HOPS, not something you did. "
	for i, e := range faults {
		if e == nil {
			t.Fatalf("fault %d: no error", i)
		}
		uf := u.fail(UpgradeFailConvert, e)
		if uf.What != want+copyInBackups {
			t.Errorf("fault %d:\n got %q\nwant %q", i, uf.What, want+copyInBackups)
		}
		if strings.Contains(strings.TrimSuffix(uf.What, copyInBackups), "data folder") || !uf.AsksForReport() {
			t.Errorf("fault %d: data-folder advice, or no report asked for: %q", i, uf.Plain())
		}
	}
}

// The can't-start page's three data-folder next steps are the one at-start sentence (review M2; tenet 12): a failed
// upgrade read, and part of the data folder that couldn't be read.
func TestCantStartPageSaysTheOneDataFolderSentence(t *testing.T) {
	if want := "Start HOPS again to try once more. If it happens again, check that HOPS is allowed to use its data folder " +
		"and that the disk it is on is working"; upgradeUnreadableToDo != want {
		t.Errorf("upgradeUnreadableToDo = %q\nwant %q", upgradeUnreadableToDo, want)
	}
	if want := "HOPS couldn't read part of the folder it keeps its data in, so it changed nothing and keeps your data as it " +
		"was. Check that HOPS is allowed to use its data folder and that the disk it is on is working, then start HOPS " +
		"again"; dataFolderUnreadable != want {
		t.Errorf("dataFolderUnreadable = %q\nwant %q", dataFolderUnreadable, want)
	}
}

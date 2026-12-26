package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Review 1, finding 1: a rolled-back add never deletes a file a committed picture row uses. Add A
// writes the file and rolls back; before A's files are settled, add B of the same bytes commits.
func TestReviewDoneFalseAfterOtherCommit(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	b := pngBytes("shared by two adds")
	var added *Added
	p.beforeFinish = func() {
		p.beforeFinish = nil // B's own end runs plainly
		var err error
		if added, err = p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "B"}); err != nil { // finds the file, commits
			t.Fatal(err)
		}
	}
	stop := errors.New("A rolls back")
	err := p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) error {
		if _, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "A"}); err != nil { // writes the file
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) || added == nil {
		t.Fatalf("A: %v; B: %+v", err, added)
	}
	if _, err := os.Stat(filepath.Join(p.Dir(), fingerprint(b)+".png")); err != nil {
		t.Fatalf("committed entry %d lost its file: %v", added.ID, err)
	}
}

// Review 1, finding 2: the sweep and an add in a transaction of its own must not wait for each other
// for ever on HOPS's one database connection (the store's tests all run on one, as HOPS does).
func TestReviewSweepDeadlock(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	for _, s := range []string{"first", "second"} { // two pictures nothing uses: the sweep's candidates
		if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes(s), Name: s}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`DELETE FROM icons`); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	addDone := make(chan error, 1)
	realRemove := p.ops.remove
	once := false
	p.ops.remove = func(path string) error {
		if !once { // while the sweep removes its first file, an add takes the connection
			once = true
			go func() {
				addDone <- p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) error {
					close(started)
					_, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("third"), Name: "third"})
					return err
				})
			}()
			<-started
		}
		return realRemove(path)
	}
	sweepDone := make(chan error, 1)
	go func() { _, err := p.Sweep(ctx, db); sweepDone <- err }()
	for i := 0; i < 2; i++ {
		select {
		case err := <-sweepDone:
			if err != nil {
				t.Fatal(err)
			}
		case err := <-addDone:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the sweep and the add are waiting for each other")
		}
	}
}

// Review 1, finding 3: a missing file the door wrote back for an entry that was already there is not
// removed again when that add's transaction rolls back.
func TestReviewRepairNotUndoneByRollback(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	b := pngBytes("repaired")
	if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "R"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.Dir(), fingerprint(b)+".png")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("the caller's work failed")
	err := p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) error {
		if _, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "R"}); err != nil { // writes the file back
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the repaired file of a committed entry was removed again: %v", err)
	}
}

// Review 1, finding 6: the sweep keeps a file whose row came back between its rows and its files.
func TestReviewSweepAddedAgainSince(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	b := pngBytes("back again")
	if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Back"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM icons`); err != nil {
		t.Fatal(err)
	}
	p.afterSweepRows = func() { // its row comes back, as an add that committed meanwhile leaves it
		if _, err := db.Exec(`INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES (?, 'image/png', 1, 1)`, fingerprint(b)); err != nil {
			t.Fatal(err)
		}
	}
	swept, err := p.Sweep(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(swept.Removed) != 0 || len(pictureFiles(t, p.Dir())) != 1 {
		t.Fatalf("the sweep removed a file whose row came back: %+v", swept)
	}
}

// Review 1, finding 7: the folder is written to disk after the rename; if it can't be, the add fails
// and leaves nothing.
func TestReviewFolderSynced(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	var synced []string
	p.ops.syncDir = func(dir string) error { synced = append(synced, dir); return nil }
	if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("durable"), Name: "D"}); err != nil {
		t.Fatal(err)
	}
	if len(synced) != 1 || synced[0] != p.Dir() {
		t.Fatalf("folder synced: %v; want the pictures folder once", synced)
	}
	p.ops.syncDir = func(string) error { return errors.New("input/output error") }
	before := dump(t, db)
	_, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("not durable"), Name: "N"})
	var f *Failure
	if !errors.As(err, &f) || !strings.Contains(f.Detail(), "input/output error") || len(pictureFiles(t, p.Dir())) != 1 || dump(t, db) != before {
		t.Fatalf("got %v, files %v", err, pictureFiles(t, p.Dir()))
	}
}

// Review 1, finding 13: Check database never lists a file an add is still working on.
func TestReviewCheckSkipsInFlight(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	var check *PictureCheck
	p.beforeFinish = func() { // the add's transaction has ended; its files aren't settled yet
		var err error
		if check, err = p.Check(ctx, db, false); err != nil {
			t.Fatal(err)
		}
	}
	stop := errors.New("rolls back")
	_ = p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) error {
		if _, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("busy"), Name: "B"}); err != nil {
			return err
		}
		return stop
	})
	if check == nil || len(check.NoRow) != 0 {
		t.Fatalf("Check listed a file an add is working on: %+v", check)
	}
}

// Review 1, finding 5: a slideshow closes up after a picture is taken out of its middle.
func TestReviewSlideshowClosesUp(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	var refs []string
	var mid int64
	for i, s := range []string{"s1", "s2", "s3", "s4"} {
		a, err := p.AddBackground(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: jpegBytes(s), Name: s})
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, a.Ref)
		if i == 1 {
			mid = a.ID
		}
	}
	d := sample()
	d.Background.Images = refs
	mustSave(t, db, d, 0)
	if _, err := p.DeleteBackground(ctx, db, mid, true); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT position FROM slideshow_pictures ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}
	var got []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		got = append(got, n)
	}
	rows.Close()
	if len(got) != 3 || got[0] != 0 || got[1] != 1 || got[2] != 2 {
		t.Fatalf("positions after the delete: %v; want 0, 1, 2", got)
	}
	tree, err := Assemble(ctx, db, "d")
	if err != nil {
		t.Fatal(err)
	}
	if im := tree.Dashboard.Background.Images; len(im) != 3 || im[0] != refs[0] || im[1] != refs[2] || im[2] != refs[3] {
		t.Fatalf("slides %v; want %v without the second", im, refs)
	}
}

// Review 1, finding 11: more than ten uses are said as ten and "and N more", never cut silently.
func TestReviewCappedUses(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	icon, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("everywhere"), Name: "Everywhere"})
	if err != nil {
		t.Fatal(err)
	}
	d := &Dashboard{ID: "d", Name: "Home", Path: "/home"}
	for i := 0; i < 13; i++ {
		d.Tabs = append(d.Tabs, &Tab{ID: "t" + string(rune('a'+i)), Name: "Tab " + string(rune('A'+i)), Look: Look{Icon: icon.Ref}, Items: []*Item{}})
	}
	mustSave(t, db, d, 0)
	_, err = p.DeleteIcon(ctx, db, icon.ID, false)
	var r *Refused
	if !errorsAs(err, &r) {
		t.Fatalf("got %v; want a refusal", err)
	}
	if len(r.Uses) != maxUsesListed || r.MoreUses != 3 || !strings.Contains(r.Plain(), "; and 3 more") {
		t.Fatalf("%d listed, %d more: %q", len(r.Uses), r.MoreUses, r.Plain())
	}
}

// Review 1, finding 12: Check's closing words fit the case.
func TestReviewCheckWordsPerCase(t *testing.T) {
	icon := PictureProblem{File: "x.png", Entries: []PictureEntryUses{{Table: "icons", Name: "Plex"}}}
	bg := PictureProblem{File: "y.jpg", Entries: []PictureEntryUses{{Table: "backgrounds", Name: "Sea"}}}
	backup := PictureProblem{File: "z.png", Backups: 2}
	for _, c := range []struct {
		p         PictureProblem
		want, not string
	}{
		// Review 3.6c list r7, R7-2: each says where to delete it or add it again, with that page's button words.
		{icon, ". Delete it on Settings › Icons (tiles then show HOPS's plain icon, and anything else has no icon), or add the same picture again there with Upload icons", "what's behind"},
		{bg, ". Delete it on Settings › Backgrounds (HOPS then shows what's behind it), or add the same picture again there with Upload backgrounds", "plain icon"},
		{backup, "keeps it for the 2 backups that need it", "Delete it on"},
	} {
		w := c.p.Plain(true)
		plainWords(t, w)
		if !strings.Contains(w, c.want) || strings.Contains(w, c.not) {
			t.Errorf("%q: want %q and not %q", w, c.want, c.not)
		}
	}
}

// Review 1, finding 16: a file HOPS can't look at is "couldn't check", never "missing".
func TestReviewStatErrorIsCouldntCheck(t *testing.T) {
	db, p, _, _ := usedSetup(t)
	p.ops.stat = func(string) (os.FileInfo, error) { return nil, os.ErrPermission }
	c, err := p.Check(context.Background(), db, false)
	var f *Failure
	if !errorsAs(err, &f) || c != nil {
		t.Fatalf("got %+v, %v; want a failure", c, err)
	}
}

func errorsAs(err error, target any) bool { return errors.As(err, target) }

// b12n: a pictures folder HOPS can't look in (its place is a file, say) is the data folder's to fix, so an add says
// the data-folder sentence, as a picture it couldn't write does, never "restart HOPS" (controller, b12n; tenet 12).
func TestAddPictureFolderCantBeCheckedSaysTheDataFolder(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	p.ops.stat = func(path string) (os.FileInfo, error) {
		return nil, &os.PathError{Op: "stat", Path: path, Err: syscall.ENOTDIR}
	}
	before := dump(t, db)
	_, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("unchecked"), Name: "U"})
	var f *Failure
	if !errors.As(err, &f) || f.What != pictureWriteFailed || dump(t, db) != before {
		t.Fatalf("got %v; want %q and nothing changed", err, pictureWriteFailed)
	}
	if strings.Contains(f.Plain(), "restart HOPS") || !strings.Contains(f.Plain(), plainerr.DataFolderCheckSentence) {
		t.Errorf("words: %q", f.Plain())
	}
}

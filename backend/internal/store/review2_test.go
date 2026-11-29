package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// twoConnections is a store database with two connections (WAL, so a reader doesn't wait for a writer),
// to prove the picture store's file rules don't rest on HOPS having one connection.
func twoConnections(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "store.db")+
		"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = db.Close() })
	if err := Create(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func fileThere(t *testing.T, p *Pictures, b []byte, ext, what string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(p.Dir(), fingerprint(b)+ext)); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

// Review 2, R2-1 (sweep): add B touches the file before the sweep's turn snapshot, commits after its
// row check, and is settled before its final turn: B's committed row keeps its file.
func TestReview2SweepTwoConnections(t *testing.T) {
	ctx := context.Background()
	db, p := twoConnections(t), newPictures(t)
	b := pngBytes("swept while added")
	if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Old"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM icons`); err != nil {
		t.Fatal(err)
	}
	touched, commit, bDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	p.afterSweepRows = func() {
		go func() {
			bDone <- p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) error {
				_, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "B"})
				close(touched)
				<-commit
				return err
			})
		}()
		<-touched
	}
	p.sweepBeforeLock = func() { close(commit); bErr := <-bDone; bDone <- bErr }
	if _, err := p.Sweep(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := <-bDone; err != nil {
		t.Fatal(err)
	}
	if count(t, db, `SELECT count(*) FROM icons WHERE name = 'B'`) != 1 {
		t.Fatal("B didn't commit")
	}
	fileThere(t, p, b, ".png", "B's committed entry lost its file")
}

// Review 2, R2-1 (finish): A writes the file and rolls back; B touches the file before A's turn
// snapshot, commits after A's row check, and is settled before A's final turn: B keeps its file.
func TestReview2FinishTwoConnections(t *testing.T) {
	ctx := context.Background()
	db, p := twoConnections(t), newPictures(t)
	b := pngBytes("finished while added")
	touched, commit, bDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	p.beforeFinish = func() { // A has rolled back; its files aren't settled yet
		p.beforeFinish = nil
		go func() {
			bDone <- p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) error {
				_, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "B"})
				close(touched)
				<-commit
				return err
			})
		}()
		<-touched
	}
	p.finishBeforeLock = func() { // A's row check is done (B not committed yet): B commits and is settled
		p.finishBeforeLock = nil
		close(commit)
		bErr := <-bDone
		bDone <- bErr
	}
	stop := errors.New("A rolls back")
	err := p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) error {
		if _, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "A"}); err != nil { // writes the file
			return err
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if err := <-bDone; err != nil {
		t.Fatal(err)
	}
	if count(t, db, `SELECT count(*) FROM icons WHERE name = 'B'`) != 1 {
		t.Fatal("B didn't commit")
	}
	fileThere(t, p, b, ".png", "B's committed entry lost its file")
}

// Review 2, R2-2: an add that lands between the row check and the final turn is seen by its turn count,
// in the sweep and in finish (one connection, as HOPS).
func TestReview2AddLandsBeforeTheFinalTurn(t *testing.T) {
	ctx := context.Background()
	t.Run("sweep", func(t *testing.T) {
		db, p := created(t), newPictures(t)
		b := pngBytes("sweep landing")
		if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "Old"}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`DELETE FROM icons`); err != nil {
			t.Fatal(err)
		}
		p.sweepBeforeLock = func() {
			if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "New"}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := p.Sweep(ctx, db); err != nil {
			t.Fatal(err)
		}
		fileThere(t, p, b, ".png", "the sweep removed the file of an add that landed before its final turn")
	})
	t.Run("finish", func(t *testing.T) {
		db, p := created(t), newPictures(t)
		b := pngBytes("finish landing")
		p.finishBeforeLock = func() {
			p.finishBeforeLock = nil
			if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "New"}); err != nil {
				t.Fatal(err)
			}
		}
		stop := errors.New("rolls back")
		_ = p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) error {
			if _, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: b, Name: "A"}); err != nil {
				return err
			}
			return stop
		})
		fileThere(t, p, b, ".png", "a rolled-back add removed the file of an add that landed before its final turn")
	})
}

// Review 2, R2-3: a cancelled request still settles its files: a rolled-back add's file goes, and the
// sweep's re-check still answers.
func TestReview2CancelledContext(t *testing.T) {
	t.Run("finish", func(t *testing.T) {
		db, p := created(t), newPictures(t)
		ctx, cancel := context.WithCancel(context.Background())
		_ = p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) error {
			if _, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("cancelled"), Name: "C"}); err != nil {
				return err
			}
			cancel()
			return ctx.Err()
		})
		if files := pictureFiles(t, p.Dir()); len(files) != 0 {
			t.Fatalf("a cancelled add left its file: %v", files)
		}
	})
	t.Run("sweep", func(t *testing.T) {
		db, p := created(t), newPictures(t)
		if _, err := p.AddIcon(context.Background(), db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("swept"), Name: "S"}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`DELETE FROM icons`); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		p.afterSweepRows = cancel
		swept, err := p.Sweep(ctx, db)
		if err != nil || len(swept.Removed) != 1 || len(swept.NotRemoved) != 0 {
			t.Fatalf("a cancelled sweep: %+v, %v", swept, err)
		}
	})
}

// Review 2, R2-2 (deadlock): an add takes the connection before the sweep's row queries; a sweep that
// held filesMu across them would wait for ever.
func TestReview2SweepDeadlockBeforeQueries(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	if _, err := p.AddIcon(ctx, db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("candidate"), Name: "C"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM icons`); err != nil {
		t.Fatal(err)
	}
	started, goOn, addDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	p.afterSweepRows = func() {
		go func() {
			addDone <- p.WithPictures(ctx, db, func(_ *sql.Tx, add *Adder) error {
				close(started) // this add holds the one connection from here
				<-goOn         // until the sweep is about to ask the database
				_, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("other"), Name: "O"})
				return err
			})
		}()
		<-started
	}
	p.sweepBeforeQueries = func() { close(goOn) }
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

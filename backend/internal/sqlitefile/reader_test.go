package sqlitefile

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The reader (Task 5.A7b, owner 2026-12-21: "1 - a"): viewers' reads go through a second, read-only way into hops.db,
// so they never queue behind, or in front of, everything else on the one connection HOPS saves through.

func readerPair(t *testing.T) (main, reader *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hops.db")
	main, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = main.Close() })
	if _, err := main.Exec(`CREATE TABLE t (v INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := main.Exec(`INSERT INTO t (v) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	reader, err = OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	return main, reader
}

func countOn(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The stale-data rule: a save on the main connection is seen by the very next read on the reader, on every one of its
// connections (each is a new read, never one kept open from before the save).
func TestTheReaderSeesASaveAtOnce(t *testing.T) {
	main, reader := readerPair(t)
	if n := countOn(t, reader); n != 1 {
		t.Fatalf("reader sees %d rows before the save, want 1", n)
	}
	for want := 2; want <= 2+readerConns; want++ {
		if _, err := main.Exec(`INSERT INTO t (v) VALUES (?)`, want); err != nil {
			t.Fatal(err)
		}
		// Hold every reader connection but one, so each round reads on another connection.
		ctx := context.Background()
		var held []*sql.Conn
		for i := 0; i < (want-2)%readerConns; i++ {
			c, err := reader.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, c)
		}
		if n := countOn(t, reader); n != want {
			t.Fatalf("reader sees %d rows straight after the save, want %d", n, want)
		}
		for _, c := range held {
			_ = c.Close()
		}
	}
}

// A save under way on the main connection neither blocks the reader nor shows it half done (WAL: a reader reads the
// last finished save); once it is finished, the next read has it.
func TestTheReaderNeverSeesAHalfDoneSaveAndIsntHeldUpByIt(t *testing.T) {
	main, reader := readerPair(t)
	tx, err := main.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO t (v) VALUES (2)`); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		var n int
		if err := reader.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil {
			n = -1
		}
		done <- n
	}()
	select {
	case n := <-done:
		if n != 1 {
			t.Fatalf("reader saw %d rows while the save was under way, want the 1 already saved", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the reader waited for a save under way on the main connection")
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if n := countOn(t, reader); n != 2 {
		t.Fatalf("reader sees %d rows after the save finished, want 2", n)
	}
}

// The reader can't change anything: a write through it fails, and says so.
func TestTheReaderCantWrite(t *testing.T) {
	_, reader := readerPair(t)
	if _, err := reader.Exec(`INSERT INTO t (v) VALUES (9)`); err == nil || !strings.Contains(strings.ToLower(err.Error()), "readonly") {
		t.Fatalf("a write through the reader: %v, want a read-only refusal", err)
	}
}

// Pi Zero (tenet 4): the reader's connections are few, and each keeps a small cache.
func TestTheReaderIsSmall(t *testing.T) {
	_, reader := readerPair(t)
	if n := reader.Stats().MaxOpenConnections; n != readerConns || n > 4 {
		t.Fatalf("MaxOpenConnections = %d, want %d (at most 4)", n, readerConns)
	}
	ctx := context.Background()
	var conns []*sql.Conn
	for range readerConns {
		c, err := reader.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		conns = append(conns, c)
	}
	for i, c := range conns {
		var cache, busy int
		if err := c.QueryRowContext(ctx, `PRAGMA cache_size`).Scan(&cache); err != nil {
			t.Fatal(err)
		}
		if err := c.QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&busy); err != nil {
			t.Fatal(err)
		}
		if cache != -readerCacheKiB || busy != 5000 {
			t.Errorf("connection %d: cache_size %d busy_timeout %d, want %d and 5000", i+1, cache, busy, -readerCacheKiB)
		}
	}
}

// A database that isn't there is never made by the reader: opening it fails, and no file is left.
func TestTheReaderOfAMissingDatabaseFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db, err := OpenReader(path)
	if err == nil {
		_ = db.Close()
		t.Fatal("the reader of a missing database opened")
	}
	if _, serr := os.Stat(path); !errors.Is(serr, os.ErrNotExist) {
		t.Fatalf("a file was left at %s: %v", path, serr)
	}
}

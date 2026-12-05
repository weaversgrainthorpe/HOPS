package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"runtime"
	"testing"
)

// A content print streams each value into the hash: a large value never costs many times its size in memory
// (3.6b review S10: a 20 MB value took ~1 GB of allocations and ~400 MB of heap, too much for a Pi Zero).
func TestAContentPrintCostsLittleMoreThanTheValuesItReads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	mustExec(t, db, `CREATE TABLE big (b BLOB, s TEXT)`)
	const size = 8 << 20
	mustExec(t, db, `INSERT INTO big VALUES (randomblob(8388608), hex(randomblob(4194304)))`)
	ctx := context.Background()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	first, err := tablesPrint(ctx, db, []string{"big"})
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > 4*2*size {
		t.Fatalf("printing 16 MB of values allocated %d MB", got>>20)
	}
	// The same values, the same print; another value, another.
	if again, _ := tablesPrint(ctx, db, []string{"big"}); again != first {
		t.Fatal("the print changed")
	}
	mustExec(t, db, `UPDATE big SET s = s || 'x'`)
	if other, _ := tablesPrint(ctx, db, []string{"big"}); other == first {
		t.Fatal("another value, the same print")
	}
}

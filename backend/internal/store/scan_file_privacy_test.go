package store

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 142 on the tables (phase 3.7b, b20): a file check's public names are gone from the disk once the check is
// cleared or a new scan takes its place: their rows are overwritten (secure_delete, on from database.Open, as the
// tables are opened) and the journal is emptied, so no copy stays readable in the database or its write-ahead log.
func TestAClearedFileCheckLeavesNoNamesOnDisk(t *testing.T) {
	for _, how := range []string{"cleared", "replaced by a new scan"} {
		t.Run(how, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "hops.db")
			db, err := database.Open(path)
			must(t, err)
			t.Cleanup(func() { _ = db.Close() })
			var on int
			if err := db.QueryRow(`PRAGMA secure_delete`).Scan(&on); err != nil || on != 1 {
				t.Fatalf("secure_delete = %d (%v), want on from database.Open", on, err)
			}
			must(t, Create(ctx, db))
			sink := ScanSink{DB: db}
			run, err := sink.Start(ctx, discovery.NewScanOf(discovery.ScanParams{Intensity: discovery.IntensityFile},
				&discovery.FilePlan{Upload: discovery.FileUploadNotes{Found: 2000}}, 100))
			must(t, err)
			var entries []FileEntry
			for i := range 2000 {
				entries = append(entries, FileEntry{Group: discovery.FileGroupPublic, Address: fmt.Sprintf("pub%04d.example.com", i)})
			}
			must(t, sink.AddFileEntries(ctx, run, entries))
			if in := namesOnDisk(t, path, "pub0001.example.com"); len(in) == 0 {
				t.Fatal("test set-up: the names never reached the disk")
			}
			if how == "cleared" {
				must(t, sink.Clear(ctx))
			} else {
				_, err := sink.Start(ctx, discovery.NewScanOf(discovery.ScanParams{Ranges: "192.168.1.0/24",
					Intensity: discovery.IntensityLight}, nil, 200))
				must(t, err)
			}
			if in := namesOnDisk(t, path, "example.com"); len(in) > 0 {
				t.Errorf("a public name of the file check is still readable in %v", in)
			}
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM scan_file_entries`).Scan(&n); err != nil || n != 0 {
				t.Errorf("%d entries left (err %v)", n, err)
			}
		})
	}
}

// namesOnDisk answers which of the database's files (the database and its write-ahead log) hold needle.
func namesOnDisk(t *testing.T, dbPath, needle string) []string {
	t.Helper()
	var in []string
	for _, p := range []string{dbPath, dbPath + "-wal"} {
		b, err := os.ReadFile(p)
		if os.IsNotExist(err) {
			continue
		}
		must(t, err)
		if bytes.Contains(b, []byte(needle)) {
			in = append(in, filepath.Base(p))
		}
	}
	return in
}

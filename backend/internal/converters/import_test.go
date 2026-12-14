package converters

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b4: a Homer, Dashy or Heimdall file comes in through the one door: its converter's HOPS 2 dashboards,
// then store.ImportFile. Its rows are those the upgrade's conversion makes of the same HOPS 2 dashboards.

func importDB(t *testing.T) (*sql.DB, *store.Pictures) {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "hops.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Create(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db, store.NewPictures(filepath.Join(dir, "pictures"))
}

type noPictures struct{}

func (noPictures) Picture(string, string) (store.OldPicture, bool, error) {
	return store.OldPicture{}, false, nil
}

var idsRe = regexp.MustCompile(`"(id|revision)":("[^"]*"|\d+),?`)

// rowsOf is db's dashboards by content: ids and revisions left out.
func rowsOf(t *testing.T, db *sql.DB, p *store.Pictures) string {
	t.Helper()
	e, err := store.ExportFile(context.Background(), db, p, store.ExportScope{}, time.Unix(0, 0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(e.File.Dashboards)
	if err != nil {
		t.Fatal(err)
	}
	return idsRe.ReplaceAllString(string(b), "")
}

func TestImportOtherAppsGiveTheUpgradesRows(t *testing.T) {
	for _, tc := range []struct {
		file    string
		convert func([]byte) ([]byte, []Note, error)
	}{
		{"homer-homelab.yml", ConvertFromHomer},
		{"dashy-homelab.yml", ConvertFromDashy},
		{"heimdall-export.json", ConvertFromHeimdall},
		{"heimdall/heimdall-2.8.4-app.sqlite", ConvertFromHeimdallSQLite},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			v2, wantNotes, err := tc.convert(data)
			if err != nil {
				t.Fatal(err)
			}
			var doc configdoc.Obj
			if err := json.Unmarshal(v2, &doc); err != nil {
				t.Fatal(err)
			}
			wdb, wp := importDB(t)
			ctx := context.Background()
			if err := wp.WithPictures(ctx, wdb, func(tx *sql.Tx, add *store.Adder) error {
				_, _, err := store.ConvertAndSave(ctx, tx, add, doc, noPictures{})
				return err
			}); err != nil {
				t.Fatalf("the upgrade's conversion: %v", err)
			}
			gdb, gp := importDB(t)
			im, notes, err := Import(ctx, gdb, gp, data, store.ImportOptions{})
			if err != nil {
				t.Fatalf("Import: %v", err)
			}
			if len(im.Dashboards) == 0 || len(notes) != len(wantNotes) {
				t.Fatalf("imported %+v with %d notes, want dashboards and the converter's %d notes", im.Dashboards, len(notes), len(wantNotes))
			}
			if a, b := rowsOf(t, gdb, gp), rowsOf(t, wdb, wp); a != b {
				t.Fatalf("the import's rows differ from the upgrade's:\n got %s\nwant %s", a, b)
			}
		})
	}
}

// A file HOPS doesn't know is refused, naming what HOPS reads; nothing is added.
func TestImportUnknownFileNamesWhatHOPSReads(t *testing.T) {
	db, p := importDB(t)
	_, _, err := Import(context.Background(), db, p, []byte("just: some\nother: file\n"), store.ImportOptions{})
	var fe *FormatError
	if !errors.As(err, &fe) || !regexp.MustCompile(`HOPS export, Homer's config.yml`).MatchString(fe.Error()) {
		t.Fatalf("refused with %v, want what HOPS reads named", err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM dashboards`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d dashboards after a refusal (%v)", n, err)
	}
}

// Preview reads another app's file as Import would and changes nothing: each dashboard with no match here.
func TestPreviewOtherAppChangesNothing(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "homer-homelab.yml"))
	if err != nil {
		t.Fatal(err)
	}
	db, p := importDB(t)
	before := rowsOf(t, db, p)
	pv, _, err := Preview(context.Background(), db, data)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if len(pv.Dashboards) == 0 || pv.Kind != "hops2" {
		t.Fatalf("preview %+v, want the file's dashboards, read as HOPS 2's", pv)
	}
	for _, r := range pv.Dashboards {
		if r.Match != nil {
			t.Fatalf("%q matched %+v in an empty HOPS", r.Name, r.Match)
		}
	}
	if after := rowsOf(t, db, p); after != before {
		t.Fatalf("the preview changed the dashboards:\n%s\n%s", before, after)
	}
}

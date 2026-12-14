package converters

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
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
			im, notes, _, err := Import(ctx, gdb, gp, data, store.ImportOptions{})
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
	_, _, _, err := Import(context.Background(), db, p, []byte("just: some\nother: file\n"), store.ImportOptions{})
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
	pv, _, _, err := Preview(context.Background(), db, data, false)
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

// Phase 3.9 b6: a Homer tile's logo at another website is copied in once by the import (here from the test's own
// server on 127.0.0.1), as the upgrade copies one in.
func TestImportHomerLogoCopiedIn(t *testing.T) {
	var logo bytes.Buffer // a real picture: an import gives it an upload's checks, which read it
	if err := png.Encode(&logo, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	png := logo.Bytes()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	defer srv.Close()
	fetch := func(ctx context.Context, address string, w io.Writer) error {
		if !strings.HasPrefix(address, srv.URL+"/") {
			t.Fatalf("fetched %s, not from the test's own server", address)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return err
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		_, err = io.Copy(w, res.Body)
		return err
	}
	homer := []byte("title: X\nservices:\n  - name: Apps\n    items:\n      - name: Plex\n        logo: " + srv.URL +
		"/plex.png\n        url: https://plex.example.com\n")
	db, p := importDB(t)
	im, _, _, err := Import(context.Background(), db, p, homer, store.ImportOptions{Fetch: fetch, FileName: "config.yml"})
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 || im.Removal == nil || im.Removal.CopiedIcons != 1 || len(im.Removal.Pictures) != 0 {
		t.Fatalf("%d fetches, pictures %+v: want the logo copied in once", hits.Load(), im.Removal)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM items i JOIN icons c ON c.id = i.icon_id WHERE c.picture_sha256 IS NOT NULL`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d tiles use a copied picture (%v), want 1", n, err)
	}
}

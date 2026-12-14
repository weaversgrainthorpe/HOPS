package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Phase 3.9 b6: the pictures an older file holds at other websites are handled as the upgrade handles them: copied in
// once (fetched before the import's transaction, never in a preview), or removed and recorded on Settings › Database ›
// Removed pictures with the ids of what the import made.

// pictureSite is a test's own web server on 127.0.0.1: /a.png and /sky.png are pictures, anything else is not found.
func pictureSite(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/a.png", "/sky.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes(r.URL.Path))
		case "/damaged.png": // a PNG's first bytes, then junk
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(damagedPNG)
		case "/bg.jpg": // an address whose ending says JPEG, serving a PNG (many sites do)
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(pngBytes(r.URL.Path))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	if !strings.HasPrefix(srv.URL, "http://127.0.0.1:") {
		t.Fatalf("the test's server is at %s, not on 127.0.0.1", srv.URL)
	}
	return srv, &hits
}

// siteFetch fetches only from the test's own server; any other address fails the test.
func siteFetch(t *testing.T, srv *httptest.Server) Fetch {
	return func(ctx context.Context, address string, w io.Writer) error {
		if !strings.HasPrefix(address, srv.URL+"/") {
			t.Errorf("fetched %s, not from the test's own server", address)
			return &FetchFailed{Reason: removalOther, Detail: "not the test's server"}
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
		if res.StatusCode != http.StatusOK {
			return &FetchFailed{Reason: "site-error", Detail: res.Status}
		}
		_, err = io.Copy(w, res.Body)
		return err
	}
}

// outsideDoc is a 3.2-form "Home" whose tile "a" has a picture icon that can be copied, tile "b" one that can't, and
// whose background is a picture that can be copied.
func outsideDoc(t *testing.T, site string) []byte {
	t.Helper()
	doc := doc3(t, link("a", "0", `"iconUrl": "`+site+`/a.png"`)+", "+link("b", "4", `"iconUrl": "`+site+`/gone.png"`),
		`"background": {"type": "image", "value": "`+site+`/sky.png"}`)
	return envelope(t, doc)
}

func removalsOf(t *testing.T, db *sql.DB) []Removal {
	t.Helper()
	l, err := RemovalsNow(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestImportCopiesInOrRemovesOutsidePictures(t *testing.T) {
	srv, hits := pictureSite(t)
	db, p := created(t), newPictures(t)
	im, err := ImportFile(context.Background(), db, p, outsideDoc(t, srv.URL),
		ImportOptions{Fetch: siteFetch(t, srv), FileName: "home.json"})
	if err != nil {
		t.Fatal(err)
	}
	if n := hits.Load(); n != 3 {
		t.Fatalf("%d fetches, want 3 (each picture once)", n)
	}
	// Copied in: tile a's icon and the background are pictures of yours, from an address.
	if n := count(t, db, `SELECT count(*) FROM items i JOIN icons c ON c.id = i.icon_id WHERE c.picture_sha256 = ?`,
		fingerprint(pngBytes("/a.png"))); n != 1 {
		t.Fatalf("%d tiles use the copied icon, want 1", n)
	}
	if n := count(t, db, `SELECT count(*) FROM backgrounds WHERE picture_sha256 = ?`, fingerprint(pngBytes("/sky.png"))); n != 1 {
		t.Fatalf("the copied background is in %d entries, want 1", n)
	}
	// The result: two copied, one removed with why.
	kinds := map[string]int{}
	for _, c := range im.Changes {
		kinds[c.Kind]++
		if c.Kind == ChangeOutsideRemoved && c.Reason != "site-error" {
			t.Errorf("removed for %q, want site-error", c.Reason)
		}
	}
	if kinds[ChangeOutsideCopied] != 2 || kinds[ChangeOutsideRemoved] != 1 {
		t.Fatalf("lines %v, want 2 copied and 1 removed", kinds)
	}
	if im.Removal == nil || im.Removal.CopiedIcons != 1 || im.Removal.CopiedBackgrounds != 1 || len(im.Removal.Pictures) != 1 {
		t.Fatalf("the result's pictures %+v, want 1 icon and 1 background copied, 1 removed", im.Removal)
	}
	// The record: event import, the file's name, the removed picture with the tile the import made.
	l := removalsOf(t, db)
	if len(l) != 1 || l[0].Event != "import" || l[0].FileName != "home.json" || l[0].CopiedIcons != 1 || l[0].CopiedBackgrounds != 1 {
		t.Fatalf("records %+v", l)
	}
	pic := l[0].Pictures
	if len(pic) != 1 || pic[0].Address != srv.URL+"/gone.png" || pic[0].Reason != "site-error" || len(pic[0].Uses) != 1 {
		t.Fatalf("removed %+v", pic)
	}
	u := pic[0].Uses[0]
	var tileB string
	if err := db.QueryRow(`SELECT id FROM items WHERE name = 'B'`).Scan(&tileB); err != nil {
		t.Fatal(err)
	}
	if u.ItemID == "b" || u.ItemID != tileB || u.Now == nil || u.Now.DashboardID != im.Dashboards[0].ID {
		t.Fatalf("the use %+v (now %+v) doesn't lead to the tile the import made (%s on %s)", u, u.Now, tileB, im.Dashboards[0].ID)
	}
}

// Phase 3.9 b13b (1): a picture copied from another website is judged by its bytes, as the upgrade judges it, never
// by its address's ending: a ".jpg" address serving a PNG comes in as that PNG.
func TestImportOutsidePictureIsJudgedByItsBytesNotItsAddress(t *testing.T) {
	srv, _ := pictureSite(t)
	db, p := created(t), newPictures(t)
	file := envelope(t, doc3(t, link("a", "0", `"iconUrl": "`+srv.URL+`/a.png"`),
		`"background": {"type": "image", "value": "`+srv.URL+`/bg.jpg"}`))
	im, err := ImportFile(context.Background(), db, p, file, ImportOptions{Fetch: siteFetch(t, srv), FileName: "home.json"})
	if err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	for _, c := range im.Changes {
		if c.Kind == ChangePictureUnusable || c.Kind == ChangeOutsideRemoved {
			t.Errorf("the background was left out: %+v", c)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM backgrounds WHERE picture_sha256 = ?`, fingerprint(pngBytes("/bg.jpg"))); n != 1 {
		t.Fatalf("the copied background is in %d entries, want 1", n)
	}
}

// Phase 3.9 b14 (7): a damaged picture from another website is refused by the upload's checks, and its old address is
// kept on Settings › Database › Removed pictures, as every other refused picture's is.
func TestImportDamagedOutsidePictureKeepsItsAddress(t *testing.T) {
	srv, _ := pictureSite(t)
	db, p := created(t), newPictures(t)
	file := envelope(t, doc3(t, link("a", "0", `"iconUrl": "`+srv.URL+`/damaged.png"`), ""))
	im, err := ImportFile(context.Background(), db, p, file, ImportOptions{Fetch: siteFetch(t, srv), FileName: "home.json"})
	if err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	l := removalsOf(t, db)
	if len(l) != 1 || len(l[0].Pictures) != 1 || l[0].Pictures[0].Address != srv.URL+"/damaged.png" ||
		l[0].Pictures[0].Reason != removalNotPicture || len(l[0].Pictures[0].Uses) != 1 {
		t.Fatalf("records %+v (changes %+v)", l, im.Changes)
	}
	said := false
	for _, c := range im.Changes {
		if c.Kind == ChangePictureUnusable {
			said = true
			if !strings.Contains(c.Words(), "Its old address is on Settings › Database › Removed pictures.") {
				t.Errorf("the line doesn't say where its old address is: %q", c.Words())
			}
		}
	}
	if !said {
		t.Fatalf("no line for the damaged picture in %+v", im.Changes)
	}
}

// The same for a HOPS 2 file (the inventory's measured case).
func TestImportHOPS2DamagedOutsidePictureKeepsItsAddress(t *testing.T) {
	srv, _ := pictureSite(t)
	db, p := created(t), newPictures(t)
	file := []byte(`{"dashboards": [{"id": "d1", "name": "Home", "path": "/home", "tabs": [{"id": "t1", "name": "Main", "groups": [
		{"id": "g", "name": "G", "entries": [{"id": "tile", "name": "Tile", "url": "http://a.example.com", "iconUrl": "` + srv.URL + `/damaged.png"}]}]}]}]}`)
	im, err := ImportFile(context.Background(), db, p, file, ImportOptions{Fetch: siteFetch(t, srv), FileName: "home.json"})
	if err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	l := removalsOf(t, db)
	if len(l) != 1 || len(l[0].Pictures) != 1 || l[0].Pictures[0].Address != srv.URL+"/damaged.png" ||
		l[0].Pictures[0].Reason != removalNotPicture || len(l[0].Pictures[0].Uses) != 1 {
		t.Fatalf("records %+v (changes %+v)", l, im.Changes)
	}
	said := false
	for _, c := range im.Changes {
		if c.Kind == ChangePictureUnusable {
			said = true
			if !strings.Contains(c.Words(), "Its old address is on Settings › Database › Removed pictures.") {
				t.Errorf("the line doesn't say where its old address is: %q", c.Words())
			}
		}
	}
	if !said {
		t.Fatalf("no line for the damaged picture in %+v", im.Changes)
	}
}

// Importing your own export again: the removed picture's record leads to the new dashboard, never the one already
// here from the same file.
func TestImportOwnExportRecordsTheNewDashboard(t *testing.T) {
	srv, _ := pictureSite(t)
	db, p := created(t), newPictures(t)
	file := outsideDoc(t, srv.URL)
	opts := ImportOptions{Fetch: siteFetch(t, srv), FileName: "home.json"}
	first, err := ImportFile(context.Background(), db, p, file, opts)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ImportFile(context.Background(), db, p, file, opts)
	if err != nil {
		t.Fatal(err)
	}
	if second.Dashboards[0].Name != "Home (2)" {
		t.Fatalf("second import %+v", second.Dashboards)
	}
	l := removalsOf(t, db)
	if len(l) != 2 {
		t.Fatalf("%d records, want 2", len(l))
	}
	newest := l[0] // newest first
	u := newest.Pictures[0].Uses[0]
	if u.Now == nil || u.Now.DashboardID != second.Dashboards[0].ID || u.Now.DashboardID == first.Dashboards[0].ID ||
		u.Dashboard != "Home (2)" {
		t.Fatalf("the newest record's use %+v (now %+v) doesn't lead to the new dashboard %q", u, u.Now, second.Dashboards[0].ID)
	}
	if count(t, db, `SELECT count(*) FROM removed_picture_uses WHERE item_id = 'b' OR dashboard_id = 'd' OR tab_id = 't'`) != 0 {
		t.Fatal("a record keeps the file's own ids")
	}
}

// A skipped dashboard's pictures are never fetched and leave no record; the preview fetches nothing and says what an
// import would try to copy.
func TestImportOutsideSkippedAndPreviewFetchNothing(t *testing.T) {
	srv, hits := pictureSite(t)
	db, p := created(t), newPictures(t)
	file := outsideDoc(t, srv.URL)
	pv, err := ImportFilePreview(context.Background(), db, file, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := pv.Dashboards[0].Outside; len(got.Icons) != 2 || len(got.Backgrounds) != 1 {
		t.Fatalf("the preview's outside pictures %+v, want 2 icons and 1 background", got)
	}
	im, err := ImportFile(context.Background(), db, p, file, ImportOptions{Fetch: siteFetch(t, srv),
		Choices: []ImportChoice{{Do: ImportSkip}}})
	if err != nil {
		t.Fatal(err)
	}
	if n := hits.Load(); n != 0 || im.Removal != nil {
		t.Fatalf("%d fetches, result %+v: nothing should be fetched or removed", n, im.Removal)
	}
	if n := len(removalsOf(t, db)); n != 0 {
		t.Fatalf("%d records for a skipped dashboard", n)
	}
}

// With no way to fetch (none given), nothing is fetched: every outside picture is removed and recorded, said.
func TestImportOutsideWithoutFetchRemoves(t *testing.T) {
	srv, hits := pictureSite(t)
	db, p := created(t), newPictures(t)
	im, err := ImportFile(context.Background(), db, p, outsideDoc(t, srv.URL), ImportOptions{})
	if err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	if hits.Load() != 0 || im.Removal == nil || len(im.Removal.Pictures) != 3 {
		t.Fatalf("%d fetches, removal %+v", hits.Load(), im.Removal)
	}
	if n := count(t, db, `SELECT count(*) FROM notices WHERE kind = 'import-pictures-removed' AND subject = 'a file with no name'`); n != 1 {
		t.Fatalf("%d notices", n)
	}
}

// Phase 3.9 b12y: an import's "Some pictures couldn't be kept" names its file (as the old import's did), and goes when
// its list is deleted on Settings › Database › Removed pictures (as on the old copy), in the delete's own transaction;
// a second list from a file of the same name keeps it up until that list goes too.
func TestAnImportsRemovedPicturesNoticeNamesItsFileAndGoesWithItsList(t *testing.T) {
	srv, _ := pictureSite(t)
	db, p := created(t), newPictures(t)
	ctx := context.Background()
	var ids []int64
	for range 2 {
		im, err := ImportFile(ctx, db, p, outsideDoc(t, srv.URL), ImportOptions{FileName: "hops-export.json"})
		if err != nil {
			t.Fatalf("%v (%s)", err, technicalOf(err))
		}
		if im.Removal == nil || im.Removal.ID == 0 {
			t.Fatalf("no list: %+v", im.Removal)
		}
		ids = append(ids, im.Removal.ID)
	}
	words := func() []string {
		ns, err := ListNotices(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, n := range ns {
			if strings.Contains(n.Words, "couldn't be kept") {
				out = append(out, n.Words)
			}
		}
		return out
	}
	want := `Some pictures couldn't be kept when "hops-export.json" was imported (` + MomentMark +
		`). See which, and where they were used, on Settings › Database › Removed pictures`
	if got := words(); len(got) != 1 || got[0] != want {
		t.Fatalf("notices %q, want one: %q", got, want)
	}
	if err := DeleteRemoval(ctx, db, ids[0]); err != nil {
		t.Fatal(err)
	}
	if got := words(); len(got) != 1 {
		t.Fatalf("after deleting one of the file's two lists: %q, want the notice still up (the other list is there)", got)
	}
	if err := DeleteRemoval(ctx, db, ids[1]); err != nil {
		t.Fatal(err)
	}
	if got := words(); len(got) != 0 {
		t.Fatalf("after deleting both lists: %q, want no notice pointing at a list that is gone", got)
	}
}

// An import given no file name says "a file", never quotes HOPS's own stand-in name.
func TestAnImportWithNoFileNameSaysAFile(t *testing.T) {
	srv, _ := pictureSite(t)
	db, p := created(t), newPictures(t)
	if _, err := ImportFile(context.Background(), db, p, outsideDoc(t, srv.URL), ImportOptions{}); err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range ns {
		if strings.Contains(n.Words, "couldn't be kept") {
			found = true
			if !strings.Contains(n.Words, "couldn't be kept when a file was imported") || strings.Contains(n.Words, importUnnamedFile) {
				t.Errorf("words %q", n.Words)
			}
		}
	}
	if !found {
		t.Error("no notice")
	}
}

// Phase 3.9 b13b (2): a tile the import leaves out for its address brings none of its pictures: its own icon from the
// file isn't added to Settings › Icons or counted as added, and its icon at another website isn't fetched.
func TestATileLeftOutForItsAddressBringsNoPicture(t *testing.T) {
	srv, hits := pictureSite(t)
	db, p := created(t), newPictures(t)
	m := doc3(t, link("a", "0", `"url": "javascript:alert(1)", "iconUrl": "/icons/mine.png"`)+", "+
		link("b", "4", `"url": "javascript:alert(2)", "iconUrl": "`+srv.URL+`/a.png"`)+", "+link("c", "8", ""), "")
	m["assets"] = map[string]any{"/icons/mine.png": map[string]any{"contentType": "image/png",
		"data": base64.StdEncoding.EncodeToString(pngBytes("mine"))}}
	file := envelope(t, m)
	pv, err := ImportFilePreview(context.Background(), db, file, false)
	if err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	if got := pv.Dashboards[0].Outside; len(got.Icons) != 0 {
		t.Errorf("the preview would copy %v for a tile that isn't brought in", got.Icons)
	}
	im, err := ImportFile(context.Background(), db, p, file, ImportOptions{Fetch: siteFetch(t, srv), FileName: "home.json"})
	if err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	if len(im.Addresses.Tiles) != 2 {
		t.Fatalf("left out %+v, want tiles A and B", im.Addresses.Tiles)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("%d fetches for a tile that isn't brought in", n)
	}
	if len(im.Icons.Added) != 0 {
		t.Errorf("icons counted as added: %v", im.Icons.Added)
	}
	if n := count(t, db, `SELECT count(*) FROM icons WHERE picture_sha256 = ?`, fingerprint(pngBytes("mine"))); n != 0 {
		t.Errorf("the left-out tile's icon is in %d icon entries, want 0", n)
	}
	if im.Removal != nil && im.Removal.CopiedIcons != 0 {
		t.Errorf("the result says %d icons copied in", im.Removal.CopiedIcons)
	}
}

// Phase 3.9 b13b (6): "Copied … into HOPS" counts only the pictures the import really added: one whose picture was
// already in Settings › Icons is used from there, and isn't counted as copied in.
func TestImportCountsOnlyPicturesItReallyCopiedIn(t *testing.T) {
	srv, _ := pictureSite(t)
	db, p := created(t), newPictures(t)
	if err := p.WithPictures(context.Background(), db, func(_ *sql.Tx, add *Adder) error {
		_, err := add.Icon(NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("/a.png"), Name: "Mine"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	im, err := ImportFile(context.Background(), db, p, outsideDoc(t, srv.URL), ImportOptions{Fetch: siteFetch(t, srv), FileName: "home.json"})
	if err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	if im.Removal == nil || im.Removal.CopiedIcons != 0 || im.Removal.CopiedBackgrounds != 1 {
		t.Fatalf("the result's pictures %+v, want 0 icons copied in (it was here already) and 1 background", im.Removal)
	}
	if n := count(t, db, `SELECT count(*) FROM icons WHERE picture_sha256 = ?`, fingerprint(pngBytes("/a.png"))); n != 1 {
		t.Fatalf("the picture is in %d icon entries, want 1", n)
	}
}

// Phase 3.9 b13f (1, 2): a tile whose address is blank or only spaces is a tile with nothing to open, which released
// 3.x allows (configdoc's away-address rule): the import keeps it, so it keeps its pictures too. Its own icon from the
// file comes in with it (and isn't listed as a picture nothing imported uses), its icon at another website is fetched,
// and its one line says it has no address, never that its address was a value HOPS doesn't know.
func TestABlankAddressTileKeepsItsPictures(t *testing.T) {
	srv, hits := pictureSite(t)
	db, p := created(t), newPictures(t)
	m := doc3(t, link("a", "0", `"url": "   ", "iconUrl": "/icons/mine.png"`)+", "+
		link("b", "4", `"url": " ", "iconUrl": "`+srv.URL+`/a.png"`), "")
	m["assets"] = map[string]any{"/icons/mine.png": map[string]any{"contentType": "image/png",
		"data": base64.StdEncoding.EncodeToString(pngBytes("mine"))}}
	file := envelope(t, m)
	pv, err := ImportFilePreview(context.Background(), db, file, false)
	if err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	if got := pv.Dashboards[0].Outside; len(got.Icons) != 1 {
		t.Errorf("the preview would copy %v, want tile B's icon", got.Icons)
	}
	im, err := ImportFile(context.Background(), db, p, file, ImportOptions{Fetch: siteFetch(t, srv), FileName: "home.json"})
	if err != nil {
		t.Fatalf("%v (%s)", err, technicalOf(err))
	}
	if len(im.Addresses.Tiles) != 0 {
		t.Fatalf("left out %+v, want none", im.Addresses.Tiles)
	}
	if len(im.PicturesUnused) != 0 {
		t.Errorf("listed as unused: %v", im.PicturesUnused)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("%d fetches, want 1 (tile B's icon)", n)
	}
	for _, pic := range []string{"mine", "/a.png"} {
		if n := count(t, db, `SELECT count(*) FROM items i JOIN icons c ON c.id = i.icon_id WHERE c.picture_sha256 = ?`,
			fingerprint(pngBytes(pic))); n != 1 {
			t.Errorf("%d tiles use the icon %s, want 1", n, pic)
		}
	}
	noAddress := 0
	for _, c := range im.Changes {
		if c.Field != "url" {
			continue
		}
		if c.Kind == ChangeNoAddress {
			noAddress++
			continue
		}
		t.Errorf("a wrong line for a blank address: %q", c.Words())
	}
	if noAddress != 2 {
		t.Errorf("%d lines say a tile has no address, want 2", noAddress)
	}
}

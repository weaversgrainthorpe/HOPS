package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// How each picture of yours came in (owner, 2026-11-29: "it will if we tag it if it is uploaded or
// discovered"): icons and backgrounds keep added_by, empty exactly on a built-in, so built-in vs yours
// stays one fact and a moved picture keeps its tag.

// The door stores the origin it is given, for icons (all three ways) and backgrounds (upload and From
// address, the two ways a background comes in today).
func TestDoorStoresOrigin(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	for _, origin := range PictureOrigins {
		a, err := p.AddIcon(ctx, db, NewPicture{Bytes: pngBytes("icon " + origin), Name: origin, AddedBy: origin})
		if err != nil {
			t.Fatalf("%s: %v", origin, err)
		}
		if got := storedOrigin(t, "icons", a.ID, db); got != origin {
			t.Errorf("icon added by %s stored %q", origin, got)
		}
	}
	for _, origin := range []string{AddedByUpload, AddedByAddress} {
		a, err := p.AddBackground(ctx, db, NewPicture{Bytes: jpegBytes("bg " + origin), Name: origin, AddedBy: origin})
		if err != nil {
			t.Fatalf("%s: %v", origin, err)
		}
		if got := storedOrigin(t, "backgrounds", a.ID, db); got != origin {
			t.Errorf("background added by %s stored %q", origin, got)
		}
	}
}

// A picture with no origin, or one HOPS doesn't know, is never stored (it would show no tag, or a wrong
// one): the door fails before anything is written, as a failure (a caller's mistake), never as "that
// picture isn't usable".
func TestDoorRefusesNoOrigin(t *testing.T) {
	ctx := context.Background()
	for _, origin := range []string{"", "uploaded", "Discovered", " upload"} {
		db, p := created(t), newPictures(t)
		_, err := p.AddIcon(ctx, db, NewPicture{Bytes: pngBytes("x"), Name: "X", AddedBy: origin})
		var f *Failure
		if !errors.As(err, &f) {
			t.Fatalf("origin %q: err %v, want a failure", origin, err)
		}
		var r *Refused
		if errors.As(err, &r) {
			t.Fatalf("origin %q: refused as the picture's own fault: %v", origin, err)
		}
		if !strings.Contains(f.Detail(), "how the picture came in") {
			t.Errorf("origin %q: detail %q", origin, f.Detail())
		}
		_, err = p.AddBackground(ctx, db, NewPicture{Bytes: jpegBytes("x"), Name: "X", AddedBy: origin})
		if !errors.As(err, &f) {
			t.Fatalf("background, origin %q: err %v, want a failure", origin, err)
		}
		if n := count(t, db, `SELECT (SELECT count(*) FROM picture_files) + (SELECT count(*) FROM icons) + (SELECT count(*) FROM backgrounds)`); n != 0 {
			t.Fatalf("origin %q: %d rows written", origin, n)
		}
		if files := pictureFiles(t, p.Dir()); len(files) != 0 {
			t.Fatalf("origin %q: files written %v", origin, files)
		}
	}
}

// The same picture added again another way is the entry already there, with its FIRST origin: found by
// Discovery, then uploaded, it still says Discovered (as today's saveFoundPicture: "the first one saved
// wins").
func TestDoorReuseKeepsFirstOrigin(t *testing.T) {
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	b := pngBytes("plex")
	first, err := p.AddIcon(ctx, db, NewPicture{Bytes: b, Name: "Plex", AddedBy: AddedByDiscovery})
	if err != nil {
		t.Fatal(err)
	}
	again, err := p.AddIcon(ctx, db, NewPicture{Bytes: b, Name: "Plex again", AddedBy: AddedByUpload})
	if err != nil {
		t.Fatal(err)
	}
	if !again.Reused || again.ID != first.ID {
		t.Fatalf("%+v", again)
	}
	if got := storedOrigin(t, "icons", first.ID, db); got != AddedByDiscovery {
		t.Fatalf("added_by %q after a second add, want the first origin %q", got, AddedByDiscovery)
	}
}

// The database itself refuses a built-in with an origin, one of yours without one, and an origin not in
// the list.
func TestOriginCheck(t *testing.T) {
	sha := strings.Repeat("a", 64)
	for _, table := range []string{"icons", "backgrounds"} {
		builtin := map[string]string{"icons": "mdi:home", "backgrounds": "preset:sunset.jpg"}[table]
		for name, tc := range map[string]struct {
			stmt string
			want string
		}{
			"a built-in with an origin": {`INSERT INTO ` + table + ` (builtin_key, added_by, added_at) VALUES ('` + builtin + `', 'upload', 1)`,
				table + ": a built-in has no origin; yours always has one"},
			"yours with no origin": {`INSERT INTO ` + table + ` (picture_sha256, name, category_id, added_at) VALUES ('` + sha + `', 'Mine', 1, 1)`,
				table + ": a built-in has no origin; yours always has one"},
			"an origin not in the list": {`INSERT INTO ` + table + ` (picture_sha256, name, category_id, added_by, added_at) VALUES ('` + sha + `', 'Mine', 1, 'found', 1)`,
				table + ".added_by: one of " + map[string]string{"icons": "upload, address, discovery", "backgrounds": "upload, address"}[table]},
		} {
			t.Run(table+"/"+name, func(t *testing.T) {
				db := created(t)
				mustExec(t, db, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES (?, 'image/png', 1, 1)`, sha)
				mustExec(t, db, `INSERT INTO `+map[string]string{"icons": IconCategories, "backgrounds": BackgroundCategories}[table]+
					` (id, name, position) VALUES (1, 'Mine', 0)`)
				_, err := db.Exec(tc.stmt)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("err %v, want %q", err, tc.want)
				}
			})
		}
		t.Run(table+"/right ones pass", func(t *testing.T) {
			db := created(t)
			mustExec(t, db, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES (?, 'image/png', 1, 1)`, sha)
			mustExec(t, db, `INSERT INTO `+map[string]string{"icons": IconCategories, "backgrounds": BackgroundCategories}[table]+
				` (id, name, position) VALUES (1, 'Mine', 0)`)
			mustExec(t, db, `INSERT INTO `+table+` (builtin_key, added_at) VALUES ('`+builtin+`', 1)`)
			mustExec(t, db, `INSERT INTO `+table+` (picture_sha256, name, category_id, added_by, added_at) VALUES ('`+sha+`', 'Mine', 1, 'address', 1)`)
		})
	}
}

// Task 3.12 b9: a 3.2 development build tagged a picture's file name (found- = Discovered, addr- = From an address,
// anything else = Uploaded); only the import, which still reads a file such a build wrote, reads the tag.
func TestImportedPictureOrigin(t *testing.T) {
	for id, want := range map[string]string{
		"found-0123abcd": AddedByDiscovery, "addr-0123abcd": AddedByAddress, "upload-1": AddedByUpload,
		"9f8e7d6c": AddedByUpload, "": AddedByUpload, "Found-x": AddedByUpload, "my-found-x": AddedByUpload,
	} {
		if got := importedPictureOrigin(id); got != want {
			t.Errorf("importedPictureOrigin(%q) = %q, want %q", id, got, want)
		}
	}
}

// originItems is a document whose tiles and folders use pictures of every kind of old name: tagged as a 3.2
// development build tagged them (found-, addr-), as releases named them (upload-1, random hex), at another website,
// and kept inside the data.
func originItems(t *testing.T) (configdoc.Obj, func(*dirPictures)) {
	t.Helper()
	items := link("f", "0", `"iconUrl": "/icons/found-0a1b.png"`) + ", " +
		link("a", "4", `"iconUrl": "/icons/addr-2c3d.png"`) + ", " +
		link("u", "8", `"iconUrl": "/icons/upload-1.png"`) + ", " +
		link("n", "12", `"iconUrl": "/icons/9f8e7d.png?v=2"`) + ", " +
		link("o", "16", `"iconUrl": "https://pics.example.com/plex.png"`) + ", " +
		link("x", "20", `"iconUrl": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAE="`) + ", " +
		folder3("g", "0,10", `"background": {"type": "image", "value": "/backgrounds/addr-77.jpg"}`, "") + ", " +
		folder3("h", "14,10", `"background": {"type": "image", "value": "/backgrounds/1a2b3c.jpg"}`, "")
	return doc3(t, items, ""), func(p *dirPictures) {
		p.put(t, "https://pics.example.com/plex.png", pngBytes("plex from the web"))
		p.put(t, "/backgrounds/addr-77.jpg", jpegBytes("addr bg"))
		p.put(t, "/backgrounds/1a2b3c.jpg", jpegBytes("uploaded bg"))
	}
}

// wantOrigins checks each tile's icon and each folder's background is one of yours with the origin want gives.
func wantOrigins(t *testing.T, db *sql.DB, icons, backgrounds map[string]string, want map[string]string) {
	t.Helper()
	for what, refs := range map[string]map[string]string{"icons": icons, "backgrounds": backgrounds} {
		for id, ref := range refs {
			n, ok := strings.CutPrefix(ref, "yours:")
			if !ok {
				t.Fatalf("%s: %s %q, want one of yours", id, what, ref)
			}
			row, err := strconv.ParseInt(n, 10, 64)
			if err != nil {
				t.Fatalf("%s: %q: %v", id, ref, err)
			}
			if got := storedOrigin(t, what, row, db); got != want[id] {
				t.Errorf("%s: added_by %q, want %q", id, got, want[id])
			}
		}
	}
}

// Phase 2.1, the upgrade: each picture of yours a document points at comes in as an upload, the tag a development
// build put on a name included (Task 3.12 b9: no release wrote one). A picture kept inside the data (data:) is an
// upload; one at another website is what the one-time copy made of it, a picture From an address.
func TestConvertSetsOrigin(t *testing.T) {
	doc, prepare := originItems(t)
	got := mustConvert(t, doc, prepare)
	icons, backgrounds := map[string]string{}, map[string]string{}
	for _, id := range []string{"f", "a", "u", "n", "o", "x"} {
		icons[id] = itemOf(t, got, id).Icon
	}
	for _, id := range []string{"g", "h"} {
		if bg := itemOf(t, got, id).Folder.Background; bg != nil {
			backgrounds[id] = bg.Picture
		}
	}
	wantOrigins(t, got.db, icons, backgrounds, map[string]string{"f": AddedByUpload, "a": AddedByUpload,
		"u": AddedByUpload, "n": AddedByUpload, "o": AddedByAddress, "x": AddedByUpload, "g": AddedByUpload, "h": AddedByUpload})
}

// Task 3.12 b9, the import: a file a 3.2 development build exported names its pictures with that build's tags, and
// each comes in with the origin its tag says; the rest as the upgrade gives them.
func TestImportConvertSetsOriginFromTheTag(t *testing.T) {
	doc, prepare := originItems(t)
	pics := &dirPictures{dir: t.TempDir()}
	for _, ref := range oldPictureRefs(doc) { // every picture of yours it names, each different (as convertInto)
		pics.put(t, ref, pngBytes(ref))
	}
	prepare(pics)
	db := created(t)
	door := NewPictures(filepath.Join(t.TempDir(), "pictures"))
	var conv *Converted
	if err := door.WithPictures(context.Background(), db, func(_ *sql.Tx, add *Adder) error {
		var err error
		conv, err = convertForImport(doc, add, pics)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	icons, backgrounds := map[string]string{}, map[string]string{}
	for _, d := range conv.Dashboards {
		d.Walk(func(_ *Tab, _ []*Item, it *Item) {
			switch {
			case it.Folder != nil && it.Folder.Background != nil:
				backgrounds[it.ID] = it.Folder.Background.Picture
			case it.Folder == nil && it.Icon != "":
				icons[it.ID] = it.Icon
			}
		})
	}
	if len(icons) != 6 || len(backgrounds) != 2 {
		t.Fatalf("icons %v, backgrounds %v: want 6 and 2", icons, backgrounds)
	}
	wantOrigins(t, db, icons, backgrounds, map[string]string{"f": AddedByDiscovery, "a": AddedByAddress,
		"u": AddedByUpload, "n": AddedByUpload, "o": AddedByAddress, "x": AddedByUpload, "g": AddedByAddress, "h": AddedByUpload})
}

// Phase 2.2: an icon of yours from the old tables is handed on as an upload, whatever its old id (Task 3.12 b9: no
// release tagged one otherwise).
func TestOldTablesSetOrigin(t *testing.T) {
	db := oldDB(t, "v2.2.1", adminRow,
		`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('found-0a1b', 'Found', '', 'media', '/icons/found-0a1b.png', 0)`,
		`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('addr-2c3d', 'Addressed', '', 'media', '/icons/addr-2c3d.png', 0)`,
		`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('upload-1', 'Uploaded', '', 'media', '/icons/upload-1.png', 0)`,
		`INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES ('9f8e7d', 'Plain', '', 'media', '/icons/9f8e7d.png', 0)`)
	out := mustUpgradeOld(t, db, OldHOPS2)
	want := map[string]string{"Found": AddedByUpload, "Addressed": AddedByUpload, "Uploaded": AddedByUpload, "Plain": AddedByUpload}
	if len(out.YourIconPictures) != len(want) {
		t.Fatalf("%+v", out.YourIconPictures)
	}
	for _, p := range out.YourIconPictures {
		if p.AddedBy != want[p.Name] {
			t.Errorf("%s: AddedBy %q, want %q", p.Name, p.AddedBy, want[p.Name])
		}
	}
}

// storedOrigin is the stored origin of entry id in table ("-" when empty).
func storedOrigin(t *testing.T, table string, id int64, db *sql.DB) string {
	t.Helper()
	var s sql.NullString
	if err := db.QueryRow(`SELECT added_by FROM `+table+` WHERE id = ?`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	if !s.Valid {
		return "-"
	}
	return s.String
}

// Discovery never brings in a background (only a page's own icon), so a background found by Discovery
// would be a tag that lies: the database refuses it, and the door fails before writing anything.
func TestBackgroundRefusesDiscovery(t *testing.T) {
	ctx := context.Background()
	if slices.Contains(BackgroundOrigins, AddedByDiscovery) {
		t.Fatalf("BackgroundOrigins = %v, want no discovery", BackgroundOrigins)
	}
	db, p := created(t), newPictures(t)
	sha := strings.Repeat("b", 64)
	mustExec(t, db, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES (?, 'image/png', 1, 1)`, sha)
	mustExec(t, db, `INSERT INTO `+BackgroundCategories+` (id, name, position) VALUES (1, 'Mine', 0)`)
	_, err := db.Exec(`INSERT INTO backgrounds (picture_sha256, name, category_id, added_by, added_at) VALUES (?, 'Mine', 1, 'discovery', 1)`, sha)
	if err == nil || !strings.Contains(err.Error(), "backgrounds.added_by: one of upload, address") {
		t.Fatalf("the database took a background found by Discovery: %v", err)
	}
	mustExec(t, db, `DELETE FROM picture_files`)
	_, err = p.AddBackground(ctx, db, NewPicture{Bytes: jpegBytes("found bg"), Name: "Found", AddedBy: AddedByDiscovery})
	var f *Failure
	if !errors.As(err, &f) || !strings.Contains(f.Detail(), "how the picture came in") {
		t.Fatalf("door: err %v, want a failure about how the picture came in", err)
	}
	if n := count(t, db, `SELECT (SELECT count(*) FROM picture_files) + (SELECT count(*) FROM backgrounds)`); n != 0 {
		t.Fatalf("%d rows written", n)
	}
	if files := pictureFiles(t, p.Dir()); len(files) != 0 {
		t.Fatalf("files written %v", files)
	}
}

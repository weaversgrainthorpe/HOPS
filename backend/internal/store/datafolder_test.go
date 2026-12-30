package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Phase 2.3: the data folder → the new model. Every fixture is made here, in the test's own temporary
// folder: no real data, nothing from any machine, no network (the fetch is the test's).

// oldFolder is an old data folder being made by a test.
type oldFolder struct {
	t   *testing.T
	dir string
}

func newOldFolder(t *testing.T) *oldFolder {
	t.Helper()
	return &oldFolder{t: t, dir: filepath.Join(t.TempDir(), "data")}
}

func (o *oldFolder) put(rel string, b []byte) {
	o.t.Helper()
	p := filepath.Join(o.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		o.t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		o.t.Fatal(err)
	}
}

func (o *oldFolder) putJSON(rel string, v any) {
	o.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		o.t.Fatal(err)
	}
	o.put(rel, b)
}

func (o *oldFolder) read() *DataFolder {
	o.t.Helper()
	if err := os.MkdirAll(o.dir, 0o755); err != nil {
		o.t.Fatal(err)
	}
	df, err := ReadDataFolder(o.dir)
	if err != nil {
		o.t.Fatalf("ReadDataFolder: %v", err)
	}
	return df
}

// folderRun is one conversion of a data folder (and, when given, a dashboards document) into a new database,
// in ONE transaction, as phase 2.4 will run it.
type folderRun struct {
	db      *sql.DB
	pics    *Pictures
	res     *FolderConverted
	conv    *Converted
	plan    []PlannedCopy
	changes []Change // the data folder's and the document's together
}

func convertFolder(t *testing.T, df *DataFolder, old *OldConverted, outside *OutsideCopies, doc configdoc.Obj, prepare func(db *sql.DB)) (*folderRun, error) {
	t.Helper()
	return convertFolderIn(t, created(t), df, old, outside, doc, prepare)
}

// convertFolderIn is convertFolder into db, which already holds the new schema (and, say, phase 2.2's rows).
func convertFolderIn(t *testing.T, db *sql.DB, df *DataFolder, old *OldConverted, outside *OutsideCopies, doc configdoc.Obj, prepare func(db *sql.DB)) (*folderRun, error) {
	t.Helper()
	if prepare != nil {
		prepare(db)
	}
	run := &folderRun{db: db, pics: NewPictures(filepath.Join(df.dir, "pictures"))}
	ctx := context.Background()
	// The upgrade reads each backup before its transaction (upgrade_backups.go).
	if err := prepareBackups(ctx, df.dir, df, oldNow); err != nil {
		return run, err
	}
	err := run.pics.WithPictures(ctx, db, func(tx *sql.Tx, add *Adder) (err error) {
		if run.res, err = df.Write(ctx, tx, add, old, outside); err != nil {
			return err
		}
		var docChanges []Change
		if doc != nil {
			if run.conv, _, err = ConvertAndSave(ctx, tx, add, doc, run.res.Pictures()); err != nil {
				return err
			}
			docChanges = run.conv.Changes
		}
		run.plan, err = run.res.Finish("upgrade", docChanges, oldNow)
		run.changes = append(append([]Change(nil), run.res.Changes...), docChanges...)
		return err
	})
	if err != nil {
		return run, err
	}
	var broken int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&broken); err != nil || broken != 0 {
		t.Fatalf("%d broken keys (%v)", broken, err)
	}
	for _, c := range run.changes {
		if w := c.Words(); w == "" || strings.Contains(w, "changed ("+c.Kind) {
			t.Errorf("no words for %+v: %q", c, w)
		}
	}
	// FindOutside's cross-check: an outside picture the conversion needed that the one try wasn't given.
	if outside != nil {
		rows, err := db.Query(`SELECT kind, address FROM removed_pictures WHERE reason = 'other'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var kind, addr string
			if err := rows.Scan(&kind, &addr); err != nil {
				t.Fatal(err)
			}
			if outside.why(kind+"s", addr).Detail == "HOPS didn't try to copy it" {
				t.Errorf("an outside picture needed that FindOutside didn't find: %s", addr)
			}
		}
	}
	return run, nil
}

func mustConvertFolder(t *testing.T, df *DataFolder, old *OldConverted, outside *OutsideCopies, doc configdoc.Obj, prepare func(db *sql.DB)) *folderRun {
	t.Helper()
	run, err := convertFolder(t, df, old, outside, doc, prepare)
	var r *ConvertRefusal
	if errors.As(err, &r) {
		t.Fatalf("convert: %v: %s", err, r.Detail())
	}
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	return run
}

func (r *folderRun) of(kind string) []Change {
	var out []Change
	for _, c := range r.changes {
		if c.Kind == kind {
			out = append(out, c)
		}
	}
	return out
}

func (r *folderRun) words(kind string) string {
	var w []string
	for _, c := range r.of(kind) {
		w = append(w, c.Words())
	}
	return strings.Join(w, " | ")
}

// details is every Details of the kind's lines, joined (what names a file or a backup, never the words; R29).
func (r *folderRun) details(kind string) string {
	var d []string
	for _, c := range r.of(kind) {
		d = append(d, c.Detail())
	}
	return strings.Join(d, " | ")
}

func mustRead(t *testing.T, dir, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// docJSON is a 3.2-form dashboards document from its text.
func docJSON(t *testing.T, src string) configdoc.Obj {
	t.Helper()
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatalf("%v in %s", err, src)
	}
	return doc
}

// bgDoc is a document whose dashboard's background is the picture dash and whose tab's is the picture tab.
func bgDoc(t *testing.T, dash, tab string, items string) configdoc.Obj {
	return docJSON(t, `{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [{"id": "d", "name": "Home", "path": "/home",
		"background": {"type": "image", "value": "`+dash+`"}, "tabs": [{"id": "t", "name": "Main",
		"background": {"type": "image", "value": "`+tab+`"}, "root": {"columns": 48, "children": [`+items+`]}}]}]}`)
}

func backgroundOf(t *testing.T, db *sql.DB, where string) (id int64, name string) {
	t.Helper()
	if err := db.QueryRow(`SELECT b.id, b.name FROM background_choices c JOIN backgrounds b ON b.id = c.picture_id WHERE `+where).Scan(&id, &name); err != nil {
		t.Fatalf("background of %s: %v", where, err)
	}
	return id, name
}

// Two byte-identical pictures are one entry, the first (the oldest in use) keeping its name, both uses
// pointed at it, and the merge listed; the same name with other bytes is another picture, never merged. The
// dashboards' uses of a picture brought in from the list aren't listed as "the same picture" again.
func TestDataFolderIdenticalPicturesMerge(t *testing.T) {
	o := newOldFolder(t)
	same := jpegBytes("sunset")
	o.put("backgrounds/a.jpg", same)
	o.put("backgrounds/b.jpg", same)
	o.put("backgrounds/c.jpg", jpegBytes("another sunset"))
	o.putJSON("backgrounds.json", map[string]any{"categories": []any{}, "images": []any{
		map[string]any{"id": "a", "name": "Sunset", "url": "/backgrounds/a.jpg", "category": "uploaded", "source": "uploaded"},
		map[string]any{"id": "b", "name": "Sunset copy", "url": "/backgrounds/b.jpg", "category": "uploaded", "source": "uploaded"},
		map[string]any{"id": "c", "name": "Sunset", "url": "/backgrounds/c.jpg", "category": "uploaded", "source": "uploaded"},
		map[string]any{"id": "a2", "name": "Sunset again", "url": "/backgrounds/a.jpg", "category": "uploaded", "source": "uploaded"},
	}})
	o.put("icons/t.png", pngBytes("tile"))
	run := mustConvertFolder(t, o.read(), nil, nil, bgDoc(t, "/backgrounds/a.jpg", "/backgrounds/b.jpg?v=2",
		link("x", "0", `"iconUrl": "/icons/t.png?v=3#top"`)), nil)
	// A picture written with a ?… or #… ending is the file a browser fetched.
	if n := count(t, run.db, `SELECT count(*) FROM icons WHERE picture_sha256 = ?`, fingerprint(pngBytes("tile"))); n != 1 {
		t.Fatalf("%d", n)
	}

	if n := count(t, run.db, `SELECT count(*) FROM backgrounds WHERE picture_sha256 IS NOT NULL`); n != 2 {
		t.Fatalf("%d backgrounds of yours, want 2 (a and b are one; c is another picture)", n)
	}
	if n := count(t, run.db, `SELECT count(*) FROM backgrounds WHERE name = 'Sunset'`); n != 2 {
		t.Fatalf("%d entries named Sunset, want 2: the same name with other bytes is never merged", n)
	}
	d, dn := backgroundOf(t, run.db, `c.dashboard_id = 'd'`)
	tb, _ := backgroundOf(t, run.db, `c.tab_id = 't'`)
	if d != tb || dn != "Sunset" {
		t.Fatalf("dashboard → %d %q, tab → %d: both uses must point at the one kept entry", d, dn, tb)
	}
	if w := run.words(ChangeListPictureMerged); !strings.Contains(w, `Backgrounds: your backgrounds "Sunset copy" and "Sunset" were exactly the same picture, so they are now one, "Sunset"`) ||
		!strings.Contains(w, `Backgrounds: your backgrounds "Sunset again" and "Sunset" were exactly the same picture`) {
		t.Fatalf("merge not listed: %q", w)
	}
	if got := run.of(ChangePictureMerged); len(got) != 0 {
		t.Fatalf("a dashboard's use of its own entry listed as a merge: %+v", got)
	}
	if got := run.of(ChangeFileNotKept); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	// The copy plan: every old file with the picture it now is and its fingerprint (2.4 checks each).
	want := map[string]string{"backgrounds/a.jpg": fingerprint(same), "backgrounds/b.jpg": fingerprint(same),
		"backgrounds/c.jpg": fingerprint(jpegBytes("another sunset")), "icons/t.png": fingerprint(pngBytes("tile"))}
	if len(run.plan) != 4 {
		t.Fatalf("plan %+v", run.plan)
	}
	for _, p := range run.plan {
		if want[p.From] != p.SHA256 || p.To != "pictures/"+p.SHA256+"."+mediaExt[p.MediaType] || p.MediaType != pictureKind(mustRead(t, o.dir, p.From)) {
			t.Errorf("plan entry %+v", p)
		}
		if _, err := os.Stat(filepath.Join(o.dir, filepath.FromSlash(p.To))); err != nil {
			t.Errorf("%s: %v", p.To, err)
		}
	}
	// Nothing moved or deleted: the old files are all still there.
	for f := range want {
		if _, err := os.Stat(filepath.Join(o.dir, filepath.FromSlash(f))); err != nil {
			t.Errorf("old file gone: %v", err)
		}
	}
}

// A file the backgrounds list (or an icon of yours) names but that isn't on disk: listed by name and where it
// was used, never a row pointing at nothing; a row that used it shows HOPS's plain icon, listed.
func TestDataFolderListedFileMissing(t *testing.T) {
	o := newOldFolder(t)
	o.putJSON("backgrounds.json", map[string]any{"images": []any{
		map[string]any{"id": "gone", "name": "Gone", "url": "/backgrounds/gone.jpg", "category": "uploaded"},
	}})
	old := &OldConverted{
		YourIconPictures: []OldIconPicture{{Name: "Lost", Address: "/icons/lost.png"}},
	}
	prepare := func(db *sql.DB) {
		mustExec(t, db, `INSERT INTO icon_categories (id, name, position) VALUES (7, 'Mine', 0)`)
	}
	old.PictureUses = []OldPictureUse{{Table: IconCategories, RowID: 7, Address: "/icons/lost.png"}}
	run := mustConvertFolder(t, o.read(), old, nil, bgDoc(t, "/backgrounds/gone.jpg", "", ""), prepare)

	if n := count(t, run.db, `SELECT count(*) FROM backgrounds`) + count(t, run.db, `SELECT count(*) FROM icons`); n != 0 {
		t.Fatalf("%d rows for pictures that aren't there", n)
	}
	if w := run.words(ChangeListPictureMissing); w != `Icons: your icon "Lost" had lost its picture, so it was removed, and tiles that used it `+
		`now show HOPS's plain icon and anything else that did has no icon. To add it again: Settings › Icons, click Upload icons | Backgrounds: your background "Gone" `+
		`had lost its picture, so it was removed, and anything that used it now shows what's behind it. `+
		`To add it again: Settings › Backgrounds, click Upload backgrounds` {
		t.Fatalf("%q", w)
	}
	if w := run.words(ChangePictureUseLost); !strings.Contains(w, `Icons: your icon category "Mine" used a picture HOPS couldn't keep, so it now has no icon. To choose another:`) ||
		strings.Contains(w, "lost.png") {
		t.Fatalf("%q", w)
	}
	wantRows(t, run.db, `SELECT kind || ' ' || address || ' ' || reason FROM removed_pictures ORDER BY kind`,
		"background /backgrounds/gone.jpg missing", "icon /icons/lost.png missing")
	wantRows(t, run.db, `SELECT u.dashboard || ' | ' || u.place FROM removed_picture_uses u JOIN removed_pictures p
  ON p.removal_id = u.removal_id AND p.position = u.position ORDER BY p.kind, u.use_no`,
		` | Your backgrounds › "Gone"`, `Home | the dashboard › background`,
		` | Your icons › "Lost"`, ` | the icon category "Mine"`)
	wantRows(t, run.db, `SELECT kind || ' ' || subject FROM notices`, "pictures-removed upgrade")
}

// A folder or file that can't be read, and a list or index that isn't what HOPS wrote, is a failure naming
// it; a folder that isn't there is not.
func TestDataFolderUnreadable(t *testing.T) {
	fails := func(t *testing.T, o *oldFolder, names string) {
		t.Helper()
		_, err := ReadDataFolder(o.dir)
		var f *Failure
		if !errors.As(err, &f) || f.What != dataFolderUnreadable || !strings.Contains(f.Technical, names) {
			t.Fatalf("got %v, want a failure naming %s", err, names)
		}
	}
	t.Run("no data folder", func(t *testing.T) {
		fails(t, newOldFolder(t), "the data folder")
	})
	t.Run("empty folders are nothing, not a failure", func(t *testing.T) {
		o := newOldFolder(t)
		for _, d := range []string{"icons", "backgrounds", "attic/icons", "backups"} {
			if err := os.MkdirAll(filepath.Join(o.dir, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
		if len(run.changes) != 0 || len(run.plan) != 0 {
			t.Fatalf("%+v %+v", run.changes, run.plan)
		}
	})
	if os.Geteuid() == 0 {
		t.Log("running as root: permissions can't be tested")
		return
	}
	t.Run("a folder that can't be read is not an empty one", func(t *testing.T) {
		o := newOldFolder(t)
		o.put("icons/a.png", pngBytes("a"))
		locked := filepath.Join(o.dir, "icons")
		if err := os.Chmod(locked, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
		fails(t, o, "the folder icons")
	})
	t.Run("a file that can't be read", func(t *testing.T) {
		o := newOldFolder(t)
		o.put("backgrounds/a.jpg", jpegBytes("a"))
		locked := filepath.Join(o.dir, "backgrounds", "a.jpg")
		if err := os.Chmod(locked, 0o000); err != nil {
			t.Fatal(err)
		}
		fails(t, o, "backgrounds/a.jpg")
	})
	t.Run("backup notices that can't be read still fail", func(t *testing.T) {
		o := newOldFolder(t)
		o.put("backups/.notices.json", []byte(`{}`))
		if err := os.Chmod(filepath.Join(o.dir, "backups", ".notices.json"), 0o000); err != nil {
			t.Fatal(err)
		}
		fails(t, o, "backups/.notices.json")
	})
	t.Run("a list that can't be read", func(t *testing.T) {
		o := newOldFolder(t)
		o.put("backgrounds.json", []byte(`{}`))
		locked := filepath.Join(o.dir, "backgrounds.json")
		if err := os.Chmod(locked, 0o000); err != nil {
			t.Fatal(err)
		}
		fails(t, o, "backgrounds.json")
	})
}

// A file that changed after it was read is refused, naming it: a picture is never stored under another's
// fingerprint.
func TestDataFolderFileChangedAfterReading(t *testing.T) {
	o := newOldFolder(t)
	o.put("backgrounds/a.jpg", jpegBytes("a"))
	df := o.read()
	o.put("backgrounds/a.jpg", jpegBytes("not a any more"))
	_, err := convertFolder(t, df, nil, nil, nil, nil)
	var f *Failure
	if !errors.As(err, &f) || !strings.Contains(f.Technical, "backgrounds/a.jpg") || !strings.Contains(f.Technical, "changed") {
		t.Fatalf("%v", err)
	}
}

// The built-in background category every release named "Uploaded" (3.2 names it "Uploads") converts to no stored
// name, so it shows HOPS's own name, Uploads: the old start-up rename of backgrounds.json, and its "couldn't rename"
// notice, have nothing to do on the new tables (phase 3.6c). A name the admin had chosen is kept, as any change.
func TestDataFolderUploadedCategoryIsUploadsWithNoRename(t *testing.T) {
	o := newOldFolder(t)
	o.putJSON("backgrounds.json", map[string]any{
		"categories": []any{map[string]any{"id": "uploaded", "name": "Uploaded", "icon": "mdi:folder-image"}},
		"images":     []any{},
	})
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	if n := count(t, run.db, `SELECT count(*) FROM background_categories WHERE builtin_key = 'uploaded' AND name IS NOT NULL`); n != 0 {
		t.Fatal("the old name \"Uploaded\" was stored, so the category wouldn't show as Uploads")
	}
	if b, ok := BuiltInCategory(BackgroundCategories, "uploaded"); !ok || b.Name != "Uploads" {
		t.Fatalf("the built-in shows as %q", b.Name)
	}
}

// Task 9.06 (A01-6): a built-in category whose icon alone was changed is never said to have been named by you: the name
// is the one every release gave it.
func TestABuiltInCategoryWithOnlyItsIconChangedIsntSaidAsNamedByYou(t *testing.T) {
	o := newOldFolder(t)
	o.putJSON("backgrounds.json", map[string]any{"categories": []any{map[string]any{"id": "uploaded", "name": "Uploaded", "icon": "mdi:beach"}}})
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	wantShownAsHOPSHasIt(t, run.db, BackgroundCategories, "uploaded")
	if w := run.words(ChangeBuiltInKept); !strings.Contains(w, `category "Uploads" was one you had changed. HOPS 3.2.0 shows`) {
		t.Fatalf("%q", w)
	}
}

// wantShownAsHOPSHasIt: list's built-in category key, which the data had changed, is shown with HOPS's own name and icon.
func wantShownAsHOPSHasIt(t *testing.T, db *sql.DB, list, key string) {
	t.Helper()
	table := "icons"
	if list == BackgroundCategories {
		table = "backgrounds"
	}
	cats, err := newPictures(t).ListCategories(context.Background(), db, table)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := BuiltInCategory(list, key)
	for _, c := range cats {
		if c.Ref == key {
			if c.Name != b.Name || c.Icon.Ref != b.Icon {
				t.Errorf("%s %s is shown as %q with the icon %+v, want HOPS's own %+v", list, key, c.Name, c.Icon, b)
			}
			return
		}
	}
	t.Errorf("%s %s isn't shown", list, key)
}

// The released backgrounds list: your categories and built-in ones you changed; the files in the backgrounds
// folder a release showed though the list didn't name them keep the names it showed; a file nothing used is
// listed as not kept.
func TestDataFolderBackgroundsListAndFound(t *testing.T) {
	o := newOldFolder(t)
	o.put("backgrounds/listed.png", pngBytes("listed"))
	o.put("backgrounds/zz1.jpg", jpegBytes("found 1"))
	o.put("backgrounds/zz2.webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 found2"))
	o.put("backgrounds/notes.txt", []byte("hello"))
	o.put("icons/unused.png", pngBytes("nothing uses me"))
	o.put("icons/3fa9c0e1d2b34a5f8e7d6c5b4a392817.png", pngBytes("an upload 3.1 named by its random code"))
	o.putJSON("backgrounds.json", map[string]any{
		"categories": []any{
			map[string]any{"id": "smarthome", "name": "Smart Home", "icon": "mdi:home-automation"}, // as 2.x seeded it
			map[string]any{"id": "space", "name": "Stars", "icon": "mdi:space-station"},            // changed
			map[string]any{"id": "c1", "name": "Holidays", "icon": "mdi:beach"},
		},
		"images": []any{map[string]any{"id": "l", "name": "Listed", "url": "/backgrounds/listed.png", "category": "c1"},
			map[string]any{"id": "x", "name": "Lost category", "url": "/backgrounds/zz1.jpg", "category": "gone"}},
	})
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	wantRows(t, run.db, `SELECT b.name || ' / ' || coalesce(c.name, c.builtin_key) || ' / ' || b.added_by FROM backgrounds b
  JOIN background_categories c ON c.id = b.category_id ORDER BY b.id`,
		"Listed / Holidays / upload", "Lost category / uploaded / upload", "Uploaded Image 1 / uploaded / upload")
	wantRows(t, run.db, `SELECT coalesce(builtin_key, '-') || ' ' || coalesce(name, '-') FROM background_categories ORDER BY id`,
		"space Stars", "- Holidays", "uploaded -")
	wantShownAsHOPSHasIt(t, run.db, BackgroundCategories, "space")
	if w := run.words(ChangeBuiltInKept); !strings.Contains(w, `Backgrounds: HOPS's built-in background category "Space" was one you had changed (you named it "Stars"). HOPS 3.2.0 shows every built-in category with its own name and icon, so this one is "Space" again. Everything in it stays in it. Nothing to do`) {
		t.Fatalf("%q", w)
	}
	if w := run.words(ChangeEntryFixed); !strings.Contains(w, `Backgrounds: your background "Lost category" was in a category that isn't there any more, so it is now in Uploads. To move it:`) {
		t.Fatalf("%q", w)
	}
	w := run.words(ChangeFileNotKept)
	if d := run.details(ChangeFileNotKept); !strings.Contains(w, "HOPS's data folder: a file that isn't a picture in HOPS's old backgrounds folder wasn't kept") ||
		strings.Contains(w, "icons folder") || !strings.Contains(d, "notes.txt") || strings.Contains(d, "unused.png") ||
		strings.Contains(w, "notes.txt") {
		t.Fatalf("%q", w)
	}
	// icons/unused.png, which no list named and nothing used, is one of yours the release kept with no icons-list entry:
	// it is in Uploads under its file's name, with no line (controller ruling 2026-12-15: orphan icon files go to
	// Uploads at the upgrade, as 3.1 itself added them at its next start). One whose file's name is the random code 3.0
	// and 3.1 gave every upload is named as 3.1 named an upload with no name, "Uploaded icon", never by the code (W7).
	wantRows(t, run.db, `SELECT i.name || ' / ' || c.builtin_key || ' / ' || i.added_by FROM icons i JOIN icon_categories c ON c.id = i.category_id
  WHERE i.builtin_key IS NULL ORDER BY i.name`, "Uploaded icon / uploads / upload", "unused / uploads / upload")
}

// Each backup becomes a row, pinned as its release kept it, with the pictures it needs: the versions its
// record names (in use, come with it, or in the attic); one with no readable record keeps every older version;
// a version that is nowhere is listed; an empty backup file isn't a backup.
func TestDataFolderBackups(t *testing.T) {
	o := newOldFolder(t)
	live, oldVer, staged, spare := pngBytes("live"), pngBytes("old version"), pngBytes("came with it"), pngBytes("spare")
	o.put("icons/a.png", live)
	o.put("attic/icons/"+fingerprint(oldVer), oldVer)
	o.put("attic/icons/"+fingerprint(spare), spare)
	o.putJSON("attic/index.json", map[string]any{"version": 1, "names": map[string]any{
		"icons/a.png": []string{fingerprint(oldVer), fingerprint(live)}, "icons/gone.png": []string{fingerprint(pngBytes("gone"))}}})
	const (
		startup  = "hops-backup-2026-01-02_03-04-05_startup.db"
		mine     = "hops-backup-2026-01-03_03-04-05_before-holiday.db"
		upgrade  = "hops-backup-2026-01-04_03-04-05_pre-v3-migration.db"
		uploaded = "hops-backup-2026-01-05_03-04-05_uploaded.db"
		empty    = "hops-backup-2026-01-06_03-04-05_startup.db"
		odd      = "hops-backup-sometime.db"
	)
	for _, b := range []string{startup, mine, upgrade, uploaded, odd} {
		o.put("backups/"+b, []byte("SQLite format 3\x00"+b))
	}
	o.put("backups/"+empty, nil)
	o.putJSON("backups/"+startup+".images.json", map[string]any{"version": 1, "images": map[string]string{
		"icons/a.png": fingerprint(oldVer), "icons/gone.png": fingerprint(pngBytes("gone"))}})
	o.putJSON("backups/"+mine+".images.json", map[string]any{"version": 1, "images": map[string]string{"icons/a.png": fingerprint(live)}})
	o.putJSON("backups/"+uploaded+".images.json", map[string]any{"version": 1, "images": map[string]string{"icons/u.png": fingerprint(staged)}})
	o.put("backups/.images/"+uploaded+"/icons/u.png", staged)
	o.put("backups/"+upgrade+".images.json", []byte(`{"version": 1, "images": `)) // damaged: as a release would call it
	old := &OldConverted{YourIconPictures: []OldIconPicture{{Name: "A", Address: "/icons/a.png"}}}
	run := mustConvertFolder(t, o.read(), old, nil, nil, nil)

	wantRows(t, run.db, `SELECT file_name || ' ' || reason || ' ' || pinned || ' ' || (added_at IS NOT NULL) FROM backups ORDER BY file_name`,
		startup+" startup 0 0", mine+" by-you 1 0", upgrade+" before-upgrade 1 0", uploaded+" added 1 1", odd+" by-you 1 0")
	needs := func(file string) []string {
		rows, err := run.db.Query(`SELECT p.picture_sha256 FROM backup_set_pictures p JOIN backups b ON b.picture_set_id = p.set_id WHERE b.file_name = ? ORDER BY 1`, file)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	sorted := func(s ...string) []string { sort.Strings(s); return s }
	same := func(got, want []string, what string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s needs %v, want %v", what, got, want)
		}
	}
	same(needs(startup), []string{fingerprint(oldVer)}, "startup")
	same(needs(mine), []string{fingerprint(live)}, "mine")
	same(needs(uploaded), []string{fingerprint(staged)}, "uploaded")
	every := sorted(fingerprint(live), fingerprint(oldVer), fingerprint(spare), fingerprint(staged))
	same(needs(upgrade), every, "the backup whose record can't be read")
	same(needs(odd), every, "the backup with no record")
	// Backups needing the same pictures share one set (Task 5.A7b): the two that keep every picture record them once.
	setOf := func(file string) int {
		return count(t, run.db, `SELECT picture_set_id FROM backups WHERE file_name = ?`, file)
	}
	if setOf(upgrade) != setOf(odd) || setOf(startup) == setOf(mine) || setOf(mine) == setOf(uploaded) {
		t.Errorf("the sets: startup %d, mine %d, uploaded %d, upgrade %d, odd %d; want upgrade's and odd's shared, the rest their own",
			setOf(startup), setOf(mine), setOf(uploaded), setOf(upgrade), setOf(odd))
	}
	if n := count(t, run.db, `SELECT count(*) FROM backup_picture_sets`); n != 4 {
		t.Errorf("%d picture sets, want 4 (one for each different list of pictures)", n)
	}
	if n := count(t, run.db, `SELECT count(*) FROM backup_set_pictures`); n != 1+1+1+4 {
		t.Errorf("%d rows of the sets' pictures, want 7 (the shared list of 4 once)", n)
	}
	if w := run.words(ChangeBackupPictureGone); !strings.Contains(w, `Backups: your backup from {backup made} uses the picture "gone.png", which HOPS couldn't find. If you restore it, what used that picture goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says where. Nothing to do now`) ||
		!strings.Contains(run.details(ChangeBackupPictureGone), startup) || !strings.Contains(run.details(ChangeBackupPictureGone), "gone.png") {
		t.Fatalf("%q", w)
	}
	w := run.words(ChangeBackupPicturesUnknown)
	if d := run.details(ChangeBackupPicturesUnknown); !strings.Contains(w, "HOPS's record of which pictures your backup from {backup made} uses was damaged") ||
		!strings.Contains(w, "HOPS has no record of which pictures your backup from {backup made} uses") ||
		!strings.Contains(d, upgrade) || !strings.Contains(d, odd) || strings.Contains(w, upgrade) {
		t.Fatalf("%q", w)
	}
	if d := run.details(ChangeBackupNotRecorded); !strings.Contains(d, empty) {
		t.Fatalf("%q", d)
	}
	if d := run.details(ChangeBackupTime); !strings.Contains(d, odd) {
		t.Fatalf("%q", w)
	}
	if w := run.words(ChangeOldVersionMissing); !strings.Contains(w, `"gone.png"`) {
		t.Fatalf("%q", w)
	}
	// Every picture a backup needs has its file, and only a list entry has an entry.
	if n := count(t, run.db, `SELECT count(*) FROM picture_files`); n != 4 {
		t.Fatalf("%d picture rows, want 4 (live, the old version, the one that came with a backup, the spare)", n)
	}
	if n := count(t, run.db, `SELECT count(*) FROM icons`); n != 1 {
		t.Fatalf("%d icons, want 1", n)
	}
}

// With every backup's record readable, an attic version no backup needs isn't kept, and that is said.
func TestDataFolderOldVersionsNoBackupNeeds(t *testing.T) {
	o := newOldFolder(t)
	spare := pngBytes("spare")
	o.put("attic/backgrounds/"+fingerprint(spare), spare)
	o.put("attic/icons/"+strings.Repeat("0", 64), pngBytes("not what its name says"))
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	if w := run.words(ChangeOldVersionsDropped); !strings.Contains(w, "1 older version of pictures you had deleted wasn't kept, because no backup needed it") {
		t.Fatalf("%q", w)
	}
	if len(run.of(ChangeOldVersionUnusable)) != 1 || count(t, run.db, `SELECT count(*) FROM picture_files`) != 0 {
		t.Fatalf("%+v", run.changes)
	}
}

// The backup notices still showing are carried as notices; the two whose subject is gone are listed.
func TestDataFolderBackupNotices(t *testing.T) {
	o := newOldFolder(t)
	o.putJSON("backups/.notices.json", map[string]any{
		"index": map[string]any{"kind": "attic-index-rebuilt", "at": "2026-01-02T03:04:05Z",
			"reason": "The list in /srv/hops/attic/index.json was rebuilt; use Clean up unknown images on Settings › Backups"},
		"restore":   map[string]any{"kind": "restore-failed", "at": "2026-01-02T03:04:05+01:00", "reason": "the file was damaged"},
		"recovered": map[string]any{"kind": "restore-recovered", "at": "2026-01-02T03:04:05Z", "reason": "An interrupted restore was undone: …"},
		"ceiling":   map[string]any{"kind": "ceiling-deleted", "at": "2026-01-02T03:04:05Z", "reason": "2 backups were deleted"},
	})
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	// Review S3: an older HOPS's restore that failed is kept by a cause of its own (worded as an older HOPS's, never
	// as one this HOPS doesn't recognise), at the moment it happened (never the upgrade's), with no backup moment (not
	// known); an interrupted restore keeps its own moment too.
	// Their reasons are logged once the upgrade commits (LogNoticeDetail, upgrade.go), never stored (review R24-7).
	wantRows(t, run.db, `SELECT kind || ' ' || coalesce(subject, '-') || ' ' || raised_at || ' ' || coalesce(about_at, '-') || ' ' || coalesce(detail, '-')
FROM notices ORDER BY kind`,
		"restore-failed older-hops 1767319445000 - -", "restore-recovered undone 1767323045000 - -")
	shown, err := ListNotices(context.Background(), run.db)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range shown {
		if n.Kind == "restore-failed" && (strings.Contains(n.Words, "doesn't recognise") ||
			!strings.Contains(n.Words, "the HOPS you had before this upgrade couldn't apply it. HOPS is still running on the data it had before")) {
			t.Errorf("an older HOPS's restore that failed: %q", n.Words)
		}
	}
	got := run.of(ChangeOldNoticeEnded)
	if len(got) != 2 || !strings.Contains(got[0].Words(), "HOPS 3.2.0 has no such limit, so that notice no longer applies. Nothing to do") ||
		!strings.Contains(got[1].Words(), "that list is now part of HOPS's database, so the notice no longer applies") {
		t.Fatalf("%+v", got)
	}
	// The old sentences (a path, a button the new HOPS doesn't have) only behind Details.
	for _, c := range got {
		if strings.Contains(c.Words(), "deleted") && strings.Contains(c.Words(), "2 backups") || strings.Contains(c.Words(), "/srv/") ||
			strings.Contains(c.Words(), "Clean up") {
			t.Errorf("old sentence in the words: %q", c.Words())
		}
	}
	if !strings.Contains(got[0].Detail(), "2 backups were deleted") || !strings.Contains(got[1].Detail(), "/srv/hops/attic/index.json") {
		t.Errorf("old sentence not in Details: %q / %q", got[0].Detail(), got[1].Detail())
	}
}

// A damaged list of deleted pictures, or damaged backup notices (not what HOPS wrote, but readable), don't stop
// the upgrade (tenet 9: no hand-editing): HOPS goes by the pictures themselves, or carries no notices; said.
func TestDataFolderDamagedListsDontStopTheUpgrade(t *testing.T) {
	o := newOldFolder(t)
	v1, v2 := pngBytes("one"), pngBytes("two")
	o.put("attic/icons/"+fingerprint(v1), v1)
	o.put("attic/icons/"+fingerprint(v2), v2)
	o.put("attic/index.json", []byte(`{"names": 3}`))
	o.put("backups/.notices.json", []byte(`[`))
	const b = "hops-backup-2026-01-02_03-04-05_mine.db"
	o.put("backups/"+b, []byte("SQLite format 3\x00"))
	o.putJSON("backups/"+b+".images.json", map[string]any{"version": 1, "images": map[string]string{}, "unresolved": []string{"icons/x.png"}})
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	if w := run.words(ChangeAtticListDamaged); !strings.Contains(w, "was damaged, so HOPS went by the pictures themselves") {
		t.Fatalf("%q", w)
	}
	if w := run.words(ChangeNoticesDamaged); !strings.Contains(w, "Backups: HOPS's old saved notices about backups were damaged, so they weren't kept") {
		t.Fatalf("%q", w)
	}
	// With no list, a name whose version the backup couldn't tell keeps every version of its kind.
	if n := count(t, run.db, `SELECT count(*) FROM backup_set_pictures`); n != 2 {
		t.Fatalf("%d pictures kept for the backup, want both versions", n)
	}
	if n := count(t, run.db, `SELECT count(*) FROM notices`); n != 0 {
		t.Fatalf("%d notices from a damaged file", n)
	}
}

// ---- outside pictures -----------------------------------------------------------------------------

// fakeFetch answers by address, writing in small pieces as a network fetch does: ok gives a picture, "fail" a
// site error, "slow" waits for the time to run out, "stuck" ignores its time until release is closed, "text"
// isn't a picture, "illustrator" is an SVG that declares its own names, "big" goes on past any limit, "odd" fails with a reason HOPS doesn't name, "nohttps" fails
// over https. It counts its calls and keeps the addresses asked.
type fakeFetch struct {
	calls   atomic.Int32
	mu      sync.Mutex
	asked   []string
	release chan struct{}
}

func (f *fakeFetch) fetch(ctx context.Context, address string, w io.Writer) error {
	f.calls.Add(1)
	f.mu.Lock()
	f.asked = append(f.asked, address)
	f.mu.Unlock()
	write := func(b []byte) error {
		for len(b) > 0 {
			n := min(4, len(b))
			if _, err := w.Write(b[:n]); err != nil {
				return err
			}
			b = b[n:]
		}
		return nil
	}
	switch {
	case strings.Contains(address, "fail"):
		return &FetchFailed{Reason: "site-error", Detail: "404"}
	case strings.Contains(address, "odd"):
		return &FetchFailed{Reason: "teapot", Detail: "418"}
	case strings.HasPrefix(address, "https:") && strings.Contains(address, "nohttps"):
		return errors.New("connection refused")
	case strings.Contains(address, "slow"):
		_ = write(pngBytes("half"))
		<-ctx.Done()
		return ctx.Err()
	case strings.Contains(address, "stuck"):
		_ = write(pngBytes("half"))
		<-f.release
		return nil
	case strings.Contains(address, "text"):
		return write([]byte("<html>no</html>"))
	case strings.Contains(address, "damaged"):
		return write(damagedPNG) // a PNG's first bytes, then junk
	case strings.Contains(address, "illustrator"):
		return write([]byte(illustratorSVG("from a site")))
	case strings.Contains(address, "same"):
		return write(pngBytes("the same picture")) // every such address serves one picture
	case strings.Contains(address, "big"):
		for {
			if err := write(pngBytes("more")); err != nil {
				return err
			}
		}
	}
	return write(pngBytes(address))
}

// tempCopies is HOPS's temporary copies left in dir.
func tempCopies(t *testing.T, dir string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, outsideTempPrefix+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// neverAnswers: fakeFetch's site at address never answers in time ("slow" waits for the time to run out, "stuck"
// ignores it).
func neverAnswers(address string) bool {
	return strings.Contains(address, "slow") || strings.Contains(address, "stuck")
}

// testClock sets the copy's clock for the test (outsideTimeUp): a kind's time is up exactly when every address still
// waited on is a site that never answers, once no more fetches can start (fetchAll asks only then), so each site that
// answers gets its own outcome however slow the machine is (a loaded machine once ran out of a 300 ms time while
// copying sites that had answered), and one that never answers has been asked, then is out of time.
func testClock(t *testing.T) {
	t.Helper()
	was := outsideTimeUp
	outsideTimeUp = func(waiting []string) bool {
		return !slices.ContainsFunc(waiting, func(a string) bool { return !neverAnswers(a) })
	}
	t.Cleanup(func() { outsideTimeUp = was })
}

// The try is recorded before anything is fetched; a second try is allowed (its first result couldn't be
// saved); a third never fetches, and every picture is said not copied.
func TestOutsideCopiedOnceAndNeverAThirdTime(t *testing.T) {
	testClock(t)
	old := openTest(t)
	ctx := context.Background()
	f := &fakeFetch{}
	addrs := OutsideAddresses{Icons: []string{"https://ok.example.com/a.png", "https://fail.example.com/b.png",
		"https://slow.example.com/c.png"}, Backgrounds: []string{"https://text.example.com/d.jpg"}}
	var triesSeen atomic.Int32
	fetch := func(ctx context.Context, a string, w io.Writer) error {
		var n int
		if err := old.QueryRow(`SELECT count(*) FROM ` + OutsideTriesTable).Scan(&n); err == nil {
			triesSeen.Store(int32(n))
		}
		return f.fetch(ctx, a, w)
	}
	dir := t.TempDir()
	got, err := CopyOutsideOnce(ctx, old, dir, addrs, fetch)
	if err != nil {
		t.Fatal(err)
	}
	// The fetches are counted once each the try started has ended ("slow" ends when the time is up, after the try has
	// returned: a fetch that outlives the try is left to end on its own, HOPS's way).
	got.workers.Wait()
	if got.Attempt != 1 || triesSeen.Load() != 1 {
		t.Fatalf("attempt %d, %d tries recorded while fetching: the try must be recorded first", got.Attempt, triesSeen.Load())
	}
	if _, ok := got.copied("icons", "https://ok.example.com/a.png"); !ok {
		t.Fatal("not copied")
	}
	for list, want := range map[string][2]string{"https://fail.example.com/b.png": {"icons", "site-error"},
		"https://slow.example.com/c.png": {"icons", "timeout"}, "https://text.example.com/d.jpg": {"backgrounds", "not-picture"}} {
		if w := got.why(want[0], list); w.Reason != want[1] {
			t.Errorf("%s: %+v, want %s", list, w, want[1])
		}
	}
	if f.calls.Load() != 4 {
		t.Fatalf("%d fetches", f.calls.Load())
	}
	again, err := CopyOutsideOnce(ctx, old, dir, addrs, fetch)
	if again != nil {
		again.workers.Wait()
	}
	if err != nil || again.Attempt != 2 || f.calls.Load() != 8 {
		t.Fatalf("second try: %+v %v, %d fetches", again, err, f.calls.Load())
	}
	third, err := CopyOutsideOnce(ctx, old, dir, addrs, fetch)
	if err != nil || third.Attempt != 0 || f.calls.Load() != 8 {
		t.Fatalf("a third try fetched: %+v %v, %d fetches", third, err, f.calls.Load())
	}
	if w := third.why("icons", "https://ok.example.com/a.png"); w.Reason != "other" || !strings.Contains(w.Detail, "tried twice") {
		t.Fatalf("%+v", w)
	}
}

// A try that can't be recorded fetches nothing and is a failure, said.
func TestOutsideTryNotRecordedFetchesNothing(t *testing.T) {
	old := openTest(t)
	mustExec(t, old, `CREATE TABLE `+OutsideTriesTable+` (attempt INTEGER PRIMARY KEY CHECK (attempt IN (1, 2)), tried_at INTEGER NOT NULL) STRICT`)
	mustExec(t, old, `CREATE TRIGGER no_tries BEFORE INSERT ON `+OutsideTriesTable+` BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	f := &fakeFetch{}
	_, err := CopyOutsideOnce(context.Background(), old, t.TempDir(), OutsideAddresses{Icons: []string{"https://ok.example.com/a.png"}}, f.fetch)
	var fl *Failure
	if !errors.As(err, &fl) || fl.What != outsideCopyFailed || f.calls.Load() != 0 {
		t.Fatalf("%v, %d fetches", err, f.calls.Load())
	}
	// Nothing to copy: nothing recorded, nothing fetched.
	none, err := CopyOutsideOnce(context.Background(), openTest(t), t.TempDir(), OutsideAddresses{}, f.fetch)
	if err != nil || none.Attempt != 0 || f.calls.Load() != 0 {
		t.Fatalf("%+v %v", none, err)
	}
}

// An outside picture that fails is removed and listed with every place it was used (your icons, a category
// using it, the dashboards); one copied in is a picture of yours from an address; one of HOPS's own Dashboard
// Icons written as an address is never fetched.
func TestDataFolderOutsidePictures(t *testing.T) {
	testClock(t)
	o := newOldFolder(t)
	const bad, good, bg = "https://fail.example.com/a.png", "https://ok.example.com/b.png", "https://ok.example.com/sky.jpg"
	const onlyDoc = "https://fail.example.com/only-doc.png" // used only by a dashboard: its reason comes from the try
	o.putJSON("backgrounds.json", map[string]any{"images": []any{map[string]any{"id": "s", "name": "Sky", "url": bg}}})
	df := o.read()
	old := &OldConverted{
		YourIconPictures: []OldIconPicture{{Name: "Broken", Address: bad},
			{Name: "Good", Address: good}},
		PictureUses: []OldPictureUse{{Table: IconCategories, RowID: 7, Address: bad}},
	}
	doc := bgDoc(t, bg, "", link("a", "0", `"iconUrl": "`+bad+`"`)+", "+
		link("b", "4", `"iconUrl": "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/plex.png"`)+", "+
		link("p", "16", `"iconUrl": "//cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/sonarr.png"`)+", "+
		link("c", "8", `"iconUrl": "`+good+`"`)+", "+link("e", "12", `"iconUrl": "`+onlyDoc+`"`))
	addrs, err := FindOutside(doc, old, df)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(addrs.Icons, " ") != bad+" "+onlyDoc+" "+good || strings.Join(addrs.Backgrounds, " ") != bg {
		t.Fatalf("%+v", addrs)
	}
	f := &fakeFetch{}
	copies, err := CopyOutsideOnce(context.Background(), openTest(t), o.dir, addrs, f.fetch)
	t.Cleanup(func() { _ = copies.Close() })
	if err != nil {
		t.Fatal(err)
	}
	prepare := func(db *sql.DB) {
		mustExec(t, db, `INSERT INTO icon_categories (id, name, position) VALUES (7, 'Mine', 0)`)
	}
	run := mustConvertFolder(t, df, old, copies, doc, prepare)

	wantRows(t, run.db, `SELECT name || ' ' || added_by FROM icons WHERE picture_sha256 IS NOT NULL`, "Good address")
	wantRows(t, run.db, `SELECT name || ' ' || added_by FROM backgrounds`, "Sky address")
	// HOPS's own Dashboard Icons, however the address is written, are never fetched (Task 157).
	wantRows(t, run.db, `SELECT builtin_key FROM icons WHERE builtin_key IS NOT NULL ORDER BY builtin_key`, "app:plex", "app:sonarr")
	for _, a := range f.asked {
		if strings.Contains(a, "dashboard-icons") {
			t.Errorf("fetched HOPS's own icon: %s", a)
		}
	}
	wantRows(t, run.db, `SELECT p.kind || ' ' || p.address || ' ' || p.reason || ' ' || u.place FROM removed_pictures p
  JOIN removed_picture_uses u ON u.removal_id = p.removal_id AND u.position = p.position ORDER BY p.position, u.use_no`,
		"icon "+bad+` site-error Your icons › "Broken"`, "icon "+bad+` site-error the icon category "Mine"`,
		"icon "+bad+` site-error tab "Main" › tile "A"`, "icon "+onlyDoc+` site-error tab "Main" › tile "E"`)
	wantRows(t, run.db, `SELECT copied_icons || ' ' || copied_backgrounds || ' ' || event FROM picture_removals`, "1 1 upgrade")
	if w := run.words(ChangeListOutsideRemoved); !strings.Contains(w, `Icons: your icon "Broken" was a picture from a website, and HOPS couldn't copy it (the website said it isn't there)`) {
		t.Fatalf("%q", w)
	}
	if got := run.of(ChangePictureMerged); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	for _, c := range run.of(ChangeOutsideCopied) {
		if !strings.Contains(c.Words(), "HOPS now keeps its own copy of that picture") {
			t.Errorf("%q", c.Words())
		}
	}
}

// damagedPNG is a PNG's signature followed by junk: its kind sniffs as a PNG, but it is no picture HOPS can read.
var damagedPNG = append([]byte("\x89PNG\r\n\x1a\n"), []byte("this is not the rest of a picture")...)

// Phase 3.9 b14 (1): a copy from another website gets the import's picture check (asUploaded, judged by its bytes):
// a damaged one is removed and listed, with its old address kept on Removed pictures, wherever it was used (a tile's
// icon, an icon of yours, the backgrounds list), never kept as if it were good.
func TestDataFolderDamagedOutsidePictureIsRemovedAndListed(t *testing.T) {
	testClock(t)
	o := newOldFolder(t)
	const tile, yours, bg = "https://damaged.example.com/a.png", "https://damaged.example.com/mine.png",
		"https://damaged.example.com/sky.jpg"
	o.putJSON("backgrounds.json", map[string]any{"images": []any{map[string]any{"id": "s", "name": "Sky", "url": bg}}})
	df := o.read()
	old := &OldConverted{YourIconPictures: []OldIconPicture{{Name: "Mine", Address: yours}}}
	doc := bgDoc(t, "", "", link("a", "0", `"iconUrl": "`+tile+`"`))
	addrs, err := FindOutside(doc, old, df)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeFetch{}
	copies, err := CopyOutsideOnce(context.Background(), openTest(t), o.dir, addrs, f.fetch)
	t.Cleanup(func() { _ = copies.Close() })
	if err != nil {
		t.Fatal(err)
	}
	run := mustConvertFolder(t, df, old, copies, doc, nil)
	wantRows(t, run.db, `SELECT name FROM icons WHERE picture_sha256 IS NOT NULL`)
	wantRows(t, run.db, `SELECT name FROM backgrounds`)
	if got := run.of(ChangeOutsideCopied); len(got) != 0 {
		t.Fatalf("a damaged picture said copied in: %+v", got)
	}
	wantRows(t, run.db, `SELECT p.kind || ' ' || p.address || ' ' || p.reason FROM removed_pictures p ORDER BY p.kind, p.address`,
		"background "+bg+" not-picture", "icon "+tile+" not-picture", "icon "+yours+" not-picture")
	wantRows(t, run.db, `SELECT copied_icons || ' ' || copied_backgrounds FROM picture_removals`, "0 0")
	// Item 7: each line says where its old address is kept, as a picture HOPS couldn't copy says it.
	lines := run.of(ChangePictureUnusable)
	lines = append(lines, run.of(ChangeListPictureUnusable)...)
	if len(lines) != 3 {
		t.Fatalf("lines %+v, want the tile's, your icon's and the background's", lines)
	}
	for _, c := range lines {
		if w := c.Words(); !strings.Contains(w, "Its old address is on Settings › Database › Removed pictures.") ||
			!strings.Contains(w, "isn't a picture HOPS can read") && !strings.Contains(w, "wasn't a picture HOPS can use") {
			t.Errorf("%q", w)
		}
	}
}

// FindOutside finds exactly the outside pictures the converter asks for (so each is copied once beforehand
// and none is fetched for nothing), in a document holding every place a picture can be, and in every fixture.
func TestFindOutsideIsWhatTheConverterAsks(t *testing.T) {
	asked := func(t *testing.T, doc configdoc.Obj) []string {
		t.Helper()
		got, err := convertInto(t, created(t), doc, nil)
		if err != nil {
			var f *Failure
			var r *ConvertRefusal
			if errors.As(err, &r) {
				t.Fatalf("convert: %v: %s", err, r.Detail())
			}
			if errors.As(err, &f) {
				t.Fatalf("convert: %v: %s", err, f.Technical)
			}
			t.Fatalf("convert: %v", err)
		}
		var out []string
		seen := map[string]bool{}
		for _, a := range got.old.asked {
			list, ref, _ := strings.Cut(a, " ")
			if isOutside(ref) && !seen[a] {
				seen[a] = true
				out = append(out, list+" "+strings.TrimSpace(ref))
			}
		}
		sort.Strings(out)
		return out
	}
	found := func(t *testing.T, doc configdoc.Obj) []string {
		t.Helper()
		addrs, err := FindOutside(doc, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, a := range addrs.Icons {
			out = append(out, "icons "+a)
		}
		for _, a := range addrs.Backgrounds {
			out = append(out, "backgrounds "+a)
		}
		sort.Strings(out)
		return out
	}
	u := func(s string) string { return "https://pics.example.com/" + s }
	doc := docJSON(t, `{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [{"id": "d", "name": "Home", "path": "/home",
		"background": {"type": "slideshow", "images": ["`+u("s1.jpg")+`", "`+u("s2.jpg")+`"]}, "tabs": [{"id": "t", "name": "Main",
		"iconUrl": "`+u("tab.png")+`", "background": {"type": "image", "value": "`+u("off.jpg")+`", "inherit": true},
		"root": {"columns": 48, "children": [`+
		link("a", "0", `"iconUrl": "`+u("a.png")+`"`)+", "+
		link("b", "4", `"iconUrl": "`+u("hidden.png")+`", "noIcon": true`)+", "+
		`{"id": "n", "kind": "tile", "type": "note", "name": "N", "noIcon": true, "iconUrl": "`+u("note.png")+`", "placement": {"x": 8, "y": 0, "w": 4, "h": 4}}, `+
		folder3("f", "0, 8", `"iconUrl": "`+u("folder.png")+`", "background": {"type": "image", "value": "`+u("fbg.jpg")+`"}`,
			`{"id": "c", "kind": "tile", "type": "link", "name": "C", "url": "https://c.example.com", "iconUrl": "`+u("c.png")+`"}`)+", "+
		folder3("g", "16, 8", `"iconUrl": "`+u("hiddenfolder.png")+`", "showTitle": false`, "")+
		`]}}]}]}`)
	if a, f := asked(t, doc), found(t, doc); strings.Join(a, "\n") != strings.Join(f, "\n") {
		t.Fatalf("the converter asks for\n%s\nFindOutside finds\n%s", strings.Join(a, "\n"), strings.Join(f, "\n"))
	}
	want := []string{"backgrounds " + u("fbg.jpg"), "backgrounds " + u("s1.jpg"), "backgrounds " + u("s2.jpg"),
		"icons " + u("a.png"), "icons " + u("c.png"), "icons " + u("folder.png"), "icons " + u("note.png"), "icons " + u("tab.png")}
	if f := found(t, doc); strings.Join(f, "\n") != strings.Join(want, "\n") {
		t.Fatalf("found\n%s\nwant (nothing hidden, nothing using what's behind)\n%s", strings.Join(f, "\n"), strings.Join(want, "\n"))
	}
	for _, name := range convertFixtures {
		t.Run(filepath.Base(name), func(t *testing.T) {
			doc := rawFixture(t, name)
			if a, f := asked(t, doc), found(t, doc); strings.Join(a, "\n") != strings.Join(f, "\n") {
				t.Fatalf("the converter asks for\n%s\nFindOutside finds\n%s", strings.Join(a, "\n"), strings.Join(f, "\n"))
			}
		})
	}
}

// Every file or folder no released HOPS wrote in the parts of the data folder read here (marks beside a backup, a
// compressed backup, a record or pictures of a backup that isn't there, a file put there by hand) is
// listed by name as not carried, many in one line; so is a part of the backup notices no release wrote.
func TestDataFolderUnknownFilesListed(t *testing.T) {
	o := newOldFolder(t)
	const b = "hops-backup-2026-01-02_03-04-05_startup.db"
	o.put("backups/"+b, []byte("SQLite format 3\x00"))
	for _, n := range []string{b + ".pinned", b + ".unpinned", b + ".unchecked", b + ".damaged",
		"hops-backup-2026-01-02_03-04-05_startup.db.gz", "hops-backup-gone.db.images.json"} {
		o.put("backups/"+n, []byte("x"))
	}
	o.put("backups/.images/hops-backup-gone.db/icons/a.png", pngBytes("a"))
	o.put("backups/.images/"+b+"/videos/a.mp4", []byte("x"))
	o.put("notes.txt", []byte("mine"))
	o.put("hops.db", []byte("SQLite format 3\x00"))
	o.put(".last-port", []byte("8080\n"))
	o.put("attic/junk", []byte("x"))
	o.put("attic/icons/.index.json-1.tmp", []byte("x"))
	for i := range 12 {
		o.put("icons-old/"+strings.Repeat("z", i+1), []byte("x"))
	}
	o.putJSON("backups/.notices.json", map[string]any{"damagedByFull": true, "ceiling": nil})
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	w := run.words(ChangeFileNotCarried)
	// R29 (owner, 2026-12-05): each line says where, in the reader's words, and what HOPS does with it; Details name
	// each file (never the words).
	for _, want := range []string{
		"HOPS's data folder: a file in the backups folder isn't one HOPS knows, so HOPS doesn't use it; HOPS left it where it is. Nothing to do",
		"in the pictures that came with added backups",
		"HOPS's data folder: a file in HOPS's data folder isn't one HOPS knows, so HOPS doesn't use it; HOPS left it where it is. Nothing to do",
		"HOPS's data folder: a file in the folder of deleted pictures HOPS kept for backups isn't one HOPS knows, so HOPS doesn't use it; HOPS removes it with that folder. Nothing to do",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("not listed: %s\nin %s", want, w)
		}
	}
	var details string
	for _, c := range run.of(ChangeFileNotCarried) {
		details += c.Detail() + " | "
	}
	for _, name := range []string{b + ".pinned", b + ".unpinned", b + ".unchecked", b + ".damaged", b + ".gz",
		"hops-backup-gone.db.images.json", "hops-backup-gone.db", "videos", "notes.txt", "icons-old", "junk", ".index.json-1.tmp"} {
		if !strings.Contains(details, name) {
			t.Errorf("Details don't name %q: %s", name, details)
		}
		if strings.Contains(w, name) {
			t.Errorf("the words name the file %q: %s", name, w)
		}
	}
	if strings.Contains(w, "backups/") || strings.Contains(w, "(attic") || strings.Contains(w, "carried") {
		t.Errorf("an internal folder name or our word in the words: %s", w)
	}
	if strings.Contains(w, `"hops.db"`) || strings.Contains(w, ".last-port") {
		t.Errorf("a released file listed: %s", w)
	}
	nf := run.of(ChangeNoticeFieldNotCarried)
	if len(nf) != 1 || !strings.Contains(nf[0].Words(), "HOPS's old saved notices about backups held something HOPS doesn't know, so it wasn't kept") || strings.Contains(nf[0].Words(), "damagedByFull") ||
		!strings.Contains(nf[0].Detail(), "damagedByFull") {
		t.Fatalf("%+v", nf)
	}
	// Many in one folder: one line.
	o2 := newOldFolder(t)
	for i := range 12 {
		o2.put("backups/x"+strings.Repeat("y", i), []byte("x"))
	}
	run2 := mustConvertFolder(t, o2.read(), nil, nil, nil, nil)
	if got := run2.of(ChangeFileNotCarried); len(got) != 1 || !strings.Contains(got[0].Words(), "HOPS's data folder: 12 files or folders in the backups folder aren't ones HOPS knows, so HOPS doesn't use them; HOPS left them where they are") {
		t.Fatalf("%+v", got)
	}
}

// Tenet 10, every outside picture in every place: an icon at another website on a category of yours (icons,
// backgrounds) or a detector, from an old database, is copied in once like the rest (from an address); one
// that can't be copied is removed and listed with where it was used.
func TestDataFolderOutsideOnCategoriesAndDetectors(t *testing.T) {
	testClock(t)
	const catIcon, detIcon, bgCatIcon = "https://ok.example.com/cat.png", "https://fail.example.com/det.png", "https://ok.example.com/bg.png"
	db := oldDB(t, "v3.1.0", adminRow,
		`INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('web', 'Web', '`+catIcon+`', 30, 0)`,
		`INSERT INTO user_detectors (id, name, icon, ports, paths, confidence) VALUES ('user/x', 'My box', '`+detIcon+`', '[80]', '["/"]', 'low')`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	o := newOldFolder(t)
	o.putJSON("backgrounds.json", map[string]any{"categories": []any{map[string]any{"id": "c", "name": "Trips", "icon": bgCatIcon}}})
	df := o.read()
	addrs, err := FindOutside(nil, out, df)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(addrs.Icons, " "); got != detIcon+" "+bgCatIcon+" "+catIcon {
		t.Fatalf("found %s", got)
	}
	f := &fakeFetch{}
	copies, err := CopyOutsideOnce(context.Background(), openTest(t), o.dir, addrs, f.fetch)
	t.Cleanup(func() { _ = copies.Close() })
	if err != nil {
		t.Fatal(err)
	}
	run, err := convertFolderIn(t, db, df, out, copies, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantRows(t, db, `SELECT c.name || ' ' || i.added_by FROM icon_categories c JOIN icons i ON i.id = c.icon_id WHERE c.name = 'Web'`, "Web address")
	wantRows(t, db, `SELECT c.name || ' ' || i.added_by FROM background_categories c JOIN icons i ON i.id = c.icon_id`, "Trips address")
	wantRows(t, db, `SELECT coalesce(icon_id, 0) FROM detectors WHERE name = 'My box'`, "0")
	if w := run.words(ChangePictureUseLost); !strings.Contains(w, `Discovery: your detector "My box" had its own picture, but HOPS couldn't keep it, so the detector now shows the plain icon. To pick another:`) || strings.Contains(w, detIcon) {
		t.Fatalf("%q", w)
	}
	wantRows(t, db, `SELECT p.address || ' ' || p.reason || ' ' || u.place FROM removed_pictures p
  JOIN removed_picture_uses u ON u.removal_id = p.removal_id AND u.position = p.position`, detIcon+` site-error the detector "My box"`)
	if f.calls.Load() != 3 {
		t.Fatalf("%d fetches", f.calls.Load())
	}
}

// A //host address (which 3.1.0 drew from the other site) is copied in once: https first, then http, in the
// same one try. An address in any other form (ftp:, javascript:, a path that isn't one of HOPS's pictures) is
// never fetched, and is said in one wording, with one reason, in the lists and in the dashboards alike.
func TestDataFolderOtherAddressForms(t *testing.T) {
	testClock(t)
	o := newOldFolder(t)
	o.putJSON("backgrounds.json", map[string]any{"images": []any{map[string]any{"id": "j", "name": "Odd", "url": "javascript:x"}}})
	const slashes = "//nohttps.example.com/b.jpg"
	doc := bgDoc(t, slashes, "", link("a", "0", `"iconUrl": "ftp://files.example.com/a.png"`)+", "+
		link("b", "4", `"iconUrl": "/other/c.png"`))
	df := o.read()
	addrs, err := FindOutside(doc, nil, df)
	if err != nil || strings.Join(addrs.Backgrounds, " ") != slashes || len(addrs.Icons) != 0 {
		t.Fatalf("%+v %v: only http(s) and //host are fetched", addrs, err)
	}
	old := openTest(t)
	f := &fakeFetch{}
	copies, err := CopyOutsideOnce(context.Background(), old, o.dir, addrs, f.fetch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = copies.Close() })
	if strings.Join(f.asked, " ") != "https:"+slashes+" http:"+slashes || copies.Attempt != 1 ||
		count(t, old, `SELECT count(*) FROM `+OutsideTriesTable) != 1 {
		t.Fatalf("asked %v, attempt %d: both schemes in one try", f.asked, copies.Attempt)
	}
	run := mustConvertFolder(t, df, nil, copies, doc, nil)
	if _, name := backgroundOf(t, run.db, `c.dashboard_id = 'd'`); name != "b" {
		t.Fatalf("dashboard background %q", name)
	}
	wantRows(t, run.db, `SELECT added_by FROM backgrounds`, "address")
	all := ""
	for _, c := range run.changes {
		all += c.Words() + " | "
	}
	for _, want := range []string{
		`Backgrounds: your background "Odd" wasn't at an address HOPS can use, so it was removed`,
		`Dashboard "Home", tab "Main": the tile "A" used a picture as its icon that wasn't at an address HOPS can use, so it was removed and HOPS now shows its plain icon`,
		`used a picture from a website as its background. HOPS now keeps its own copy of that picture`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("not listed: %s\nin %s", want, all)
		}
	}
	for _, addr := range []string{"javascript:x", "ftp://", "/other/c.png", slashes} {
		if strings.Contains(all, addr) {
			t.Errorf("the words name the address %q: %s", addr, all)
		}
	}
	if strings.Contains(all, "wasn't in HOPS's data folder") {
		t.Errorf("an address that was never a file said to be missing: %s", all)
	}
	wantRows(t, run.db, `SELECT address || ' ' || reason FROM removed_pictures ORDER BY address`,
		"/other/c.png not-picture", "ftp://files.example.com/a.png not-picture", "javascript:x not-picture")
}

// Review 1 (F1, F6, F8, F9): released rotation pins (a pre-restore and a pre-factory-reset backup rotated, so
// they stay unpinned); a name's time read in the computer's zone; a name whose version the backup's record
// couldn't tell keeps every version there is (or is listed as gone); a backup with no record keeps the
// pictures folders' files too, so they aren't "unused"; the plan holds what came from the attic and with a backup.
func TestDataFolderBackupsReview1(t *testing.T) {
	t.Setenv("TZ", "Europe/London")
	o := newOldFolder(t)
	v1, v2, unused, staged := pngBytes("p one"), pngBytes("p two"), pngBytes("nothing uses me now"), pngBytes("came with it")
	o.put("attic/icons/"+fingerprint(v1), v1)
	o.put("attic/icons/"+fingerprint(v2), v2)
	o.putJSON("attic/index.json", map[string]any{"version": 1, "names": map[string]any{
		"icons/p.png": []string{fingerprint(v1), fingerprint(v2)}}})
	o.put("icons/unused.png", unused)
	const (
		restore = "hops-backup-2026-07-01_12-00-00_pre-restore.db"
		reset   = "hops-backup-2026-01-02_03-04-05_pre-factory-reset.db"
		mine    = "hops-backup-2026-01-03_03-04-05_mine.db"
		added   = "hops-backup-2026-01-04_03-04-05_uploaded.db"
	)
	for _, b := range []string{restore, reset, mine, added} {
		o.put("backups/"+b, []byte("SQLite format 3\x00"+b))
	}
	o.putJSON("backups/"+restore+".images.json", map[string]any{"version": 1, "images": map[string]string{},
		"unresolved": []string{"icons/p.png", "icons/none.png"}})
	o.putJSON("backups/"+reset+".images.json", map[string]any{"version": 1, "images": map[string]string{}})
	o.putJSON("backups/"+added+".images.json", map[string]any{"version": 1, "images": map[string]string{"icons/u.png": fingerprint(staged)}})
	o.put("backups/.images/"+added+"/icons/u.png", staged)
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)

	wantRows(t, run.db, `SELECT file_name || ' ' || reason || ' ' || pinned || ' ' || made_at FROM backups ORDER BY file_name`,
		reset+" before-factory-reset 0 1767323045000", mine+" by-you 1 1767409445000",
		added+" added 1 1767495845000", restore+" before-restore 0 1782903600000")
	if w := run.words(ChangeBackupPictureUnsure); !strings.Contains(w, `Backups: your backup from {backup made} uses the picture "p.png", whose version HOPS couldn't tell when it made the backup, so HOPS keeps both versions it has of it`) ||
		!strings.Contains(run.details(ChangeBackupPictureUnsure), restore) {
		t.Fatalf("%q", w)
	}
	if w := run.words(ChangeBackupPictureGone); !strings.Contains(w, `uses the picture "none.png", which HOPS couldn't find`) ||
		!strings.Contains(run.details(ChangeBackupPictureGone), restore) || !strings.Contains(run.details(ChangeBackupPictureGone), "none.png") {
		t.Fatalf("%q", w)
	}
	if n := count(t, run.db, `SELECT count(*) FROM backup_set_pictures p JOIN backups b ON b.picture_set_id = p.set_id WHERE b.file_name = ?`, restore); n != 2 {
		t.Fatalf("%d versions kept for the unsure name, want 2", n)
	}
	if n := count(t, run.db, `SELECT count(*) FROM backup_set_pictures p JOIN backups b ON b.picture_set_id = p.set_id WHERE b.file_name = ? AND p.picture_sha256 = ?`,
		mine, fingerprint(unused)); n != 1 {
		t.Fatal("the backup with no record doesn't keep the pictures folder's file")
	}
	if got := run.of(ChangeFileNotKept); len(got) != 0 {
		t.Fatalf("a file a backup keeps listed as unused: %+v", got)
	}
	var from []string
	for _, p := range run.plan {
		from = append(from, p.From)
	}
	want := []string{"attic/icons/" + fingerprint(v1), "attic/icons/" + fingerprint(v2),
		"backups/.images/" + added + "/icons/u.png", "icons/unused.png"}
	sort.Strings(want)
	if strings.Join(from, " ") != strings.Join(want, " ") {
		t.Fatalf("plan %v, want %v", from, want)
	}
	if n := count(t, run.db, `SELECT count(*) FROM picture_files`); n != 4 {
		t.Fatalf("%d pictures", n)
	}
}

// With no zone known for the computer, a released backup's name can't be read as a time: its file's time is
// used, and that is said as it is (the name is fine).
func TestDataFolderBackupTimeWithNoZone(t *testing.T) {
	zoneForTest = func() string { return "" }
	t.Cleanup(func() { zoneForTest = nil })
	o := newOldFolder(t)
	const b = "hops-backup-2026-01-02_03-04-05_startup.db"
	o.put("backups/"+b, []byte("SQLite format 3\x00"))
	when := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(o.dir, "backups", b), when, when); err != nil {
		t.Fatal(err)
	}
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	wantRows(t, run.db, `SELECT made_at FROM backups`, "1770091506000")
	w := run.words(ChangeBackupTime)
	if !strings.Contains(w, "HOPS doesn't know which time zone this computer was in when the older HOPS named one of your backups") ||
		strings.Contains(w, "couldn't be read") {
		t.Fatalf("%q", w)
	}
}

// A file the door refuses (a video as an icon), or an empty one, used by a dashboard: listed there in the one
// wording, no copy-plan entry, no row, and not listed again as unused. An empty backup's pictures are said.
func TestDataFolderRefusedFilesHaveNoPlan(t *testing.T) {
	o := newOldFolder(t)
	o.put("icons/clip.webm", webmBytes())
	o.put("icons/empty.png", nil)
	const b = "hops-backup-2026-01-02_03-04-05_uploaded.db"
	o.put("backups/"+b, nil)
	o.put("backups/.images/"+b+"/icons/x.png", pngBytes("x"))
	doc := bgDoc(t, "", "", link("a", "0", `"iconUrl": "/icons/clip.webm"`)+", "+link("e", "4", `"iconUrl": "/icons/empty.png"`))
	run := mustConvertFolder(t, o.read(), nil, nil, doc, nil)
	if len(run.plan) != 0 || count(t, run.db, `SELECT count(*) FROM picture_files`) != 0 {
		t.Fatalf("plan %+v", run.plan)
	}
	w := run.words(ChangePictureUnusable)
	if !strings.HasPrefix(w, `Dashboard "Home", tab "Main": the tile "A" used a picture as its icon that wasn't a picture HOPS can use, so it was removed and HOPS now shows its plain icon. To choose another:`) ||
		!strings.Contains(w, `the tile "E" used a picture as its icon that `+emptyFileWords+`, so it was removed and HOPS now shows its plain icon`) ||
		strings.Contains(w, "clip.webm") || strings.Contains(w, "empty.png") {
		t.Fatalf("%q", w)
	}
	if got := run.of(ChangeFileNotKept); len(got) != 0 {
		t.Fatalf("listed twice: %+v", got)
	}
	if w := run.words(ChangeBackupNotRecorded); !strings.Contains(w, ", and the 1 picture that came with it wasn't kept. To delete it:") {
		t.Fatalf("%q", w)
	}
}

// A second background category saved under the same key is listed, its backgrounds in the first.
func TestDataFolderDuplicateBackgroundCategory(t *testing.T) {
	o := newOldFolder(t)
	o.put("backgrounds/a.png", pngBytes("a"))
	o.putJSON("backgrounds.json", map[string]any{
		"categories": []any{map[string]any{"id": "c", "name": "Trips"}, map[string]any{"id": "c", "name": "Holidays"}},
		"images":     []any{map[string]any{"id": "a", "name": "A", "url": "/backgrounds/a.png", "category": "c"}},
	})
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	if w := run.words(ChangeCategoryMerged); !strings.Contains(w, `Backgrounds: the background category "Holidays" was a second copy of "Trips", so all its backgrounds are now in "Trips". Nothing to do`) {
		t.Fatalf("%q", w)
	}
	wantRows(t, run.db, `SELECT c.name FROM backgrounds b JOIN background_categories c ON c.id = b.category_id`, "Trips")
}

// Every copy is a temporary file in the data folder (never all held in memory); every failure removes its own;
// a fetch that ignores its time doesn't hold the try up, and its file goes when it ends; Close removes the rest.
// A reason HOPS doesn't name is "other", with its words as the detail.
func TestOutsideCopiesAreFilesAndNoneLeftBehind(t *testing.T) {
	testClock(t)
	outsideMaxForTest = 256 // room for the made-up pictures (real ones since b12p); "big" never stops writing
	t.Cleanup(func() { outsideMaxForTest = 0 })
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, outsideTempPrefix+"stale"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeFetch{release: make(chan struct{})}
	addrs := OutsideAddresses{Icons: []string{"https://ok.example.com/a.png", "https://ok.example.com/b.png",
		"https://big.example.com/c.png", "https://fail.example.com/d.png", "https://text.example.com/e.png",
		"https://odd.example.com/f.png", "https://slow.example.com/g.png", "https://stuck.example.com/h.png"}}
	start := time.Now()
	got, err := CopyOutsideOnce(context.Background(), openTest(t), dir, addrs, f.fetch)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the try waited %v for a fetch that ignores its time", took)
	}
	files := tempCopies(t, dir)
	for _, a := range addrs.Icons[:2] {
		c, ok := got.copied("icons", a)
		if !ok {
			t.Fatalf("%s not copied", a)
		}
		b, err := os.ReadFile(c.path)
		if err != nil || fingerprint(b) != c.sha || fingerprint(pngBytes(a)) != c.sha {
			t.Fatalf("%s: the copy's file isn't the picture (%v)", a, err)
		}
	}
	for a, want := range map[string]string{"https://big.example.com/c.png": "too-big", "https://fail.example.com/d.png": "site-error",
		"https://text.example.com/e.png": "not-picture", "https://odd.example.com/f.png": "other",
		"https://slow.example.com/g.png": "timeout", "https://stuck.example.com/h.png": "timeout"} {
		if w := got.why("icons", a); w.Reason != want {
			t.Errorf("%s: %+v, want %s", a, w, want)
		}
	}
	if w := got.why("icons", "https://odd.example.com/f.png"); w.Detail != "teapot 418" {
		t.Errorf("%+v", w)
	}
	close(f.release)
	got.workers.Wait()
	if files = tempCopies(t, dir); len(files) != 2 {
		t.Fatalf("%d temporary files, want only the 2 copies: %v (the stale one and every failure's are removed)", len(files), files)
	}
	if err := got.Close(); err != nil {
		t.Fatal(err)
	}
	if files = tempCopies(t, dir); len(files) != 0 {
		t.Fatalf("left behind: %v", files)
	}
}

// Review 2 (N2): a damaged backgrounds list (readable, not what HOPS wrote) doesn't stop the upgrade: the
// pictures in the backgrounds folder are kept as a release showed a file the list didn't name, and what was lost
// (their names, your categories) is said.
func TestDataFolderDamagedBackgroundsList(t *testing.T) {
	o := newOldFolder(t)
	o.put("backgrounds/a.jpg", jpegBytes("a"))
	o.put("backgrounds/b.png", pngBytes("b"))
	o.put("backgrounds.json", []byte(`{"images": [`))
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	wantRows(t, run.db, `SELECT b.name || ' / ' || c.builtin_key FROM backgrounds b JOIN background_categories c ON c.id = b.category_id ORDER BY b.id`,
		"Uploaded Image 1 / uploaded", "Uploaded Image 2 / uploaded")
	if w := run.words(ChangeBackgroundsListDamaged); !strings.Contains(w, "Backgrounds: your backgrounds list was damaged") ||
		!strings.Contains(w, "Their own names, and the background categories you had made, were lost") {
		t.Fatalf("%q", w)
	}
}

// Review 2 (N3): the copies never go to the system's temporary folder: an empty data folder is refused.
func TestOutsideCopyRefusesNoDataFolder(t *testing.T) {
	f := &fakeFetch{}
	_, err := CopyOutsideOnce(context.Background(), openTest(t), " ", OutsideAddresses{Icons: []string{"https://ok.example.com/a.png"}}, f.fetch)
	var fl *Failure
	if !errors.As(err, &fl) || f.calls.Load() != 0 {
		t.Fatalf("%v, %d fetches", err, f.calls.Load())
	}
}

// Review 2 (N4): a version the attic's list couldn't match to a name (its "unknown") is kept for a backup with
// a name whose version it couldn't tell, never counted as dropped.
func TestDataFolderAtticUnknownVersions(t *testing.T) {
	o := newOldFolder(t)
	v := pngBytes("unmatched")
	o.put("attic/icons/"+fingerprint(v), v)
	o.putJSON("attic/index.json", map[string]any{"version": 1, "names": map[string]any{}, "unknown": []string{"icons/" + fingerprint(v)}})
	const b = "hops-backup-2026-01-02_03-04-05_mine.db"
	o.put("backups/"+b, []byte("SQLite format 3\x00"))
	o.putJSON("backups/"+b+".images.json", map[string]any{"version": 1, "images": map[string]string{}, "unresolved": []string{"icons/p.png"}})
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	if n := count(t, run.db, `SELECT count(*) FROM backup_set_pictures WHERE picture_sha256 = ?`, fingerprint(v)); n != 1 {
		t.Fatalf("the unmatched version isn't kept for the backup (%d)", n)
	}
	if got := run.of(ChangeOldVersionsDropped); len(got) != 0 || len(run.of(ChangeBackupPictureGone)) != 0 {
		t.Fatalf("%+v", run.changes)
	}
}

// Batch-2 review W16: an old backup's name is read in the zone the data folder's reading decided on, the same one
// that decides "zone unknown", never another.
func TestDataFolderBackupTimeInTheZoneDecided(t *testing.T) {
	zoneForTest = func() string { return "Pacific/Auckland" }
	t.Cleanup(func() { zoneForTest = nil })
	o := newOldFolder(t)
	const name = "hops-backup-2026-01-02_13-00-00_startup.db"
	o.put("backups/"+name, []byte("SQLite format 3\x00"))
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	// 13:00 in Auckland (summer, UTC+13) on 2 January is 00:00 UTC.
	wantRows(t, run.db, `SELECT made_at FROM backups WHERE file_name = '`+name+`'`, "1767312000000")
}

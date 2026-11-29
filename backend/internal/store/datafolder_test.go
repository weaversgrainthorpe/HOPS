package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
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
		if n := count(t, db, `SELECT count(*) FROM removed_pictures WHERE detail = 'HOPS didn''t try to copy it'`); n != 0 {
			t.Errorf("%d outside pictures needed that FindOutside didn't find", n)
		}
	}
	return run, nil
}

func mustConvertFolder(t *testing.T, df *DataFolder, old *OldConverted, outside *OutsideCopies, doc configdoc.Obj, prepare func(db *sql.DB)) *folderRun {
	t.Helper()
	run, err := convertFolder(t, df, old, outside, doc, prepare)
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
	run := mustConvertFolder(t, o.read(), nil, nil, bgDoc(t, "/backgrounds/a.jpg", "/backgrounds/b.jpg", ""), nil)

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
	if w := run.words(ChangeListPictureMerged); !strings.Contains(w, `"Sunset copy" was exactly the same picture as "Sunset"`) ||
		!strings.Contains(w, `"Sunset again" was exactly the same picture as "Sunset"`) {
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
		"backgrounds/c.jpg": fingerprint(jpegBytes("another sunset"))}
	if len(run.plan) != 3 {
		t.Fatalf("plan %+v", run.plan)
	}
	for _, p := range run.plan {
		if want[p.From] != p.SHA256 || p.To != "pictures/"+p.SHA256+".jpg" || p.MediaType != "image/jpeg" {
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
// was used, never a row pointing at nothing; a row that used it shows HOPS's generic icon, listed.
func TestDataFolderListedFileMissing(t *testing.T) {
	o := newOldFolder(t)
	o.putJSON("backgrounds.json", map[string]any{"images": []any{
		map[string]any{"id": "gone", "name": "Gone", "url": "/backgrounds/gone.jpg", "category": "uploaded"},
	}})
	old := &OldConverted{
		YourIconPictures: []OldIconPicture{{OldID: "upload-1", Name: "Lost", Address: "/icons/lost.png", AddedBy: AddedByUpload}},
	}
	prepare := func(db *sql.DB) {
		mustExec(t, db, `INSERT INTO icon_categories (id, name, position) VALUES (7, 'Mine', 0)`)
	}
	old.PictureUses = []OldPictureUse{{Table: IconCategories, RowID: 7, Address: "/icons/lost.png"}}
	run := mustConvertFolder(t, o.read(), old, nil, bgDoc(t, "/backgrounds/gone.jpg", "", ""), prepare)

	if n := count(t, run.db, `SELECT count(*) FROM backgrounds`) + count(t, run.db, `SELECT count(*) FROM icons`); n != 0 {
		t.Fatalf("%d rows for pictures that aren't there", n)
	}
	if w := run.words(ChangeListPictureMissing); !strings.Contains(w, `Your backgrounds: "Gone" (/backgrounds/gone.jpg) wasn't in HOPS's data folder`) ||
		!strings.Contains(w, `Your icons: "Lost" (/icons/lost.png)`) {
		t.Fatalf("%q", w)
	}
	if w := run.words(ChangePictureUseLost); !strings.Contains(w, `The icon category "Mine" used a picture (/icons/lost.png) that was removed`) {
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
	t.Run("backgrounds list not what HOPS wrote", func(t *testing.T) {
		o := newOldFolder(t)
		o.put("backgrounds.json", []byte(`{"images": [`))
		fails(t, o, "backgrounds.json")
	})
	t.Run("attic index not what HOPS wrote", func(t *testing.T) {
		o := newOldFolder(t)
		o.put("attic/index.json", []byte(`{"names": 3}`))
		fails(t, o, "attic/index.json")
	})
	t.Run("backup notices not what HOPS wrote", func(t *testing.T) {
		o := newOldFolder(t)
		o.put("backups/.notices.json", []byte(`[`))
		fails(t, o, "backups/.notices.json")
	})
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
	if w := run.words(ChangeBuiltInKept); !strings.Contains(w, `HOPS's background category "Space" was one you had changed`) {
		t.Fatalf("%q", w)
	}
	if w := run.words(ChangeEntryFixed); !strings.Contains(w, `The background "Lost category": its category isn't there any more, so it is in Uploads`) {
		t.Fatalf("%q", w)
	}
	w := run.words(ChangeFileNotKept)
	if !strings.Contains(w, `"notes.txt" in HOPS's old backgrounds folder wasn't kept, because it isn't a picture HOPS can use`) ||
		!strings.Contains(w, `"unused.png" in HOPS's old icons folder wasn't kept, because nothing used it`) {
		t.Fatalf("%q", w)
	}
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
	old := &OldConverted{YourIconPictures: []OldIconPicture{{OldID: "upload-1", Name: "A", Address: "/icons/a.png", AddedBy: AddedByUpload}}}
	run := mustConvertFolder(t, o.read(), old, nil, nil, nil)

	wantRows(t, run.db, `SELECT file_name || ' ' || reason || ' ' || pinned || ' ' || (added_at IS NOT NULL) FROM backups ORDER BY file_name`,
		startup+" startup 0 0", mine+" by-you 1 0", upgrade+" before-upgrade 1 0", uploaded+" added 1 1", odd+" by-you 1 0")
	needs := func(file string) []string {
		rows, err := run.db.Query(`SELECT p.picture_sha256 FROM backup_pictures p JOIN backups b ON b.id = p.backup_id WHERE b.file_name = ? ORDER BY 1`, file)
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
	if w := run.words(ChangeBackupPictureGone); !strings.Contains(w, `The backup "`+startup+`" uses a picture (gone.png) that wasn't in HOPS's data folder`) {
		t.Fatalf("%q", w)
	}
	w := run.words(ChangeBackupPicturesUnknown)
	if !strings.Contains(w, upgrade+`": HOPS's record of which pictures it uses couldn't be read`) ||
		!strings.Contains(w, odd+`": HOPS has no record of which pictures it uses`) {
		t.Fatalf("%q", w)
	}
	if w := run.words(ChangeBackupNotRecorded); !strings.Contains(w, empty) {
		t.Fatalf("%q", w)
	}
	if w := run.words(ChangeBackupTime); !strings.Contains(w, odd) {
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
		"restore":   map[string]any{"kind": "restore-failed", "at": "2026-01-02T03:04:05+01:00", "reason": "the file was damaged"},
		"recovered": map[string]any{"kind": "restore-recovered", "at": "2026-01-02T03:04:05Z", "reason": "An interrupted restore was undone: …"},
		"ceiling":   map[string]any{"kind": "ceiling-deleted", "at": "2026-01-02T03:04:05Z", "reason": "2 backups were deleted"},
	})
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	wantRows(t, run.db, `SELECT kind || ' ' || coalesce(subject, '-') || ' ' || about_at || ' ' || detail FROM notices ORDER BY kind`,
		"restore-failed - 1767319445000 the file was damaged", "restore-recovered undone 1767323045000 An interrupted restore was undone: …")
	if w := run.words(ChangeNoticeDropped); !strings.Contains(w, `"2 backups were deleted"`) {
		t.Fatalf("%q", w)
	}
}

// ---- outside pictures -----------------------------------------------------------------------------

// fakeFetch answers by address: ok gives a picture, "fail" a site error, "slow" waits for the time to run
// out, "text" isn't a picture. It counts its calls.
type fakeFetch struct{ calls atomic.Int32 }

func (f *fakeFetch) fetch(ctx context.Context, address string) ([]byte, error) {
	f.calls.Add(1)
	switch {
	case strings.Contains(address, "fail"):
		return nil, &FetchFailed{Reason: "site-error", Detail: "404"}
	case strings.Contains(address, "slow"):
		<-ctx.Done()
		return nil, ctx.Err()
	case strings.Contains(address, "text"):
		return []byte("<html>no</html>"), nil
	}
	return pngBytes(address), nil
}

func shortBudget(t *testing.T) {
	t.Helper()
	was := outsideBudget
	outsideBudget = 300 * time.Millisecond
	t.Cleanup(func() { outsideBudget = was })
}

// The try is recorded before anything is fetched; a second try is allowed (its first result couldn't be
// saved); a third never fetches, and every picture is said not copied.
func TestOutsideCopiedOnceAndNeverAThirdTime(t *testing.T) {
	shortBudget(t)
	old := openTest(t)
	ctx := context.Background()
	f := &fakeFetch{}
	addrs := OutsideAddresses{Icons: []string{"https://ok.example.com/a.png", "https://fail.example.com/b.png",
		"https://slow.example.com/c.png"}, Backgrounds: []string{"https://text.example.com/d.jpg"}}
	var triesSeen atomic.Int32
	fetch := func(ctx context.Context, a string) ([]byte, error) {
		var n int
		if err := old.QueryRow(`SELECT count(*) FROM ` + OutsideTriesTable).Scan(&n); err == nil {
			triesSeen.Store(int32(n))
		}
		return f.fetch(ctx, a)
	}
	got, err := CopyOutsideOnce(ctx, old, addrs, fetch)
	if err != nil {
		t.Fatal(err)
	}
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
	again, err := CopyOutsideOnce(ctx, old, addrs, fetch)
	if err != nil || again.Attempt != 2 || f.calls.Load() != 8 {
		t.Fatalf("second try: %+v %v, %d fetches", again, err, f.calls.Load())
	}
	third, err := CopyOutsideOnce(ctx, old, addrs, fetch)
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
	_, err := CopyOutsideOnce(context.Background(), old, OutsideAddresses{Icons: []string{"https://ok.example.com/a.png"}}, f.fetch)
	var fl *Failure
	if !errors.As(err, &fl) || fl.What != outsideCopyFailed || f.calls.Load() != 0 {
		t.Fatalf("%v, %d fetches", err, f.calls.Load())
	}
	// Nothing to copy: nothing recorded, nothing fetched.
	none, err := CopyOutsideOnce(context.Background(), openTest(t), OutsideAddresses{}, f.fetch)
	if err != nil || none.Attempt != 0 || f.calls.Load() != 0 {
		t.Fatalf("%+v %v", none, err)
	}
}

// An outside picture that fails is removed and listed with every place it was used (your icons, a category
// using it, the dashboards); one copied in is a picture of yours from an address; one of HOPS's own Dashboard
// Icons written as an address is never fetched.
func TestDataFolderOutsidePictures(t *testing.T) {
	shortBudget(t)
	o := newOldFolder(t)
	const bad, good, bg = "https://fail.example.com/a.png", "https://ok.example.com/b.png", "https://ok.example.com/sky.jpg"
	o.putJSON("backgrounds.json", map[string]any{"images": []any{map[string]any{"id": "s", "name": "Sky", "url": bg}}})
	df := o.read()
	old := &OldConverted{
		YourIconPictures: []OldIconPicture{{OldID: "x1", Name: "Broken", Address: bad, AddedBy: AddedByUpload},
			{OldID: "x2", Name: "Good", Address: good, AddedBy: AddedByUpload}},
		PictureUses: []OldPictureUse{{Table: IconCategories, RowID: 7, Address: bad}},
	}
	doc := bgDoc(t, bg, "", link("a", "0", `"iconUrl": "`+bad+`"`)+", "+
		link("b", "4", `"iconUrl": "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/plex.png"`)+", "+
		link("c", "8", `"iconUrl": "`+good+`"`))
	addrs, err := FindOutside(doc, old, df)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(addrs.Icons, " ") != bad+" "+good || strings.Join(addrs.Backgrounds, " ") != bg {
		t.Fatalf("%+v", addrs)
	}
	f := &fakeFetch{}
	copies, err := CopyOutsideOnce(context.Background(), openTest(t), addrs, f.fetch)
	if err != nil {
		t.Fatal(err)
	}
	prepare := func(db *sql.DB) {
		mustExec(t, db, `INSERT INTO icon_categories (id, name, position) VALUES (7, 'Mine', 0)`)
	}
	run := mustConvertFolder(t, df, old, copies, doc, prepare)

	wantRows(t, run.db, `SELECT name || ' ' || added_by FROM icons WHERE picture_sha256 IS NOT NULL`, "Good address")
	wantRows(t, run.db, `SELECT name || ' ' || added_by FROM backgrounds`, "Sky address")
	wantRows(t, run.db, `SELECT builtin_key FROM icons WHERE builtin_key IS NOT NULL`, "app:plex")
	wantRows(t, run.db, `SELECT p.kind || ' ' || p.address || ' ' || p.reason || ' ' || u.place FROM removed_pictures p
  JOIN removed_picture_uses u ON u.removal_id = p.removal_id AND u.position = p.position ORDER BY u.use_no`,
		"icon "+bad+` site-error Your icons › "Broken"`, "icon "+bad+` site-error the icon category "Mine"`,
		"icon "+bad+` site-error tab "Main" › tile "A"`)
	wantRows(t, run.db, `SELECT copied_icons || ' ' || copied_backgrounds || ' ' || event FROM picture_removals`, "1 1 upgrade")
	if w := run.words(ChangeListOutsideRemoved); !strings.Contains(w, `Your icons: "Broken" came from another website (`+bad+`) and HOPS couldn't copy it (the website said it isn't there)`) {
		t.Fatalf("%q", w)
	}
	if got := run.of(ChangePictureMerged); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	for _, c := range run.of(ChangeOutsideCopied) {
		if !strings.Contains(c.Words(), "HOPS now uses its own copy") {
			t.Errorf("%q", c.Words())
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

// Every file or folder no released HOPS wrote in the parts of the data folder read here (a 3.2 build's backup
// marks and compressed backups, a record or pictures of a backup that isn't there, a file put there by hand) is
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
	for _, want := range []string{
		`The file "` + b + `.pinned" in HOPS's data folder (backups) isn't one HOPS knows, so it wasn't carried`,
		`"` + b + `.unpinned"`, `"` + b + `.unchecked"`, `"` + b + `.damaged"`, `"` + b + `.gz"`,
		`"hops-backup-gone.db.images.json" in HOPS's data folder (backups)`,
		`"hops-backup-gone.db" in HOPS's data folder (backups/.images)`,
		`"videos" in HOPS's data folder (backups/.images/` + b + `)`,
		`"notes.txt" in HOPS's data folder isn't`, `"icons-old" in HOPS's data folder isn't`,
		`"junk" in HOPS's data folder (attic)`, `".index.json-1.tmp" in HOPS's data folder (attic/icons)`,
	} {
		if !strings.Contains(w, want) {
			t.Errorf("not listed: %s\nin %s", want, w)
		}
	}
	if strings.Contains(w, `"hops.db"`) || strings.Contains(w, ".last-port") {
		t.Errorf("a released file listed: %s", w)
	}
	if w := run.words(ChangeNoticeFieldNotCarried); !strings.Contains(w, `The saved backup notices held "damagedByFull"`) {
		t.Fatalf("%q", w)
	}
	// Many in one folder: one line.
	o2 := newOldFolder(t)
	for i := range 12 {
		o2.put("backups/x"+strings.Repeat("y", i), []byte("x"))
	}
	run2 := mustConvertFolder(t, o2.read(), nil, nil, nil, nil)
	if got := run2.of(ChangeFileNotCarried); len(got) != 1 || !strings.Contains(got[0].Words(), "12 files or folders in HOPS's data folder (backups), such as") {
		t.Fatalf("%+v", got)
	}
}

// Tenet 10, every outside picture in every place: an icon at another website on a category of yours (icons,
// backgrounds) or a detector, from an old database, is copied in once like the rest (from an address); one
// that can't be copied is removed and listed with where it was used.
func TestDataFolderOutsideOnCategoriesAndDetectors(t *testing.T) {
	shortBudget(t)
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
	copies, err := CopyOutsideOnce(context.Background(), openTest(t), addrs, f.fetch)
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
	if w := run.words(ChangePictureUseLost); !strings.Contains(w, `The detector "My box" used a picture (`+detIcon+`) that was removed`) {
		t.Fatalf("%q", w)
	}
	wantRows(t, db, `SELECT p.address || ' ' || p.reason || ' ' || u.place FROM removed_pictures p
  JOIN removed_picture_uses u ON u.removal_id = p.removal_id AND u.position = p.position`, detIcon+` site-error the detector "My box"`)
	if f.calls.Load() != 3 {
		t.Fatalf("%d fetches", f.calls.Load())
	}
}

// An address in another form than http(s) (ftp:, a //host address, javascript:) is never fetched, and is
// never dropped silently: each is listed where it was, and on the removed-pictures list.
func TestDataFolderOtherAddressFormsListed(t *testing.T) {
	o := newOldFolder(t)
	o.putJSON("backgrounds.json", map[string]any{"images": []any{map[string]any{"id": "j", "name": "Odd", "url": "javascript:x"}}})
	doc := bgDoc(t, "//host.example.com/b.jpg", "", link("a", "0", `"iconUrl": "ftp://files.example.com/a.png"`))
	df := o.read()
	addrs, err := FindOutside(doc, nil, df)
	if err != nil || addrs.count() != 0 {
		t.Fatalf("%+v %v: only http(s) is fetched", addrs, err)
	}
	run := mustConvertFolder(t, df, nil, &OutsideCopies{}, doc, nil)
	all := ""
	for _, c := range run.changes {
		all += c.Words() + " | "
	}
	for _, want := range []string{`Your backgrounds: "Odd" (javascript:x) isn't a picture HOPS can use`, "(ftp://files.example.com/a.png)",
		"(//host.example.com/b.jpg)"} {
		if !strings.Contains(all, want) {
			t.Errorf("not listed: %s\nin %s", want, all)
		}
	}
	wantRows(t, run.db, `SELECT address FROM removed_pictures ORDER BY address`,
		"//host.example.com/b.jpg", "ftp://files.example.com/a.png", "javascript:x")
}

package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Phase 2.4's tests: the start-up upgrade, end to end, on an old install made here (a released schema filled
// as that release fills itself, a dashboards document from configdoc's fixtures, and an old data folder), in
// the test's own temporary folder. No network (the fetch is the test's), no real data, nothing from any
// machine.

// upgradeReleases: each released schema, the document a release of that form held, and the form found.
var upgradeReleases = []struct {
	file, doc string
	form      OldForm
}{
	{"v2.2.1", "configdoc/testdata/v2_basic.json", OldHOPS2},
	{"v3.0.1", "configdoc/testdata/v2_basic.v31.json", OldHOPS3},
	{"v3.1.0", "configdoc/testdata/v3_showcase_export.json", OldHOPS3},
}

const (
	safetyName = "hops-backup-2026-11-29_00-00-00Z_pre-upgrade-to-3.2.0.db.gz"
	oldStartup = "hops-backup-2026-01-02_03-04-05_startup.db"
	oldAdded   = "hops-backup-2026-01-05_03-04-05_uploaded.db"
)

// oldInst is an old install: its database (hops.db in its data folder, one connection, as HOPS keeps it) and
// its data folder.
type oldInst struct {
	t        *testing.T
	dir      string
	db       *sql.DB
	backups  int // safety backups taken
	fetch    *fakeFetch
	fetchLog string // when set, each fetch is written here
}

// stopped closes the database, as a start that applies a restore finds it (see backupFixture.stopped), and gives the data folder.
func (in *oldInst) stopped() string {
	_ = in.db.Close()
	return in.dir
}

func (in *oldInst) path(rel string) string { return filepath.Join(in.dir, filepath.FromSlash(rel)) }

func (in *oldInst) put(rel string, b []byte) {
	in.t.Helper()
	if err := os.MkdirAll(filepath.Dir(in.path(rel)), 0o755); err != nil {
		in.t.Fatal(err)
	}
	if err := os.WriteFile(in.path(rel), b, 0o644); err != nil {
		in.t.Fatal(err)
	}
}

func (in *oldInst) putJSON(rel string, v any) {
	in.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		in.t.Fatal(err)
	}
	in.put(rel, b)
}

func openIn(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "hops.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// The old install's pictures.
var (
	mineIcon  = pngBytes("mine")
	strayIcon = pngBytes("stray")
	beachBg   = jpegBytes("beach")
	oldVer    = pngBytes("an older mine")
	addedPic  = pngBytes("came with the added backup")
)

// oldInstall makes an install of release: its schema and seeds, an admin, an icon of yours (a file), an icon
// at another website, its document, and a data folder with a backgrounds list, the attic, backups with their
// records, an added backup's pictures, the backup notices, and a file at the top and one in the backups
// folder that no release wrote.
func oldInstall(t *testing.T, release, docFile string, extra ...string) *oldInst {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	in := &oldInst{t: t, dir: dir, db: openIn(t, dir), fetch: &fakeFetch{}}
	execScript(t, in.db, fixtureText(t, release+".sql"))
	execScript(t, in.db, fixtureText(t, release+"-seeds.sql"))
	execScript(t, in.db, adminRow)
	execScript(t, in.db, `INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset)
VALUES ('upload-1', 'Mine', '', 'containers', '', '/icons/a.png', 0)`)
	execScript(t, in.db, `INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset)
VALUES ('upload-2', 'Outside', '', 'containers', '', 'https://ok.example.com/o.png', 0)`)
	for _, e := range extra {
		execScript(t, in.db, e)
	}
	if docFile != "" {
		raw, err := json.Marshal(rawFixture(t, docFile))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := in.db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	in.put("icons/a.png", mineIcon)
	in.put("icons/stray.png", strayIcon)
	in.put("backgrounds/b.jpg", beachBg)
	in.putJSON("backgrounds.json", map[string]any{"categories": []any{}, "images": []any{
		map[string]any{"id": "b", "name": "Beach", "url": "/backgrounds/b.jpg", "category": "uploaded", "source": "uploaded"}}})
	in.put("attic/icons/"+fingerprint(oldVer), oldVer)
	in.putJSON("attic/index.json", map[string]any{"version": 1, "names": map[string]any{
		"icons/a.png": []string{fingerprint(oldVer), fingerprint(mineIcon)}}})
	in.put("backups/"+oldStartup, anOldBackup(t, release, "startup", false))
	in.putJSON("backups/"+oldStartup+".images.json", map[string]any{"version": 1, "images": map[string]string{
		"icons/a.png": fingerprint(oldVer)}})
	in.put("backups/"+oldAdded, anOldBackup(t, release, "added", false))
	in.putJSON("backups/"+oldAdded+".images.json", map[string]any{"version": 1, "images": map[string]string{
		"icons/u.png": fingerprint(addedPic)}})
	in.put("backups/.images/"+oldAdded+"/icons/u.png", addedPic)
	in.putJSON("backups/.notices.json", map[string]any{})
	in.put("notes.txt", []byte("the admin's own note"))
	in.put("backups/readme.txt", []byte("put here by hand"))
	return in
}

// anOldBackup is a real backup file as release made one: its tables, a dashboards document, a note (so two
// differ) and extra rows, compressed when gz (the upgrade's own safety backup).
func anOldBackup(t *testing.T, release, note string, gz bool, extra ...string) []byte {
	t.Helper()
	dir := t.TempDir()
	db := openIn(t, dir)
	execScript(t, db, fixtureText(t, release+".sql"))
	execScript(t, db, fixtureText(t, release+"-seeds.sql"))
	doc, err := json.Marshal(rawFixture(t, "configdoc/testdata/v2_basic.v31.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, string(doc)); err != nil {
		t.Fatal(err)
	}
	execScript(t, db, `CREATE TABLE test_note (note TEXT)`)
	for _, e := range extra {
		execScript(t, db, e)
	}
	if _, err := db.Exec(`INSERT INTO test_note VALUES (?)`, note); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	if !gz {
		return raw
	}
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// safety is the test's safety backup: a file in the backups folder, as Task 199's makes, counted.
func (in *oldInst) safety(ctx context.Context) (string, error) {
	in.backups++
	in.put("backups/"+safetyName, anOldBackup(in.t, "v3.1.0", "the data as it was", true))
	return safetyName, nil
}

func (in *oldInst) upgrade() (*UpgradeResult, error) {
	in.t.Helper()
	return Upgrade(context.Background(), in.db, in.dir, "3.2.0", in.safety, in.fetches, oldNow)
}

// fetches is the test's fetch, each call also written to fetchLog when set (so a child process's are counted).
func (in *oldInst) fetches(ctx context.Context, address string, w io.Writer) error {
	if in.fetchLog != "" {
		f, err := os.OpenFile(in.fetchLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = f.WriteString(address + "\n")
			_ = f.Close()
		}
	}
	return in.fetch.fetch(ctx, address, w)
}

var pictureFingerprint = regexp.MustCompile(`[0-9a-f]{64}`)

// picturesAreCopies: every picture-named file in pictures/ holds the bytes its name says.
func picturesAreCopies(t *testing.T, in *oldInst) {
	t.Helper()
	files, _ := filepath.Glob(in.path("pictures/" + strings.Repeat("?", 64) + ".*"))
	for _, p := range files {
		want := strings.SplitN(filepath.Base(p), ".", 2)[0]
		if got, err := fileSHA256(p); err != nil || got != want {
			t.Errorf("%s holds %s (%v)", filepath.Base(p), got, err)
		}
	}
}

func (in *oldInst) mustUpgrade() *UpgradeResult {
	in.t.Helper()
	res, err := in.upgrade()
	if err != nil {
		var f *UpgradeFailure
		if errors.As(err, &f) {
			in.t.Fatalf("upgrade: %s\nDetails: %s", f.Plain(), f.Detail())
		}
		in.t.Fatalf("upgrade: %v", err)
	}
	return res
}

func (in *oldInst) exists(rel string) bool {
	_, err := os.Lstat(in.path(rel))
	return err == nil
}

// dumpDB is every table's definition and rows (the one-time copy's tries table aside: it is the record that
// keeps a third fetch from happening), so two states of a database can be compared.
func dumpDB(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`SELECT type, name, coalesce(sql, '') FROM sqlite_master WHERE name NOT LIKE 'sqlite\_%' ESCAPE '\'
  AND name <> ? ORDER BY type, name`, OutsideTriesTable)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	var tables []string
	for rows.Next() {
		var kind, name, def string
		if err := rows.Scan(&kind, &name, &def); err != nil {
			t.Fatal(err)
		}
		out = append(out, kind+" "+name+": "+def)
		if kind == "table" {
			tables = append(tables, name)
		}
	}
	_ = rows.Close()
	for _, name := range tables {
		r, err := db.Query(`SELECT * FROM "` + name + `" ORDER BY rowid`)
		if err != nil {
			r, err = db.Query(`SELECT * FROM "` + name + `"`) // a WITHOUT ROWID table
			if err != nil {
				t.Fatal(err)
			}
		}
		cols, _ := r.Columns()
		for r.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := r.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%s %v", name, vals))
		}
		_ = r.Close()
	}
	return strings.Join(out, "\n")
}

// dumpFolder is every file in the data folder with its fingerprint (the database's own files, the safety
// backup and pictures/ aside unless all is set).
func dumpFolder(t *testing.T, dir string, all bool) string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if !all && (strings.HasPrefix(rel, "hops.db") || rel == "backups/"+safetyName || rel == "pictures" ||
			strings.HasPrefix(rel, "pictures/")) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			out = append(out, rel+"/")
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		s := sha256.Sum256(b)
		out = append(out, rel+" "+hex.EncodeToString(s[:8]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// schemaOf is a database's tables, indexes and their definitions.
func schemaOf(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`SELECT type || ' ' || name || ': ' || coalesce(sql, '') FROM sqlite_master
  WHERE name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY type, name`)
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
	return strings.Join(out, "\n")
}

// listing is the upgrade-changes notice's lines.
func listing(t *testing.T, db *sql.DB) []string {
	t.Helper()
	var out []string
	for _, it := range listingLines(t, db) {
		out = append(out, it.Words)
	}
	return out
}

// listingLines is the upgrade-changes notice's lines as shown (worded now, from their facts).
func listingLines(t *testing.T, db *sql.DB) []NoticeItem {
	t.Helper()
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	var out []NoticeItem
	for _, n := range ns {
		if n.Kind == upgradeNoticeKind {
			out = append(out, n.Items...)
		}
	}
	return out
}

// listedWith: a line says part, and its technical side (for HOPS's log: logListed) names detail (a file, a backup:
// never in the words, R29).
func listedWith(t *testing.T, db *sql.DB, part, detail string) bool {
	t.Helper()
	for _, l := range listingLines(t, db) {
		if l.Detail != "" {
			t.Errorf("a line carries Details (fix round 22): %q", l.Detail)
		}
		if strings.Contains(l.Words, detail) {
			t.Errorf("a line names %q, which is for HOPS's log only: %q", detail, l.Words)
		}
	}
	// One fact both says part and names detail (review r22, R22-3c: never part from one fact, detail from another).
	return slices.ContainsFunc(storedChanges(t, db), func(c Change) bool {
		return strings.Contains(c.Words(), part) && strings.Contains(c.Detail(), detail)
	})
}

// storedChanges are every listing's stored lines, each a fact as written (readChanges), in order.
func storedChanges(t *testing.T, db *sql.DB) []Change {
	t.Helper()
	byNotice, err := readChanges(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, 0, len(byNotice))
	for id := range byNotice {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var out []Change
	for _, id := range ids {
		out = append(out, byNotice[id]...)
	}
	return out
}

func listed(t *testing.T, db *sql.DB, part string) bool {
	t.Helper()
	for _, l := range listing(t, db) {
		if strings.Contains(l, part) {
			return true
		}
	}
	return false
}

// checkUpgraded checks an install the upgrade converted: exactly the new schema, the facts, the listing, the
// pictures each once, the backups, the old files gone and the unknown ones left.
func checkUpgraded(t *testing.T, in *oldInst) {
	t.Helper()
	if got, want := schemaOf(t, in.db), schemaOf(t, created(t)); got != want {
		t.Fatalf("the upgraded database isn't exactly the new schema:\n%s\nwant\n%s", got, want)
	}
	f, err := ReadDataFacts(context.Background(), in.db)
	if err != nil || f.LastRunVersion != "3.2.0" || f.StatusTrackingSinceAt != oldNow {
		t.Fatalf("data_facts %+v %v", f, err)
	}
	if _, err := ReadAdmin(context.Background(), in.db); err != nil {
		t.Fatalf("admin: %v", err)
	}
	wantRows(t, in.db, `SELECT kind || ' ' || subject FROM notices WHERE kind = 'upgrade-changes'`, "upgrade-changes 3.2.0")
	if len(listing(t, in.db)) == 0 {
		t.Fatal("no listing")
	}
	// The lines are facts, worded when shown: no stored sentence. The report's own lines (round 29: what the upgrade
	// said in notices of their own before, such as the pictures it couldn't keep) are facts of a kind it words too.
	words := reportItemWords()
	for _, k := range rowsText(t, in.db, `SELECT i.kind FROM notice_items i JOIN notices n ON n.id = i.notice_id WHERE n.kind = 'upgrade-changes'`) {
		// The release the data came from: a fact its lines name (review L1); that it removed pictures: a fact its link
		// and the sign-in message say. Neither is a line.
		if words[k] == nil && k != ItemUpgradedFrom && k != ItemPicturesRemoved {
			t.Fatalf("a line stored as a sentence, or of a kind the report doesn't word: %q", k)
		}
	}
	// Every row is shown: a line of its own, or folded into the one line of those that read the same
	// (alikeAsOne; controller, 2026-12-06).
	facts, err := readChanges(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	var all []Change
	for _, cs := range facts {
		all = append(all, cs...)
	}
	if n := count(t, in.db, `SELECT count(*) FROM upgrade_changes c JOIN notices n ON n.id = c.notice_id
  WHERE n.kind = 'upgrade-changes'`); n != len(all) {
		t.Fatalf("%d rows for %d facts read back", n, len(all))
	}
	where, err := readPlaceOrder(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	ordered, _ := orderLines(all, where)
	shown := groupedLines(ordered)
	// (The report's other lines, round 29, are the notices the upgrade folded in, such as the pictures it couldn't
	// keep: not upgrade_changes rows.)
	var got []NoticeItem
	for _, l := range listingLines(t, in.db) {
		if l.Kind == "" {
			got = append(got, l)
		}
	}
	if len(got) != len(shown) {
		t.Fatalf("%d lines for %d facts, %d once those that read the same are one", len(got), len(all), len(shown))
	}
	// Merging the lines that read the same never drops a fact: the facts the shown lines stand for add up to every
	// fact stored (review r22, R22-3b).
	standFor := 0
	for _, it := range shown {
		standFor += it.facts
	}
	if standFor != len(all) {
		t.Fatalf("the shown lines stand for %d facts, %d are stored", standFor, len(all))
	}
	// No two lines read the same (review 3.6c list fixes, M1: lines about one thing and lines about several are
	// worded apart), and no line carries Details: every fact is stored (above), and written to HOPS's log when it was
	// made (fix round 22; TestEachListedLineIsLoggedWithItsDetail).
	distinct := map[string]bool{}
	for _, it := range shown {
		k := it.Words + "|" + strconv.FormatInt(it.BackupAt, 10)
		if distinct[k] {
			t.Fatalf("two lines read the same: %q", it.Words)
		}
		distinct[k] = true
		if it.Detail != "" {
			t.Fatalf("a line carries Details: %q", it.Detail)
		}
	}
	// The pictures: each once, each row with its file, each file with its row.
	for _, p := range [][]byte{mineIcon, beachBg, oldVer, addedPic, pngBytes("https://ok.example.com/o.png"), strayIcon} {
		if n := count(t, in.db, `SELECT count(*) FROM picture_files WHERE sha256 = ?`, fingerprint(p)); n != 1 {
			t.Errorf("%d rows for the picture %q", n, p)
		}
	}
	rows, err := in.db.Query(`SELECT sha256 FROM picture_files`)
	if err != nil {
		t.Fatal(err)
	}
	var shas []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		shas = append(shas, s)
	}
	_ = rows.Close()
	files, _ := filepath.Glob(in.path("pictures/" + strings.Repeat("?", 64) + ".*"))
	if len(files) != len(shas) {
		t.Errorf("%d picture rows, %d picture files in pictures/", len(shas), len(files))
	}
	picturesAreCopies(t, in)
	// No line names a file of the data folder by its path, or a fingerprint (Details may). (An old picture's own
	// address, as the old data wrote it, is how a line names that picture.)
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, "attic/") || strings.Contains(l, ".images") || pictureFingerprint.MatchString(l) {
			t.Errorf("a line names a path or a fingerprint: %q", l)
		}
	}
	for _, s := range shas {
		m, _ := filepath.Glob(in.path("pictures/" + s + ".*"))
		if len(m) != 1 {
			t.Errorf("picture %s: files %v", s, m)
			continue
		}
		if got, err := fileSHA256(m[0]); err != nil || got != s {
			t.Errorf("picture %s holds %s (%v)", s, got, err)
		}
	}
	// The backups: the safety backup pinned, before the upgrade to its release, needing every picture.
	wantRows(t, in.db, `SELECT file_name || ' ' || reason || ' ' || coalesce(upgrade_to, '-') || ' ' || pinned FROM backups ORDER BY file_name`,
		oldStartup+" startup - 0", oldAdded+" added - 1", safetyName+" before-upgrade 3.2.0 1")
	if n := count(t, in.db, `SELECT count(*) FROM backup_set_pictures p JOIN backups b ON b.picture_set_id = p.set_id WHERE b.file_name = ?`, safetyName); n != len(shas) {
		t.Errorf("the safety backup needs %d pictures, want every one (%d)", n, len(shas))
	}
	// The old files gone, exactly as the listing promised; the unknown ones left where they were.
	for _, gone := range []string{"backgrounds.json", "icons", "backgrounds", "attic", "backups/.notices.json",
		"backups/.images", "backups/" + oldStartup + ".images.json", "backups/" + oldAdded + ".images.json"} {
		if in.exists(gone) {
			t.Errorf("%s is still there", gone)
		}
	}
	for _, kept := range []string{"notes.txt", "backups/readme.txt", "backups/" + oldStartup, "backups/" + oldAdded,
		"backups/" + safetyName, "hops.db"} {
		if !in.exists(kept) {
			t.Errorf("%s is gone", kept)
		}
	}
	if !listedWith(t, in.db, `HOPS's data folder: a file in HOPS's data folder isn't one HOPS knows`, "notes.txt") ||
		!listedWith(t, in.db, `HOPS's data folder: a file in the backups folder isn't one HOPS knows`, "readme.txt") {
		t.Errorf("the unknown files aren't listed: %q", listing(t, in.db))
	}
	if m, _ := filepath.Glob(in.path(outsideTempPrefix + "*")); len(m) != 0 {
		t.Errorf("copies left: %v", m)
	}
	var broken int
	if err := in.db.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&broken); err != nil || broken != 0 {
		t.Errorf("%d broken keys (%v)", broken, err)
	}
	// Every dashboard reads back whole from its rows.
	ids, err := in.db.Query(`SELECT id FROM dashboards ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}
	var dash []string
	for ids.Next() {
		var id string
		if err := ids.Scan(&id); err != nil {
			t.Fatal(err)
		}
		dash = append(dash, id)
	}
	_ = ids.Close()
	for _, id := range dash {
		if _, err := Assemble(context.Background(), in.db, id); err != nil {
			t.Errorf("dashboard %s doesn't read back: %v", id, err)
		}
	}
}

// Each released form, end to end: converted after one safety backup, exactly the new schema, every line
// listed, the old files gone as promised, the unknown ones left; a second start does nothing at all.
func TestUpgradeEachRelease(t *testing.T) {
	testClock(t)
	for _, r := range upgradeReleases {
		t.Run(r.file, func(t *testing.T) {
			in := oldInstall(t, r.file, r.doc)
			res := in.mustUpgrade()
			if res.Form != string(r.form) || !res.Converted || res.Listed == 0 || !res.SpaceGivenBack || res.NotRecorded != nil {
				t.Fatalf("%+v", res)
			}
			if in.backups != 1 {
				t.Fatalf("%d safety backups", in.backups)
			}
			checkUpgraded(t, in)
			if n := count(t, in.db, `SELECT count(*) FROM dashboards`); n == 0 {
				t.Fatal("no dashboards")
			}
			// stray.png, which no list named and nothing used, is one of yours the release kept with no icons-list entry:
			// it is in Uploads under its file's name (controller ruling 2026-12-15: orphan icon files go to Uploads).
			wantRows(t, in.db, `SELECT name || ' ' || added_by FROM icons WHERE builtin_key IS NULL ORDER BY name`,
				"Mine upload", "Outside address", "stray upload")
			wantRows(t, in.db, `SELECT c.builtin_key FROM icons i JOIN icon_categories c ON c.id = i.category_id WHERE i.picture_sha256 = '`+
				fingerprint(strayIcon)+`'`, "uploads")
			calls := in.fetch.calls.Load()

			// A second start: nothing done, nothing changed, nothing fetched, no backup.
			db, folder := dumpDB(t, in.db), dumpFolder(t, in.dir, true)
			again, err := in.upgrade()
			if err != nil || again.Form != FormNew || again.Converted {
				t.Fatalf("second start: %+v %v", again, err)
			}
			if dumpDB(t, in.db) != db || dumpFolder(t, in.dir, true) != folder {
				t.Fatal("the second start changed something")
			}
			if in.backups != 1 || in.fetch.calls.Load() != calls {
				t.Fatalf("second start: %d backups, %d fetches (was %d)", in.backups, in.fetch.calls.Load(), calls)
			}
		})
	}
}

// Task 172 (R3.5 MUST): an upgrade that moves 3.0/3.1's three backup settings to one number records when, in the
// same transaction, so the first automatic clean-up waits a day after it; data with no older backup settings (a
// new install, HOPS 2) records nothing, so its clean-ups don't wait.
func TestUpgradeRecordsTheFirstCleanUpsWait(t *testing.T) {
	testClock(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.mustUpgrade()
	until, err := FirstCleanupWaitUntil(ctx, in.db)
	at, done, derr := DoneOnce(ctx, in.db, onceFirstCleanupWait)
	if err != nil || derr != nil || !done || until != at+FirstCleanupWait || FirstCleanupWait != 24*3600*1000 {
		t.Fatalf("until %d, done %v at %d: %v %v", until, done, at, err, derr)
	}
	if !listed(t, in.db, "Backups: HOPS keeps your newest 10 backups, plus every one you pin, as before. HOPS 3.2.0 sets this with one "+
		"setting, where 3.1.0 had several. Nothing to do.") {
		t.Fatalf("the move isn't a line of the list: %q", listing(t, in.db))
	}
	none := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json", `DELETE FROM app_settings WHERE key LIKE 'backup.%'`)
	none.mustUpgrade()
	if until, err := FirstCleanupWaitUntil(ctx, none.db); err != nil || until != 0 {
		t.Fatalf("no older backup settings: waits until %d (%v)", until, err)
	}
	if until, err := FirstCleanupWaitUntil(ctx, created(t)); err != nil || until != 0 {
		t.Fatalf("a new install: waits until %d (%v)", until, err)
	}
}

// Old data with no admin HOPS can keep: the upgrade makes the fresh install's admin, in the same transaction,
// and says so (F7d).
func TestUpgradeMakesTheFreshAdmin(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json", `DELETE FROM users`)
	in.mustUpgrade()
	a, err := ReadAdmin(context.Background(), in.db)
	if err != nil || a.Username != "admin" || !a.MustChangePassword || a.PasswordHash == "" {
		t.Fatalf("%+v %v", a, err)
	}
	if !listed(t, in.db, "To sign in from now on: use the password you chose") || listed(t, in.db, "admin account was empty") ||
		listed(t, in.db, "of the admin account") {
		t.Fatalf("one fact, one line: %q", listing(t, in.db))
	}
}

// The safety backup fails: nothing is converted, nothing fetched, nothing changed, and the words say so and
// what to do (tenet 9: "if that backup fails, the conversion is refused rather than attempted").
func TestUpgradeSafetyBackupFails(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	db, folder := dumpDB(t, in.db), dumpFolder(t, in.dir, true)
	_, err := Upgrade(context.Background(), in.db, in.dir, "3.2.0", func(context.Context) (string, error) {
		return "", errors.New("no room on the disk")
	}, in.fetch.fetch, oldNow)
	var f *UpgradeFailure
	if !errors.As(err, &f) || f.Kind != UpgradeFailBackup || f.BackupHolds {
		t.Fatalf("%#v", err)
	}
	if p := f.Plain(); !strings.Contains(p, "couldn't make the backup before the upgrade, so it didn't change your data") ||
		!strings.Contains(p, "put that right, then start HOPS again") || strings.Contains(p, "A copy of your data") {
		t.Fatalf("%q", p)
	}
	if !strings.Contains(f.Detail(), "no room on the disk") {
		t.Fatalf("%q", f.Detail())
	}
	if dumpDB(t, in.db) != db || dumpFolder(t, in.dir, true) != folder || in.fetch.calls.Load() != 0 {
		t.Fatal("something changed, or was fetched, with no safety backup")
	}
	// No backup given at all is the same refusal.
	if _, err := Upgrade(context.Background(), in.db, in.dir, "3.2.0", nil, in.fetch.fetch, oldNow); !errors.As(err, &f) || f.Kind != UpgradeFailBackup {
		t.Fatalf("%v", err)
	}
	// The safety backup said it was made, but it isn't in the backups folder, or it is an empty file: refused, and
	// no copy is claimed (review 1, #3, #5d).
	const gone = "HOPS made the backup before the upgrade, but it isn't in its backups folder (or it is empty), so HOPS " +
		"didn't change your data. Start HOPS again: it makes the backup again. If this keeps happening, check that HOPS " +
		"is allowed to use its data folder and that the disk it is on is working"
	const empty = "hops-backup-2026-11-29_00-00-00Z_pre-upgrade-to-3.2.0.db.gz"
	for name, file := range map[string]string{"missing": "hops-backup-nowhere.db", "empty": empty} {
		_, err = Upgrade(context.Background(), in.db, in.dir, "3.2.0", func(context.Context) (string, error) {
			if name == "empty" {
				in.put("backups/"+empty, nil)
			}
			return file, nil
		}, in.fetch.fetch, oldNow)
		if !errors.As(err, &f) || f.Kind != UpgradeFailBackup || f.BackupHolds || f.Plain() != gone {
			t.Fatalf("%s: %v", name, err)
		}
		_ = os.Remove(in.path("backups/" + empty))
	}
	if dumpDB(t, in.db) != db {
		t.Fatal("changed")
	}
}

// A newer HOPS's data, or a form HOPS doesn't know, is refused before anything: no backup, nothing changed.
func TestUpgradeRefusesNewerData(t *testing.T) {
	for name, doc := range map[string]string{
		"schema":  `{"schemaVersion": 4, "dashboards": []}`,
		"layout":  `{"schemaVersion": 3, "layoutVersion": 9, "dashboards": []}`,
		"corrupt": `{"schemaVersion": 3, "dashbo`,
	} {
		t.Run(name, func(t *testing.T) {
			in := oldInstall(t, "v3.1.0", "")
			if _, err := in.db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, doc); err != nil {
				t.Fatal(err)
			}
			db, folder := dumpDB(t, in.db), dumpFolder(t, in.dir, true)
			_, err := in.upgrade()
			var f *UpgradeFailure
			if !errors.As(err, &f) || f.BackupHolds {
				t.Fatalf("%v", err)
			}
			want := UpgradeFailNewer
			if name == "corrupt" {
				want = UpgradeFailUnreadable
			}
			if f.Kind != want || f.Plain() == "" || !strings.Contains(f.Plain(), "didn't change") {
				t.Fatalf("%+v: %q", f, f.Plain())
			}
			if in.backups != 0 || in.fetch.calls.Load() != 0 || dumpDB(t, in.db) != db || dumpFolder(t, in.dir, true) != folder {
				t.Fatal("something was done to data HOPS refused")
			}
		})
	}
	// What a 3.2 development build left (R22, owner 2026-12-08: never handle the unreleased 3.2 shapes):
	// the old tables with a dashboards document already in this HOPS's layout. No release wrote it, so it meets the
	// same refusal as a newer HOPS's data, in the same words, and nothing in the data folder is touched.
	t.Run("3.2 development build", func(t *testing.T) {
		in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_full_fields.json")
		if v, ok := configdoc.LayoutVersionOf(rawFixture(t, "configdoc/testdata/v3_full_fields.json")); !ok || v != configdoc.LayoutVersion {
			t.Fatalf("test set-up: the fixture is at layout %v, want this HOPS's %d", v, configdoc.LayoutVersion)
		}
		db, folder := dumpDB(t, in.db), dumpFolder(t, in.dir, true)
		_, err := in.upgrade()
		var f *UpgradeFailure
		if !errors.As(err, &f) || f.Kind != UpgradeFailNewer || f.BackupHolds {
			t.Fatalf("%v", err)
		}
		const words = "This data was last used by a HOPS this one doesn't know (perhaps a newer one), so HOPS didn't " +
			"change it. Start the HOPS that last used this data again"
		if f.Plain() != words || f.Detail() != fmt.Sprintf("layoutVersion %d", configdoc.LayoutVersion) {
			t.Fatalf("%q (%q)", f.Plain(), f.Detail())
		}
		if in.backups != 0 || in.fetch.calls.Load() != 0 || dumpDB(t, in.db) != db || dumpFolder(t, in.dir, true) != folder {
			t.Fatal("something was done to data HOPS refused")
		}
	})
	// New tables without their facts: no HOPS writes that.
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json", `CREATE TABLE dashboards (id TEXT)`)
	if _, err := in.upgrade(); err == nil || in.backups != 0 {
		t.Fatalf("%v, %d backups", err, in.backups)
	}
	// A database with no tables at all is a fresh install: nothing to convert, nothing done.
	empty := openIn(t, t.TempDir())
	res, err := Upgrade(context.Background(), empty, t.TempDir(), "3.2.0", nil, nil, oldNow)
	if err != nil || res.Form != FormEmpty || res.Converted {
		t.Fatalf("%+v %v", res, err)
	}
}

// A stop (a failure, or a power cut) at each step: afterwards the database is wholly old or wholly new, never a
// mix; the next start completes; the outside pictures are never fetched a third time.
func TestUpgradeStopAtEachStep(t *testing.T) {
	testClock(t)
	before := []string{stepFound, stepBackedUp, stepRead, stepCopied, stepReplaced, stepSaved, stepWritten}
	after := []string{stepCommit, stepChecked, stepRemoved, stepVacuumed}
	for _, step := range append(append([]string(nil), before...), after...) {
		t.Run(step, func(t *testing.T) {
			in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
			db, folder := dumpDB(t, in.db), dumpFolder(t, in.dir, false)
			upgradeStepForTest = func(s string, _ querier) error {
				if s == step {
					return errors.New("stopped at " + s)
				}
				return nil
			}
			res, err := in.upgrade()
			upgradeStepForTest = nil
			isBefore := !strings.Contains(strings.Join(after, " "), step)
			if isBefore {
				var f *UpgradeFailure
				if !errors.As(err, &f) || f.Kind != UpgradeFailConvert {
					t.Fatalf("%v", err)
				}
				// The words claim a copy only once the backup is found in the backups folder (review 1, #3).
				if f.BackupHolds != (step != stepFound && step != stepBackedUp) {
					t.Fatalf("backup holds %v at %s", f.BackupHolds, step)
				}
				// Wholly old: every table and row as it was (the tries record aside), every old file in place, no
				// pictures folder left.
				if dumpDB(t, in.db) != db {
					t.Fatal("the database isn't the old one")
				}
				if dumpFolder(t, in.dir, false) != folder {
					t.Fatal("the data folder changed")
				}
				picturesAreCopies(t, in) // what this try copied stays, each under its own fingerprint
			} else {
				if err != nil || !res.Converted {
					t.Fatalf("%+v %v", res, err)
				}
				if _, err := ReadDataFacts(context.Background(), in.db); err != nil {
					t.Fatalf("not wholly new: %v", err)
				}
			}
			// The next start completes (or, after the commit, has nothing to do).
			res, err = in.upgrade()
			if err != nil {
				t.Fatalf("the next start: %v", err)
			}
			if isBefore {
				if !res.Converted {
					t.Fatalf("%+v", res)
				}
				checkUpgraded(t, in)
			} else {
				if res.Form != FormNew || res.Converted || res.NotRecorded != nil {
					t.Fatalf("%+v", res)
				}
				// The start stopped after the commit: this start finishes removing the old files, exactly as
				// listed, and leaves the unknown ones.
				if oldFilesThere(in.dir) || !in.exists("notes.txt") || !in.exists("backups/readme.txt") {
					t.Fatalf("not tidied:\n%s", dumpFolder(t, in.dir, true))
				}
				checkUpgraded(t, in)
			}
			// One outside picture: fetched once, or twice when the first try's result wasn't saved; never more.
			if n := in.fetch.calls.Load(); n > 2 {
				t.Fatalf("%d fetches", n)
			}
		})
	}
}

// A third start after two stopped tries never fetches: the outside picture is removed and listed.
func TestUpgradeNeverAThirdFetch(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stepWritten {
			return errors.New("stopped")
		}
		return nil
	}
	for range 2 {
		if _, err := in.upgrade(); err == nil {
			t.Fatal("not stopped")
		}
	}
	upgradeStepForTest = nil
	if in.fetch.calls.Load() != 2 {
		t.Fatalf("%d fetches after two tries", in.fetch.calls.Load())
	}
	in.mustUpgrade()
	if in.fetch.calls.Load() != 2 {
		t.Fatalf("a third try fetched (%d)", in.fetch.calls.Load())
	}
	// "stray": the install's icon file with no icons-list entry, in Uploads (orphan icon files go to Uploads).
	wantRows(t, in.db, `SELECT name FROM icons WHERE builtin_key IS NULL ORDER BY name`, "Mine", "stray")
	if !listed(t, in.db, `Icons: your icon "Outside" was a picture from a website, and HOPS couldn't copy it`) {
		t.Fatalf("%q", listing(t, in.db))
	}
}

// copyInBackups is what a failed upgrade to 3.2.0 says of its safety backup.
const copyInBackups = "A copy of your data from before the upgrade is in the backups folder in HOPS's data folder: the file whose name " +
	"ends in _pre-upgrade-to-3.2.0.db.gz"

// Task 9.07: an old backup HOPS isn't allowed to read stops the upgrade in its own words, naming the file and what to do
// about it, never as data that couldn't be saved; and it asks for no report.
func TestAnOldBackupThatCantBeReadIsNamed(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	db := dumpDB(t, in.db)
	upgradeStepForTest = func(s string, _ querier) error {
		if s != stepCopied {
			return nil
		}
		// Opening it fails whoever runs the test (a file's permissions don't stop root).
		if err := os.Remove(in.path("backups/" + oldAdded)); err != nil {
			return err
		}
		return os.Symlink(in.path("nowhere"), in.path("backups/"+oldAdded))
	}
	_, err := in.upgrade()
	upgradeStepForTest = nil
	var f *UpgradeFailure
	if !errors.As(err, &f) || f.Kind != UpgradeFailConvert {
		t.Fatalf("%v", err)
	}
	const what = "The upgrade stopped and changed nothing, so HOPS keeps your data as it was: HOPS couldn't read the backup \"" +
		oldAdded + "\" in its backups folder. " + copyInBackups
	const todo = "Check that the account HOPS runs as is allowed to read that backup, or move it out of the backups folder, then start HOPS again"
	if f.What != what || f.ToDo != todo || f.AsksForReport() || !strings.Contains(f.Detail(), oldAdded) {
		t.Errorf("\n got %q\n     %q (%s)\nwant %q\n     %q", f.What, f.ToDo, f.Detail(), what, todo)
	}
	if dumpDB(t, in.db) != db {
		t.Fatal("not wholly old")
	}
	// Moved out of the folder, as it says: the next start upgrades.
	if err := os.Remove(in.path("backups/" + oldAdded)); err != nil {
		t.Fatal(err)
	}
	if res := in.mustUpgrade(); !res.Converted {
		t.Fatalf("%+v", res)
	}
}

// A failure seen only at the outer commit says what it is: the converted data couldn't be saved, never
// "couldn't add the picture" (phase 2.1 review).
func TestUpgradeCommitFailureWords(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	db := dumpDB(t, in.db)
	upgradeStepForTest = func(s string, q querier) error {
		if s == stepWritten {
			// A broken key the commit itself refuses (the keys are checked at the end of the transaction).
			_, err := q.ExecContext(context.Background(), `INSERT INTO backup_set_pictures (set_id, picture_sha256) VALUES (999999, 'none')`)
			return err
		}
		return nil
	}
	_, err := in.upgrade()
	upgradeStepForTest = nil
	var f *UpgradeFailure
	if !errors.As(err, &f) || f.Kind != UpgradeFailConvert || !f.BackupHolds {
		t.Fatalf("%v", err)
	}
	if p := f.Plain(); strings.Contains(p, "picture") || !strings.Contains(p, "couldn't save the converted data") {
		t.Fatalf("%q", p)
	}
	// Where the copy is, by its file (Settings isn't open, and the HOPS before lists only .db files): in What, which the
	// can't-start page shows, and once in the log's words (Task 9.07).
	if !strings.HasSuffix(f.What, ". "+copyInBackups) || strings.Count(f.Plain(), copyInBackups) != 1 || strings.Contains(f.Plain(), "Settings ›") {
		t.Fatalf("what the page says: %q\nthe log: %q", f.What, f.Plain())
	}
	if found, _ := filepath.Glob(in.path("backups/*_pre-upgrade-to-3.2.0.db.gz")); len(found) != 1 {
		t.Fatalf("the files named so: %q", found)
	}
	if dumpDB(t, in.db) != db {
		t.Fatal("not wholly old")
	}
}

// After the commit, an old file that can't be removed: HOPS runs on the new data, the file is listed for the
// admin (a line of the listing, not only a log), and it is never read again.
func TestUpgradeOldFileNotRemoved(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	locked := in.path("attic/icons/" + fingerprint(oldVer))
	removeForTest = func(p string) error {
		if p == locked || p == filepath.Dir(locked) {
			return &fs.PathError{Op: "remove", Path: p, Err: fs.ErrPermission}
		}
		return os.Remove(p)
	}
	t.Cleanup(func() { removeForTest = nil })
	res := in.mustUpgrade()
	if !res.Converted || res.NotRecorded != nil {
		t.Fatalf("%+v", res)
	}
	if !listed(t, in.db, `HOPS couldn't delete a file in the folder of deleted pictures HOPS kept for backups after the upgrade`) {
		t.Fatalf("not listed: %q", listing(t, in.db))
	}
	// The whole file and why are the line's technical side (HOPS's log), never on screen (fix round 22).
	var details int
	for _, c := range storedChanges(t, in.db) {
		if strings.HasPrefix(c.Detail(), "attic/icons/"+fingerprint(oldVer)+": ") {
			details++
		}
	}
	if details != 1 {
		t.Fatalf("the technical side doesn't name the whole file and why (%d)", details)
	}
	if !in.exists("attic/icons/"+fingerprint(oldVer)) || in.exists("icons") || in.exists("attic/index.json") {
		t.Fatal("removed the wrong things")
	}
	// Never read again: the next start is the new form, doing nothing.
	if again, err := in.upgrade(); err != nil || again.Form != FormNew || again.Converted {
		t.Fatalf("%+v %v", again, err)
	}
}

// After the commit, a planned copy whose file is missing or changed: its old file is kept, nothing of it is
// removed, and it is listed; everything else goes.
func TestUpgradeCopyMissingKeepsTheOldFile(t *testing.T) {
	testClock(t)
	for _, how := range []string{"missing", "changed"} {
		t.Run(how, func(t *testing.T) {
			in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
			copyOf := in.path("pictures/" + fingerprint(mineIcon) + ".png")
			upgradeStepForTest = func(s string, _ querier) error {
				if s == stepCommit {
					if how == "missing" {
						return os.Remove(copyOf)
					}
					return os.WriteFile(copyOf, pngBytes("something else"), 0o644)
				}
				return nil
			}
			res := in.mustUpgrade()
			upgradeStepForTest = nil
			if !res.Converted || res.NotRecorded != nil {
				t.Fatalf("%+v", res)
			}
			if !in.exists("icons/a.png") || in.exists("icons/stray.png") || in.exists("backgrounds") || in.exists("attic") {
				t.Fatalf("removed the wrong things:\n%s", dumpFolder(t, in.dir, true))
			}
			state := map[string]string{"missing": "is missing", "changed": "is damaged"}[how]
			if !listedWith(t, in.db, `HOPS's data folder: HOPS's own copy of a file in HOPS's old icons folder `+state+
				`, so HOPS kept the old file where it was. Anything using that icon shows its plain icon. `+
				`To get it back:`, "a.png") {
				t.Fatalf("%q", listing(t, in.db))
			}
		})
	}
}

// Disk full at VACUUM: skipped, said, and HOPS runs on the new data as normal.
func TestUpgradeVacuumDiskFull(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	vacuumForTest = func() error { return errors.New("database or disk is full (13)") }
	t.Cleanup(func() { vacuumForTest = nil })
	res := in.mustUpgrade()
	if res.SpaceGivenBack || !res.Converted {
		t.Fatalf("%+v", res)
	}
	if !listed(t, in.db, "HOPS's data folder: the disk HOPS keeps its data on hadn't room for HOPS to give back the space its old data took") {
		t.Fatalf("%q", listing(t, in.db))
	}
	checkUpgraded(t, in)
}

// Every start on the new form removes the one-time copy's leftover temporary files, and says when one can't be
// removed (review 2, N3).
func TestUpgradeNewFormRemovesCopyLeftovers(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.mustUpgrade()
	in.put(outsideTempPrefix+"123", pngBytes("half"))
	in.put(outsideTempPrefix+"456/inside", []byte("x")) // a folder, which can't be removed as a file
	res, err := in.upgrade()
	if err != nil || res.Form != FormNew || res.NotRecorded != nil {
		t.Fatalf("%+v %v", res, err)
	}
	if in.exists(outsideTempPrefix + "123") {
		t.Fatal("a leftover copy is still there")
	}
	ns, err := ListNotices(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, n := range ns {
		if n.Kind == filesNotRemovedKind {
			found = len(n.Items) == 1 && strings.Contains(n.Items[0].Words, `HOPS couldn't remove a temporary copy of a picture `+
				`it made when it last stopped while copying in pictures from websites`) && n.Items[0].Detail == "" &&
				strings.Contains(n.Words, "couldn't finish tidying up some old files")
		}
	}
	if !found || !slices.ContainsFunc(storedChanges(t, in.db), func(c Change) bool { return strings.HasPrefix(c.Detail(), outsideTempPrefix+"456: ") }) {
		t.Fatalf("not said: %+v", ns)
	}
	// Its own kind, with true words for a copy made at this start too (batch-2 review W9).
	if w := (Change{Kind: ChangeCopyNotRemoved, Old: outsideTempPrefix + "9", Reason: reasonThisStart}).Words(); !strings.Contains(w,
		"it made at this start, while copying in the pictures your old data had from websites") || strings.Contains(w, "stopped") {
		t.Fatalf("%q", w)
	}
}

// The safety backup a stopped start took before is read too (this release's own form: UTC, compressed), so a
// re-run never leaves it off Settings › Backups.
func TestUpgradeKeepsAnEarlierSafetyBackup(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	const earlier = "hops-backup-2026-11-28_23-00-00Z_pre-upgrade-to-3.2.0.db.gz"
	in.put("backups/"+earlier, anOldBackup(t, "v3.1.0", "an earlier try", true))
	in.mustUpgrade()
	wantRows(t, in.db, `SELECT reason || ' ' || upgrade_to || ' ' || pinned || ' ' || made_at FROM backups WHERE file_name = '`+earlier+`'`,
		fmt.Sprintf("before-upgrade 3.2.0 1 %d", oldNow-3600000))
	if listed(t, in.db, earlier) {
		t.Fatalf("listed as unknown: %q", listing(t, in.db))
	}
}

// killChild marks the child process the kill test stops at a step (process env for the test only, never a
// setting): its value is "<step> <data folder>".
const killChild = "HOPS_STORE_UPGRADE_KILL_CHILD"

// A process killed at each step (no deferred clean-up, no rollback, SQLite's journal left as it is): when the
// next start opens the database it is wholly old or wholly new, never a mix, and the start completes.
func TestUpgradeKilledAtEachStep(t *testing.T) {
	if v := os.Getenv(killChild); v != "" {
		step, dir, _ := strings.Cut(v, " ")
		in := &oldInst{t: t, dir: dir, db: openIn(t, dir), fetch: &fakeFetch{}, fetchLog: filepath.Join(filepath.Dir(dir), "fetches")}
		testClock(t)
		upgradeStepForTest = func(s string, _ querier) error {
			if s == step {
				os.Exit(7) // killed: nothing after this runs
			}
			return nil
		}
		_, err := in.upgrade()
		t.Fatalf("the upgrade went past %s: %v", step, err)
		return
	}
	testClock(t)
	for _, step := range []string{stepBackedUp, stepCopied, stepReplaced, stepWritten, stepCommit, stepChecked} {
		t.Run(step, func(t *testing.T) {
			in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
			db := dumpDB(t, in.db)
			if err := in.db.Close(); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestUpgradeKilledAtEachStep$", "-test.count=1")
			// The child is killed, so its own clean-up never runs: its temp folders go inside this test's, which
			// this test's clean-up removes (the last TMPDIR in Env is the one used).
			cmd.Env = append(os.Environ(), killChild+"="+step+" "+in.dir, "TMPDIR="+t.TempDir())
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 7 {
				t.Fatalf("the child wasn't killed at %s: %v\n%s", step, err, out)
			}
			in.db = openIn(t, in.dir)
			_, newErr := ReadDataFacts(context.Background(), in.db)
			isNew := newErr == nil
			if wantNew := step == stepCommit || step == stepChecked; isNew != wantNew {
				t.Fatalf("killed at %s: new %v (%v)", step, isNew, newErr)
			}
			if !isNew && dumpDB(t, in.db) != db {
				t.Fatal("not wholly old")
			}
			in.fetchLog = filepath.Join(filepath.Dir(in.dir), "fetches")
			res := in.mustUpgrade()
			// The child's fetches and this start's together: never more than two (one try, one retry).
			logged, _ := os.ReadFile(in.fetchLog)
			if n := strings.Count(string(logged), "\n"); res.Converted == isNew || n > 2 {
				t.Fatalf("%+v, %d fetches across both processes", res, n)
			}
			checkUpgraded(t, in)
		})
	}
}

// Once the upgrade's own tidy has run to its end, a later start never touches a folder of an old name made
// afterwards (an icons folder put there by hand, say).
func TestUpgradeLaterStartsLeaveNewFoldersAlone(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.mustUpgrade()
	in.put("icons/mine-later.png", pngBytes("put here later"))
	in.put("backgrounds.json", []byte("{}"))
	if res, err := in.upgrade(); err != nil || res.Form != FormNew || res.NotRecorded != nil {
		t.Fatalf("%+v %v", res, err)
	}
	if !in.exists("icons/mine-later.png") || !in.exists("backgrounds.json") {
		t.Fatal("a later start removed files made after the upgrade")
	}
}

// A start stopped after the old files went but before VACUUM: the next start gives the space back (once), with
// the same disk-room rule, said when the disk hasn't room.
func TestUpgradeResumeGivesTheSpaceBack(t *testing.T) {
	testClock(t)
	for _, full := range []bool{false, true} {
		t.Run(map[bool]string{false: "room", true: "disk-full"}[full], func(t *testing.T) {
			in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
			vacuums := 0
			vacuumForTest = func() error {
				vacuums++
				if full {
					return errors.New("database or disk is full (13)")
				}
				_, err := in.db.Exec(`VACUUM`)
				return err
			}
			t.Cleanup(func() { vacuumForTest = nil })
			upgradeStepForTest = func(s string, _ querier) error {
				if s == stepRemoved {
					return errors.New("stopped")
				}
				return nil
			}
			res := in.mustUpgrade()
			upgradeStepForTest = nil
			if !res.Converted || vacuums != 0 || oldFilesThere(in.dir) {
				t.Fatalf("%+v, %d vacuums", res, vacuums)
			}
			if _, done, _ := DoneOnce(context.Background(), in.db, onceOldFilesTidied); done {
				t.Fatal("the tidy is recorded as done before the space was given back")
			}
			if again, err := in.upgrade(); err != nil || again.Form != FormNew || again.NotRecorded != nil {
				t.Fatalf("%+v %v", again, err)
			}
			if vacuums != 1 {
				t.Fatalf("%d vacuums at the next start", vacuums)
			}
			ns, err := ListNotices(context.Background(), in.db)
			if err != nil {
				t.Fatal(err)
			}
			said := false
			for _, n := range ns {
				for _, it := range n.Items {
					if n.Kind == filesNotRemovedKind && strings.Contains(it.Words, "hadn't room for HOPS to give back the space") {
						said = true
					}
				}
			}
			if said != full {
				t.Fatalf("disk full %v, said %v: %+v", full, said, ns)
			}
			if _, err := in.upgrade(); err != nil || vacuums != 1 {
				t.Fatalf("a third start vacuumed again (%d) %v", vacuums, err)
			}
		})
	}
}

// Review 1, #1 (controller): pictures/ is never removed. A file of the admin's own there is listed by name and
// left where it is; a copy an earlier try left (its bytes match its name) is used again; a file under a
// picture's name whose bytes aren't that picture's is written again by the door (review 1, #5a).
func TestUpgradeLeavesTheAdminsPicturesFolderAlone(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.put("pictures/holiday.jpg", jpegBytes("the admin's own holiday"))
	in.put("pictures/"+fingerprint(beachBg)+".jpg", beachBg)               // an earlier try's copy
	in.put("pictures/"+fingerprint(mineIcon)+".png", pngBytes("not mine")) // damaged
	in.mustUpgrade()
	if got := mustRead(t, in.dir, "pictures/holiday.jpg"); string(got) != string(jpegBytes("the admin's own holiday")) {
		t.Fatal("the admin's file changed")
	}
	if !listedWith(t, in.db, `HOPS's data folder: a file in the pictures folder isn't one HOPS knows, so HOPS doesn't use it; HOPS left it where it is`, "holiday.jpg") {
		t.Fatalf("%q", listing(t, in.db))
	}
	if got := mustRead(t, in.dir, "pictures/"+fingerprint(mineIcon)+".png"); string(got) != string(mineIcon) {
		t.Fatal("a damaged copy was trusted by its name")
	}
	if listed(t, in.db, "is damaged") {
		t.Fatalf("the damaged copy wasn't written again: %q", listing(t, in.db))
	}
	checkUpgraded(t, in)
}

// Review 1, #2: the release number is checked first, before any backup or change; a dev build's is fine.
func TestUpgradeNeedsAReleaseNumber(t *testing.T) {
	for _, v := range []string{"", "not a version"} {
		in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
		db, folder := dumpDB(t, in.db), dumpFolder(t, in.dir, true)
		_, err := Upgrade(context.Background(), in.db, in.dir, v, in.safety, in.fetches, oldNow)
		var f *UpgradeFailure
		if !errors.As(err, &f) || f.Kind != UpgradeFailVersion || f.BackupHolds ||
			f.Plain() != "This HOPS doesn't know its own version, so it didn't change your data. Install a release of HOPS "+
				"(from \"https://github.com/weaversgrainthorpe/HOPS/releases\"), then start it again" ||
			!strings.Contains(f.Detail(), fmt.Sprintf("%q", v)) {
			t.Fatalf("%q: %v", v, err)
		}
		if in.backups != 0 || dumpDB(t, in.db) != db || dumpFolder(t, in.dir, true) != folder {
			t.Fatalf("%q: something was done", v)
		}
	}
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	testClock(t)
	if _, err := Upgrade(context.Background(), in.db, in.dir, "3.2.0-dev.4", in.safety, in.fetches, oldNow); err != nil {
		t.Fatal(err)
	}
	wantRows(t, in.db, `SELECT last_run_version FROM data_facts`, "3.2.0-dev.4")
	wantRows(t, in.db, `SELECT subject FROM notices WHERE kind = 'upgrade-changes'`, "3.2.0")
}

// Review 1, #5b, #5c: the conversion's own check and the key check each stop an upgrade that would lose or break
// something, said as what it is, never as the commit's failure.
func TestUpgradeChecksStopABadConversion(t *testing.T) {
	testClock(t)
	for name, c := range map[string]struct {
		step, sql string
	}{
		"a row lost": {stepSaved, `DELETE FROM items WHERE rowid = (SELECT max(rowid) FROM items)`},
		"a broken key": {stepReplaced, `INSERT INTO backup_set_pictures (set_id, picture_sha256) VALUES (999999, '` +
			strings.Repeat("a", 64) + `')`},
	} {
		t.Run(name, func(t *testing.T) {
			in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
			db := dumpDB(t, in.db)
			upgradeStepForTest = func(s string, q querier) error {
				if s == c.step {
					_, err := q.ExecContext(context.Background(), c.sql)
					return err
				}
				return nil
			}
			_, err := in.upgrade()
			upgradeStepForTest = nil
			var f *UpgradeFailure
			if !errors.As(err, &f) || !strings.Contains(f.Plain(), "the converted data didn't hold everything the old data did") {
				t.Fatalf("%v", err)
			}
			if dumpDB(t, in.db) != db {
				t.Fatal("not wholly old")
			}
		})
	}
}

// Review 1, #5e, #10: a later start stopped after its tidy and before recording it does it all again next time.
func TestUpgradeResumeIsRecordedOnlyWhenDone(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	vacuums := 0
	vacuumForTest = func() error { vacuums++; return nil }
	t.Cleanup(func() { vacuumForTest = nil })
	stopAt := stepCommit
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stopAt {
			return errors.New("stopped")
		}
		return nil
	}
	t.Cleanup(func() { upgradeStepForTest = nil })
	in.mustUpgrade()
	stopAt = stepResumed
	if _, err := in.upgrade(); err != nil {
		t.Fatal(err)
	}
	if _, done, _ := DoneOnce(context.Background(), in.db, onceOldFilesTidied); done || vacuums != 1 {
		t.Fatalf("done %v, %d vacuums", done, vacuums)
	}
	stopAt = ""
	if _, err := in.upgrade(); err != nil {
		t.Fatal(err)
	}
	if _, done, _ := DoneOnce(context.Background(), in.db, onceOldFilesTidied); !done || vacuums != 2 {
		t.Fatalf("done %v, %d vacuums", done, vacuums)
	}
}

// Review 1, #11: on the new form, newer data is checked first: nothing is touched, not even an unfinished tidy.
func TestUpgradeLeavesNewerDataAlone(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stepCommit {
			return errors.New("stopped")
		}
		return nil
	}
	in.mustUpgrade()
	upgradeStepForTest = nil
	mustExec(t, in.db, `UPDATE data_facts SET last_run_version = '9.0.0'`)
	in.put(outsideTempPrefix+"1", []byte("x"))
	db, folder := dumpDB(t, in.db), dumpFolder(t, in.dir, true)
	res, err := in.upgrade()
	if err != nil || !res.NewerData || res.Form != FormNew {
		t.Fatalf("%+v %v", res, err)
	}
	if dumpDB(t, in.db) != db || dumpFolder(t, in.dir, true) != folder {
		t.Fatal("an older HOPS touched a newer one's data")
	}
}

// Review 1, #12, #17: a file that changed or appeared after HOPS read the folder is kept and listed, never removed
// unseen; the record of an empty backup file goes with the other old records.
func TestUpgradeKeepsFilesThatChangedSinceReading(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	const empty = "hops-backup-2026-01-06_03-04-05_startup.db"
	in.put("backups/"+empty, nil)
	in.putJSON("backups/"+empty+".images.json", map[string]any{"version": 1, "images": map[string]string{}})
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stepCommit {
			in.put("icons/stray.png", pngBytes("replaced after reading"))
			in.put("icons/new.png", pngBytes("added after reading"))
		}
		return nil
	}
	t.Cleanup(func() { upgradeStepForTest = nil })
	in.mustUpgrade()
	for _, f := range []string{"icons/stray.png", "icons/new.png"} {
		if !in.exists(f) {
			t.Errorf("%s removed unseen", f)
		}
	}
	if !listedWith(t, in.db, `HOPS's data folder: a file in HOPS's old icons folder changed after HOPS read it for the upgrade, so HOPS left it where it was`, "stray.png") {
		t.Errorf("stray.png not listed: %q", listing(t, in.db))
	}
	if !listedWith(t, in.db, `HOPS's data folder: a file in HOPS's old icons folder appeared after HOPS read the folder for the upgrade, so HOPS left it where it was`, "new.png") {
		t.Errorf("new.png not listed: %q", listing(t, in.db))
	}
	if in.exists("backups/"+empty+".images.json") || in.exists("icons/a.png") {
		t.Fatal("the empty backup's record (or a copied file) is still there")
	}
}

// Review 1, #8: a stored value not in its kind's form is refused on reading, never read as something else.
func TestListingValueOutOfFormIsRefused(t *testing.T) {
	for kind, text := range map[string]string{valueKindYesNo: "maybe", valueKindNumber: "abc", valueKindPerPage: "2 across",
		valueKindPictureData: "x", "colour": "#fff"} {
		if v, err := readValue(sql.NullString{String: text, Valid: true}, sql.NullString{String: kind, Valid: true}); err == nil {
			t.Errorf("%s %q read as %v", kind, text, v)
		}
	}
}

// Design §5.4 and review 1, #18: every converter fixture of a released form, end to end through the upgrade, with its
// release's schema. One already in this HOPS's layout is no release's data (R22): refused, as a newer
// HOPS's is (TestUpgradeRefusesNewerData).
func TestUpgradeEveryFixture(t *testing.T) {
	testClock(t)
	for _, name := range convertFixtures {
		t.Run(filepath.Base(name), func(t *testing.T) {
			doc := rawFixture(t, name)
			release := "v2.2.1"
			if configdoc.IsV3(doc) {
				release = "v3.1.0"
			}
			in := oldInstall(t, release, name)
			if v, ok := configdoc.LayoutVersionOf(doc); configdoc.IsV3(doc) && (!ok || v != configdoc.UpgradesFromLayoutVersion) {
				var f *UpgradeFailure
				if _, err := in.upgrade(); !errors.As(err, &f) || f.Kind != UpgradeFailNewer {
					t.Fatalf("layout %v: %v", v, err)
				}
				return
			}
			if res := in.mustUpgrade(); !res.Converted {
				t.Fatalf("%+v", res)
			}
			checkUpgraded(t, in)
		})
	}
}

// Phase 3.9 b14 (1): the start-up upgrade gives a copy from another website the import's picture check, so a damaged
// one (a PNG's first bytes, then junk) is removed and listed with its old address, never kept as if it were good.
func TestUpgradeRemovesADamagedPictureFromAWebsite(t *testing.T) {
	const damaged = "https://damaged.example.com/d.png"
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json", `INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset)
VALUES ('upload-3', 'Broken', '', 'containers', '', '`+damaged+`', 0)`)
	in.mustUpgrade()
	if n := count(t, in.db, `SELECT count(*) FROM icons WHERE name = 'Broken'`); n != 0 {
		t.Fatalf("the damaged picture was kept as %d icons", n)
	}
	wantRows(t, in.db, `SELECT kind || ' ' || reason FROM removed_pictures WHERE address = '`+damaged+`'`, "icon not-picture")
	if !listed(t, in.db, `your icon "Broken" wasn't a picture HOPS can use, so it was removed. Nothing used it. Its old address is on Settings › Database › Removed pictures.`) {
		t.Fatalf("no line for the damaged picture in %q", listing(t, in.db))
	}
}

// A05-1: an SVG icon an older HOPS drew is still there after the upgrade, whatever its first line says, and one that
// declares its own names (entities) too (older drawing programs wrote both; no older HOPS looked at an SVG's text): from the
// icons list, from a file only a tile names, from a picture kept inside the data, and from a file nothing names. An
// export of it can be brought in to another HOPS.
func TestUpgradeKeepsTheSVGIconsAnOlderHOPSDrew(t *testing.T) {
	entities := func(name string) string {
		return `<?xml version="1.0" encoding="iso-8859-1"?><!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.0//EN" "http://www.w3.org/TR/2001/REC-SVG-20010904/DTD/svg10.dtd" [
	<!ENTITY ns_svg "http://www.w3.org/2000/svg">
]><svg xmlns="&ns_svg;"><title>` + name + `</title></svg>`
	}
	svgs := map[string]string{"entities": entities("listed")}
	for name, svg := range svgsBrowsersDraw {
		svgs[name] = svg
	}
	var rows []string
	for _, name := range sortedKeys(svgs) {
		rows = append(rows, `INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset)
VALUES ('svg-`+name+`', '`+name+`', '', 'containers', '', '/icons/`+strings.ReplaceAll(name, " ", "-")+`.svg', 0)`)
	}
	in := oldInstall(t, "v3.1.0", "", rows...)
	tile := func(id, icon string) string {
		return `{"id": "` + id + `", "kind": "tile", "type": "link", "name": "` + id + `", "size": "medium", "url": "https://` + id +
			`.example.com/", "iconUrl": "` + icon + `", "openMode": "newtab"}`
	}
	mustExec(t, in.db, `INSERT INTO config (id, data) VALUES (1, ?)`, `{"schemaVersion": 3, "layoutVersion": 2, "dashboards": [
		{"id": "d", "name": "Home", "path": "/home", "tabs": [{"id": "t", "name": "Main", "root": {"columns": 24, "children": [
		{"id": "f", "kind": "folder", "name": "Media", "display": "expanded", "shape": "rounded", "showTitle": true, "size": "medium",
		"contentSize": "medium", "placement": {"x": 0, "y": 0, "w": 6, "h": 6}, "content": {"children": [`+
		tile("listed", "/icons/entities.svg")+`, `+tile("alone", "/icons/tile-only.svg")+`, `+
		tile("inside", "data:image/svg+xml;base64,"+base64.StdEncoding.EncodeToString([]byte(entities("inside"))))+`]}}]}}]}]}`)
	for name, svg := range svgs {
		in.put("icons/"+strings.ReplaceAll(name, " ", "-")+".svg", []byte(svg))
	}
	in.put("icons/tile-only.svg", []byte(entities("tile only")))
	in.put("icons/nothing-names-it.svg", []byte(entities("nothing")))
	in.mustUpgrade()
	kept := func(svg string) int {
		return count(t, in.db, `SELECT count(*) FROM icons WHERE picture_sha256 = '`+fingerprint([]byte(svg))+`'`)
	}
	for name, svg := range svgs {
		if kept(svg) != 1 {
			t.Errorf("%s: the icon is gone", name)
		}
	}
	for _, name := range []string{"tile only", "inside", "nothing"} {
		if kept(entities(name)) != 1 {
			t.Errorf("%s: the icon is gone", name)
		}
	}
	if n := count(t, in.db, `SELECT count(*) FROM items WHERE kind = 'link' AND icon_id IS NULL`); n != 0 {
		t.Errorf("%d tiles lost their icon", n)
	}
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, "wasn't a picture") || strings.Contains(l, "isn't a picture") {
			t.Errorf("listed: %q", l)
		}
	}
	if t.Failed() {
		return
	}
	var dash string
	if err := in.db.QueryRow(`SELECT id FROM dashboards`).Scan(&dash); err != nil {
		t.Fatal(err)
	}
	out, err := ExportFile(context.Background(), in.db, NewPictures(in.path("pictures")), ExportScope{DashboardID: dash}, exportAt)
	if err != nil {
		t.Fatal(err)
	}
	other := created(t)
	if got := importFile(t, other, newPictures(t), fileBytes(t, out.File)); len(got.Icons.Added) != 3 || len(got.Missing) != 0 {
		t.Fatalf("the import added %q, left out %+v; want the 3 icons", got.Icons.Added, got.Missing)
	}
}

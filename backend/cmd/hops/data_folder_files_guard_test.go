package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The data-folder-files guard (Ruling R31: the data folder holds only its named files; the owner's approval, 2026-12-15; scripts/check-tenets.sh runs it,
// scripts/lib/tenet_guards.py reads the GUARD-* lines and each `data-folder-files:` line). HOPS's own steps run, as
// HOPS runs them (the start of cmd/hops, the store's save, backup, restore and import), in a data folder of their own;
// after each step, every file and folder in the data folder must be one the list below names. A file outside the list
// fails, naming the file and the step that left it.
//
// The list (Ruling R31: the database, the pictures, the backups and the few named working files):
//   - hops.db, the one database, and SQLite's own files beside it while it is open (hops.db-wal, hops.db-shm);
//   - pictures/, each picture once, named by its fingerprint (<sha256>.<png|jpg|gif|webp|svg|mp4|webm>);
//   - backups/, each backup one file, hops-backup-<UTC time>Z[-n]_<why>.db.gz;
//   - reports/, the reports of upgrades and restores as text files (round 29: a folder HOPS knows);
//   - the named exceptions: .last-port and .last-listen (written at a good start), .restart-from-settings (one moment,
//     removed at the next start);
//   - while a restore waits for the next start (and only then): hops.db.restore-pending, hops.db.restore-journal,
//     hops.db.pre-apply.
// Never: hops-old.db, a restore's .restore-images, restore-revision-floor, backgrounds.json, icons/, backgrounds/,
// attic/, any backup's .pinned/.unpinned/.unchecked/.damaged/.images.json, backups/.notices.json, backups/.images/, a
// working file left after its step (.making-…, .scrub-…, ….tmp), or anything else.
//
// The steps don't wait on a clock or a goroutine: each runs to its end before the folder is read (the start-up
// backup, which HOPS makes in the background, is made here in the foreground, as the same call).

var (
	pictureFile = regexp.MustCompile(`^pictures/[0-9a-f]{64}\.(png|jpg|gif|webp|svg|mp4|webm)$`)
	backupFile  = regexp.MustCompile(`^backups/hops-backup-\d{4}-\d\d-\d\d_\d\d-\d\d-\d\dZ(-\d+)?_[a-z0-9.-]+\.db\.gz$`)
	reportFile  = regexp.MustCompile(`^reports/[^/]+\.txt$`)
)

// dataFolderTop are the names allowed at the top of the data folder at any time.
var dataFolderTop = map[string]bool{"hops.db": true, "hops.db-wal": true, "hops.db-shm": true, "pictures": true,
	"backups": true, "reports": true, ".last-port": true, ".last-listen": true, ".restart-from-settings": true}

// restoreWorking are the restore's working files: allowed only while a restore waits for the next start.
var restoreWorking = map[string]bool{"hops.db.restore-pending": true, "hops.db.restore-journal": true, "hops.db.pre-apply": true}

// dataFolderFindings is every file or folder in dir that the list doesn't allow after step (restoring: a restore is
// waiting for the next start). seen counts what was read.
func dataFolderFindings(dir, step string, restoring bool) (out []string, seen int, err error) {
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if path == dir {
			return nil
		}
		rel, rerr := filepath.Rel(dir, path)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		seen++
		ok := false
		switch top, _, nested := strings.Cut(rel, "/"); {
		case !nested:
			ok = dataFolderTop[top] && (d.IsDir() == (top == "pictures" || top == "backups" || top == "reports")) ||
				(restoring && restoreWorking[top] && !d.IsDir())
		case d.IsDir():
			ok = false // no folder inside pictures/, backups/ or reports/
		default:
			ok = d.Type().IsRegular() && (pictureFile.MatchString(rel) || backupFile.MatchString(rel) || reportFile.MatchString(rel))
		}
		if !ok {
			out = append(out, fmt.Sprintf("after %s, the data folder holds %s, which isn't on the list of its files "+
				"(Ruling R31): find what made it and stop it, or remove it in the same step", step, rel))
			if d.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	sort.Strings(out)
	return out, seen, err
}

// tinyPNG is a real 2×2 picture, made here (no outside picture).
func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: a picture can't be made: %v", err)
	}
	return b.Bytes()
}

// guardStart is HOPS's start in dir, as main runs it (startData, with no fetch from other sites: a test never
// reaches the network), with the steps main runs after it that write in the data folder: the sweep of working files,
// the settings read, the start-up backup and the safe-mode copy of the port and Listen on.
func guardStart(t *testing.T, dir string) {
	t.Helper()
	ctx := context.Background()
	restored, unsafe := applyRestoreAtStart(ctx, dir, "3.2.0", noFetch)
	if unsafe != nil || restored.Err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the restore at start failed: %+v %v", unsafe, restored.Err)
	}
	st, err := startIn(ctx, dir, "3.2.0", time.Now().UnixMilli(), noFetch)
	if err != nil || st.Unsafe != nil || st.Outcome.Failed {
		t.Fatalf("GUARD COULDN'T CHECK: the start failed: %v %+v %+v", err, st.Unsafe, st.Outcome)
	}
	t.Cleanup(func() { _ = st.Store.Close() })
	backups := store.SharedBackups(st.Store, dir)
	if err := backups.SweepBackupTemps(); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the start's sweep failed: %v", err)
	}
	if _, unreadable := openSettingsAtStart(dir, st.Store); unreadable != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the settings can't be read: %+v", unreadable)
	}
	if chooseStartBackup(false, backups) == startBackupMake {
		makeStartBackup(backups)
		if f := backups.Facts().Backup; f != nil {
			t.Fatalf("GUARD COULDN'T CHECK: the start-up backup failed: %+v", *f)
		}
	}
	// What openServing writes once HOPS listens: the address for the recovery page and the next start.
	if err := safemode.RememberAddr(dir, 8080, settings.ListenAll); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the address for the recovery page couldn't be written: %v", err)
	}
}

func TestGuardDataFolderFiles(t *testing.T) {
	// G1: the check flags every planted file that must never be there, and passes a folder holding only what the
	// list allows, before the real steps are trusted to it.
	clean := []string{"hops.db", "hops.db-wal", "hops.db-shm", ".last-port", ".last-listen", ".restart-from-settings",
		"pictures/" + strings.Repeat("ab", 32) + ".png", "backups/hops-backup-2026-12-16_10-00-00Z_manual.db.gz",
		"backups/hops-backup-2026-12-16_10-00-00Z-2_pre-upgrade-to-3.2.0.db.gz", "reports/upgrade-2026-12-16.txt"}
	plantIn := func(names ...string) string {
		dir := t.TempDir()
		for _, n := range names {
			p := filepath.Join(dir, filepath.FromSlash(n))
			if strings.HasSuffix(n, "/") {
				if err := os.MkdirAll(p, 0o700); err != nil {
					t.Fatal(err)
				}
				continue
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	for _, bad := range []string{"hops-old.db", "hops.db.restore-pending.restore-images", "hops.db.restore-revision-floor",
		"backgrounds.json", "icons/", "attic/", "backups/.notices.json",
		"backups/hops-backup-2026-12-16_10-00-00Z_manual.db.gz.images.json", "backups/hops-backup-2026-12-16_10-00-00Z_manual.db.gz.pinned",
		"backups/.images/", "backups/.making-x.tmp", "pictures/logo.png", "pictures/sub/", "hops.db.restore-pending",
		"hops.db-journal", "reports/old/", "pictures"} {
		names := append(append([]string{}, clean...), bad)
		if bad == "pictures" { // a file where the folder must be
			names = []string{"hops.db", "pictures"}
		}
		got, _, err := dataFolderFindings(plantIn(names...), "the canary", false)
		if err != nil || len(got) != 1 || !strings.Contains(got[0], strings.TrimSuffix(bad, "/")) {
			t.Fatalf("GUARD BROKEN: the planted %s wasn't caught (alone): %v %v", bad, got, err)
		}
	}
	if got, _, err := dataFolderFindings(plantIn(clean...), "the canary", false); err != nil || len(got) != 0 {
		t.Fatalf("GUARD BROKEN: a data folder holding only what the list allows was flagged: %v %v", got, err)
	}
	if got, _, err := dataFolderFindings(plantIn(append(clean, "hops.db.restore-pending", "hops.db.restore-journal",
		"hops.db.pre-apply")...), "the canary", true); err != nil || len(got) != 0 {
		t.Fatalf("GUARD BROKEN: a restore's working files were flagged while it waits: %v %v", got, err)
	}
	t.Log("GUARD-CANARY ok")

	// HOPS's own steps, each followed by a read of the whole data folder.
	ctx := context.Background()
	var steps []string
	files := 0
	check := func(dir, step string, restoring bool) {
		t.Helper()
		found, seen, err := dataFolderFindings(dir, step, restoring)
		if err != nil {
			t.Fatalf("GUARD COULDN'T CHECK: the data folder can't be read after %s: %v", step, err)
		}
		if seen == 0 {
			t.Fatalf("GUARD COULDN'T CHECK: the data folder is empty after %s: nothing read is nothing checked", step)
		}
		for _, f := range found {
			t.Errorf("data-folder-files: %s", f)
		}
		steps = append(steps, step)
		files += seen
	}

	// 1. A new install: an empty data folder, started.
	dir := t.TempDir()
	guardStart(t, dir)
	check(dir, "a start in an empty data folder (a new install)", false)
	db, err := sqlitefile.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: hops.db can't be opened: %v", err)
	}
	defer db.Close()
	backups := store.NewBackupService(db, dir, store.NewPictures(filepath.Join(dir, "pictures")), nil)
	pics := store.NewPictures(filepath.Join(dir, "pictures"))

	// 2. A save: a picture of yours added, and a dashboard saved, with the backup before the change.
	if _, err := pics.AddIcon(ctx, db, store.NewPicture{Bytes: tinyPNG(t), Name: "Mine", AddedBy: store.AddedByUpload}); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: a picture can't be added: %v", err)
	}
	index, err := store.Index(ctx, db)
	if err != nil || len(index) == 0 {
		t.Fatalf("GUARD COULDN'T CHECK: the dashboards can't be read (%d): %v", len(index), err)
	}
	tree, err := store.Assemble(ctx, db, index[0].ID)
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the dashboard can't be read: %v", err)
	}
	if _, err := backups.MakeBeforeChange(ctx, `saving "Test"`); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the backup before the save failed: %v", err)
	}
	tree.Dashboard.Name += " (saved)"
	if _, err := store.SaveDashboard(ctx, db, tree.Dashboard, tree.Dashboard.Revision); err != nil {
		backups.ChangeDone(ctx)
		t.Fatalf("GUARD COULDN'T CHECK: the save failed: %v", err)
	}
	backups.ChangeDone(ctx)
	check(dir, "a save (a picture added, a dashboard saved)", false)

	// 3. A backup (Back up now).
	made, err := backups.Make(ctx, store.BackupByYou, "")
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the backup failed: %v", err)
	}
	check(dir, "a backup (Back up now)", false)

	// 4. An import: this HOPS's own export, imported.
	exported, err := store.ExportFile(ctx, db, pics, store.ExportScope{}, time.Now())
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the export failed: %v", err)
	}
	file, err := json.Marshal(exported.File)
	if err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the export can't be written: %v", err)
	}
	if _, err := store.ImportFile(ctx, db, pics, file, store.ImportOptions{}); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the import failed: %v", err)
	}
	check(dir, "an import (this HOPS's own export)", false)

	// 5. A restore: staged on Settings › Backups, then applied by the next start.
	if _, err := backups.StageRestore(ctx, made.Backup.FileName, restoredHash); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: the restore can't be staged: %v", err)
	}
	check(dir, "a restore staged (waiting for the next start)", true)
	if err := db.Close(); err != nil {
		t.Fatalf("GUARD COULDN'T CHECK: hops.db can't be closed for the restart: %v", err)
	}
	guardStart(t, dir)
	check(dir, "the start that applied the restore", false)

	// 6. An upgrade: data as HOPS 3.1.0 left it, started.
	old := filepath.Dir(olderData(t, ""))
	guardStart(t, old)
	check(old, "a start in data HOPS 3.1.0 left (an upgrade)", false)

	t.Logf("GUARD-COVERAGE %d steps (%s): %d files and folders read in the data folder after them, against Ruling R31's list",
		len(steps), strings.Join(steps, "; "), files)
}

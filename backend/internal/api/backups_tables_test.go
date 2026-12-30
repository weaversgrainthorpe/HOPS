package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Settings › Backups on the backups table (phase 3.6a).

func backupsListed(t *testing.T, h http.Handler, session string) map[string]any {
	t.Helper()
	code, body, _ := getJSON(t, h, "/api/backups", session)
	if code != http.StatusOK {
		t.Fatalf("the list: %d %v", code, body)
	}
	return body
}

func listOf(body map[string]any, key string) []map[string]any {
	var out []map[string]any
	list, _ := body[key].([]any)
	for _, x := range list {
		m, _ := x.(map[string]any)
		out = append(out, m)
	}
	return out
}

// backupRows are the listed backups, the install's own upgrade backup aside.
func backupRows(body map[string]any) []map[string]any {
	var out []map[string]any
	for _, b := range listOf(body, "backups") {
		if b["reason"] != "before-upgrade" {
			out = append(out, b)
		}
	}
	return out
}

func problemOf(body map[string]any, kind string) map[string]any {
	for _, p := range listOf(body, "problems") {
		if p["kind"] == kind {
			return p
		}
	}
	return nil
}

// Create backup, pin, unpin and Delete: the row and its file come and go together.
func TestBackupsTablesCreatePinDelete(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	code, made := send(t, h, http.MethodPost, "/api/backups", map[string]any{"reason": "by-you"}, session, csrf)
	name, _ := made["name"].(string)
	if code != http.StatusOK || !strings.HasSuffix(name, "_manual.db.gz") {
		t.Fatalf("create: %d %v", code, made)
	}
	file := filepath.Join(r.config.DataDir, "backups", name)
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	rows := backupRows(backupsListed(t, h, session))
	if len(rows) != 1 || rows[0]["name"] != name || rows[0]["reason"] != "by-you" || rows[0]["pinned"] != true ||
		!strings.HasSuffix(rows[0]["createdAt"].(string), "Z") || rows[0]["fileMissing"] != nil {
		t.Fatalf("listed: %v", rows)
	}
	// A backup you make starts pinned, as it always has.
	for _, pinned := range []bool{false, true} {
		if code, b := send(t, h, http.MethodPatch, "/api/backups/"+name, map[string]any{"pinned": pinned}, session, csrf); code != http.StatusOK {
			t.Fatalf("pin %v: %d %v", pinned, code, b)
		}
		if rows := backupRows(backupsListed(t, h, session)); rows[0]["pinned"] != pinned {
			t.Fatalf("pinned %v: %v", pinned, rows)
		}
	}
	// A reason of the caller's own is refused (the page only ever sends "by-you"), and so is a release's old word.
	for _, other := range []string{"mine", "manual"} {
		if code, _ := send(t, h, http.MethodPost, "/api/backups", map[string]any{"reason": other}, session, csrf); code != http.StatusBadRequest {
			t.Fatalf("the reason %q: %d", other, code)
		}
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/"+name, nil, session, csrf); code != http.StatusOK || b["warning"] != nil {
		t.Fatalf("delete: %d %v", code, b)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the file after Delete: %v", err)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 0 {
		t.Fatalf("%d rows after Delete", n)
	}
	// Deleting it again, or a name no backup has, is said; never a silent success.
	if code, _ := send(t, h, http.MethodDelete, "/api/backups/"+name, nil, session, csrf); code != http.StatusNotFound {
		t.Fatalf("delete again: %d", code)
	}
	if code, _ := send(t, h, http.MethodPatch, "/api/backups/not-a-backup", map[string]any{"pinned": true}, session, csrf); code != http.StatusBadRequest {
		t.Fatalf("pin of no backup: %d", code)
	}
}

// A backup that can't be made is said, in plain words, and the list never shows it; the page's problems name it.
func TestBackupsTablesCreateFailureIsSaid(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	r.backups.SetHooks(store.BackupHooks{BeforeRecord: func() error { return errors.New("disk I/O error") }})
	code, body := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	text := fmt_(body["error"]) + fmt_(body["detail"])
	if code != http.StatusInternalServerError || !strings.Contains(text, "Couldn't create the backup: ") {
		t.Fatalf("create: %d %v", code, body)
	}
	list := backupsListed(t, h, session)
	if rows := backupRows(list); len(rows) != 0 {
		t.Fatalf("a failed backup is listed: %v", rows)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 0 {
		t.Fatalf("%d rows", n)
	}
	if left, _ := filepath.Glob(filepath.Join(r.config.DataDir, "backups", "*manual*")); len(left) != 0 {
		t.Fatalf("files left by a failed backup: %v", left)
	}
	if p := problemOf(list, "backup-failed"); p == nil || p["trigger"] != "by-you" || !strings.HasSuffix(fmt_(p["at"]), "Z") {
		t.Fatalf("problems: %v", list["problems"])
	}
	// The next backup that works clears it.
	r.backups.SetHooks(store.BackupHooks{})
	if code, b := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf); code != http.StatusOK {
		t.Fatalf("create: %d %v", code, b)
	}
	if p := problemOf(backupsListed(t, h, session), "backup-failed"); p != nil {
		t.Fatalf("still said: %v", p)
	}
}

// A backup file with no row and a row with no file are both listed, each with a Delete that works; so is a
// picture file nothing uses.
func TestBackupsTablesLeftovers(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name := made["name"].(string)
	dir := filepath.Join(r.config.DataDir, "backups")
	stray := "hops-backup-2026-01-02_03-04-05Z_manual.db.gz"
	if err := os.WriteFile(filepath.Join(dir, stray), []byte("left behind"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	picture := strings.Repeat("ab", 32) + ".png"
	if err := os.MkdirAll(filepath.Join(r.config.DataDir, "pictures"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.config.DataDir, "pictures", picture), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	list := backupsListed(t, h, session)
	rows := backupRows(list)
	if len(rows) != 1 || rows[0]["name"] != name || rows[0]["fileMissing"] != true {
		t.Fatalf("the row with no file: %v", rows)
	}
	left, _ := list["leftovers"].(map[string]any)
	files, pics := listOf(left, "backupFiles"), listOf(left, "pictureFiles")
	if len(files) != 1 || files[0]["name"] != stray || files[0]["size"] != float64(11) {
		t.Fatalf("the file with no row: %v", left)
	}
	found := false
	for _, p := range pics {
		found = found || p["name"] == picture
	}
	if !found {
		t.Fatalf("the picture file nothing uses: %v", pics)
	}
	// A row with no file can't be downloaded: said, never an empty file.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/"+name, nil, session, csrf))
	if w.Code == http.StatusOK {
		t.Fatalf("downloaded a backup with no file: %d", w.Code)
	}
	// While that backup file is there the picture may be its: Delete is refused, in the page's own words, and it stays.
	wait, _ := left["pictureFilesWait"].(string)
	if !strings.Contains(wait, "You can't delete it yet: the backup file below the list") {
		t.Fatalf("why the picture can't be deleted yet: %q", wait)
	}
	one := map[string]any{"kind": "picture-file", "names": []string{picture}}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", one, session, csrf); code != http.StatusConflict || b["error"] != wait {
		t.Fatalf("delete %v while a backup file may need it: %d %v", one, code, b)
	}
	if _, err := os.Stat(filepath.Join(r.config.DataDir, "pictures", picture)); err != nil {
		t.Fatalf("the picture went: %v", err)
	}
	// Delete of the backup file: once, then it is gone.
	del := map[string]any{"kind": "backup-file", "name": stray}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", del, session, csrf); code != http.StatusOK {
		t.Fatalf("delete %v: %d %v", del, code, b)
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", del, session, csrf); code != http.StatusNotFound || b["error"] != leftoverGoneText {
		t.Fatalf("delete %v again: %d %v", del, code, b)
	}
	// Delete of the picture files, in one request: what went, and one already gone counted as gone (B6).
	pics2 := map[string]any{"kind": "picture-file", "names": []string{picture}}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", pics2, session, csrf); code != http.StatusOK || b["deleted"] != float64(1) || b["gone"] != float64(0) {
		t.Fatalf("delete %v: %d %v", pics2, code, b)
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", pics2, session, csrf); code != http.StatusOK || b["deleted"] != float64(0) || b["gone"] != float64(1) {
		t.Fatalf("delete %v again: %d %v", pics2, code, b)
	}
	// Never a backup HOPS has a row for, or a path out of the folder.
	for _, del := range []map[string]any{{"kind": "backup-file", "name": name}, {"kind": "backup-file", "name": "../hops.db"},
		{"kind": "other", "name": stray}, {"kind": "picture-file", "names": []string{}}} {
		if code, _ := send(t, h, http.MethodDelete, "/api/backups/leftover", del, session, csrf); code != http.StatusNotFound && code != http.StatusBadRequest {
			t.Fatalf("delete %v: %d", del, code)
		}
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", map[string]any{"kind": "picture-file", "names": []string{"../hops.db"}}, session, csrf); code != http.StatusOK || b["deleted"] != float64(0) {
		t.Fatalf("delete of a path out of the pictures folder: %d %v", code, b)
	}
	if _, err := os.Stat(filepath.Join(r.config.DataDir, "hops.db")); err != nil {
		t.Fatal(err)
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/"+name, nil, session, csrf); code != http.StatusOK {
		t.Fatalf("delete of the row with no file: %d %v", code, b)
	}
	list = backupsListed(t, h, session)
	left, _ = list["leftovers"].(map[string]any)
	if len(backupRows(list)) != 0 || len(listOf(left, "backupFiles")) != 0 || tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`) != 0 {
		t.Fatalf("after the deletes: %v", list)
	}
}

// An old backup the clean-up can't delete is said (which, and why) and stays listed with its Delete.
func TestBackupsTablesCleanupFailureIsSaid(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	r.backups.SetKeep(func() store.BackupKeep { return store.BackupKeep{Count: 1} })
	r.backups.SetHooks(store.BackupHooks{Remove: func(string) error { return errors.New("permission denied") }})
	var names []string
	for range 2 {
		made, err := r.backups.Make(t.Context(), store.BackupBeforeSave, "")
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, made.Backup.FileName)
	}
	list := backupsListed(t, h, session)
	p := problemOf(list, "rotation-failed")
	// Which backup: by when it was made and what made it, as the page names a backup (owner 2026-12-05), never by
	// its file name; HOPS's own words name no time (the page says it, through the one formatter: review R1, round 3).
	first, err := r.backups.ByName(t.Context(), names[0])
	if err != nil {
		t.Fatal(err)
	}
	named, _ := p["backups"].([]any)
	if p == nil || strings.Contains(fmt_(p["reason"]), names[0]) || !strings.Contains(fmt_(p["reason"]), "couldn't be deleted") ||
		strings.Contains(fmt_(p["reason"]), hopstime.Words(time.UnixMilli(first.MadeAt))) || len(named) != 1 {
		t.Fatalf("problems: %v", list["problems"])
	}
	if b := named[0].(map[string]any); b["createdAt"] != hopstime.MillisText(first.MadeAt) || b["reason"] != store.BackupBeforeSave || fmt_(b["why"]) == "" {
		t.Fatalf("the backup it couldn't delete: %v", b)
	}
	if rows := backupRows(list); len(rows) != 2 {
		t.Fatalf("listed: %v", rows)
	}
	// Clean up now says the same, and what it did delete.
	code, plan, _ := getJSON(t, h, "/api/backups/cleanup", session)
	if dels := listOf(plan, "deletions"); code != http.StatusOK || len(dels) != 1 || dels[0]["name"] != names[0] {
		t.Fatalf("the plan: %d %v", code, plan)
	}
	code, done := send(t, h, http.MethodPost, "/api/backups/cleanup", map[string]any{"names": []string{names[0]}}, session, csrf)
	if failed, _ := done["failed"].([]any); code != http.StatusOK || fmt_(done["error"]) == "" || len(done["deleted"].([]any)) != 0 ||
		len(failed) != 1 || failed[0].(map[string]any)["createdAt"] != hopstime.MillisText(first.MadeAt) || strings.Contains(fmt_(done["error"]), names[0]) {
		t.Fatalf("clean up now with a file that can't be deleted: %d %v", code, done)
	}
	r.backups.SetHooks(store.BackupHooks{})
	code, done = send(t, h, http.MethodPost, "/api/backups/cleanup", map[string]any{"names": []string{names[0]}}, session, csrf)
	if code != http.StatusOK || fmt_(done["error"]) != "" || len(done["deleted"].([]any)) != 1 {
		t.Fatalf("clean up now: %d %v", code, done)
	}
	if rows := backupRows(backupsListed(t, h, session)); len(rows) != 1 || rows[0]["name"] != names[1] {
		t.Fatalf("listed after the clean-up: %v", rows)
	}
}

// Task 9.01's review, finding 1 and note 2: Download is a link, so the page never sees HOPS's answer to it. The question
// the page asks after it answers how that download ended: why it failed, once (a later download that worked leaves
// nothing to say), or which pictures it is without, as the download itself found them, without reading them again.
func TestTheQuestionAfterADownloadSaysHowItEnded(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewGray(image.Rect(0, 0, 7, 3))); err != nil {
		t.Fatal(err)
	}
	pictures := store.NewPictures(filepath.Join(filepath.Dir(r.backups.Dir()), "pictures"))
	if _, err := pictures.AddIcon(t.Context(), db, store.NewPicture{AddedBy: store.AddedByUpload, Bytes: pic.Bytes(), Name: "Mine"}); err != nil {
		t.Fatal(err)
	}
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name := made["name"].(string)
	file := filepath.Join(r.backups.Dir(), name)
	download := func() (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/"+name, nil, session, csrf))
		return w.Code, w.Body.String()
	}
	ask := func() (int, map[string]any) {
		code, got, _ := getJSON(t, h, "/api/backups/"+name+"?images=1", session)
		return code, got
	}
	fails := func() string {
		t.Helper()
		if err := os.Rename(file, file+".away"); err != nil {
			t.Fatal(err)
		}
		code, body := download()
		if err := os.Rename(file+".away", file); err != nil {
			t.Fatal(err)
		}
		if code == http.StatusOK {
			t.Fatal("the download worked without its file")
		}
		return body
	}
	body := fails()
	code, got := ask()
	if why := fmt_(got["error"]); code != http.StatusUnprocessableEntity || !strings.Contains(why, "file isn't in HOPS's backups folder any more, so nothing was downloaded") ||
		!strings.Contains(body, why) {
		t.Errorf("after the failed download: %d %v; the download's own answer: %s", code, got, body)
	}
	if code, got := ask(); code != http.StatusOK {
		t.Errorf("said twice: %d %v", code, got)
	}
	fails()
	if code, _ := download(); code != http.StatusOK {
		t.Fatalf("the download with its file back: %d", code)
	}
	if code, got := ask(); code != http.StatusOK || len(got["missing"].([]any)) != 0 {
		t.Errorf("after a download that worked: %d %v", code, got)
	}
	// The picture is away only while the download is made: the answer is the download's, not a second look.
	files, err := filepath.Glob(filepath.Join(pictures.Dir(), "*.png"))
	if err != nil || len(files) != 1 {
		t.Fatalf("the picture's file: %v, %v", files, err)
	}
	if err := os.Rename(files[0], files[0]+".away"); err != nil {
		t.Fatal(err)
	}
	if code, _ := download(); code != http.StatusOK {
		t.Fatalf("the download without its picture: %d", code)
	}
	if err := os.Rename(files[0]+".away", files[0]); err != nil {
		t.Fatal(err)
	}
	if code, got := ask(); code != http.StatusOK || !slices.Equal(got["missing"].([]any), []any{filepath.Base(files[0])}) {
		t.Errorf("after a download without 1 picture: %d %v", code, got)
	}
}

// Download gives one file holding the database with no password or secret in it; adding that file back lists it
// with its own made-at time, pinned. A file that isn't a HOPS backup is refused, saying so, and nothing is stored.
func TestBackupsTablesDownloadAndAddFromAFile(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name := made["name"].(string)
	madeAt := backupRows(backupsListed(t, h, session))[0]["createdAt"]
	code, plan, _ := getJSON(t, h, "/api/backups/"+name+"?images=1", session)
	if code != http.StatusOK || plan["missing"] == nil {
		t.Fatalf("the pictures check: %d %v", code, plan)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/"+name, nil, session, csrf))
	// Named by the one namer with its made time to the second, as its row shows it (owner 2026-12-05):
	// hops-backup-<date>-<hhmmss>.zip in the HOPS time zone, never the backups folder's UTC name.
	madeTime, ok := hopstime.Parse(fmt_(madeAt))
	if !ok {
		t.Fatalf("made at %v", madeAt)
	}
	if want := `attachment; filename="` + hopstime.DownloadName("backup", "zip", madeTime, true, "") + `"`; w.Code != http.StatusOK ||
		w.Header().Get("Content-Type") != "application/zip" || w.Header().Get("Content-Disposition") != want ||
		!strings.HasPrefix(want, `attachment; filename="hops-backup-`+madeTime.In(hopstime.Zone()).Format("2006-01-02-150405")) {
		t.Fatalf("download: %d %v", w.Code, w.Header())
	}
	archive := w.Body.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	has := map[string]bool{}
	for _, f := range zr.File {
		has[f.Name] = true
	}
	if !has["hops.db"] || !has["manifest.json"] {
		t.Fatalf("in the archive: %v", has)
	}
	if left, _ := filepath.Glob(filepath.Join(r.config.DataDir, "backups", ".download-*")); len(left) != 0 {
		t.Fatalf("the download's working files were left: %v", left)
	}
	// Not a HOPS backup: refused, saying which, and nothing is stored.
	code, body := uploadTo(t, h, "/api/backups/upload", "notes.db", "application/octet-stream", []byte("just some words, not a database at all"), nil, session, csrf)
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt_(body["error"])+fmt_(body["detail"]), "this file is not a HOPS backup") {
		t.Fatalf("a file that isn't a backup: %d %v", code, body)
	}
	// A damaged one too.
	code, body = uploadTo(t, h, "/api/backups/upload", "cut.zip", "application/zip", archive[:len(archive)/2], nil, session, csrf)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("a damaged file: %d %v", code, body)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 1 {
		t.Fatalf("%d rows after two refused files", n)
	}
	if left, _ := filepath.Glob(filepath.Join(r.config.DataDir, "backups", ".upload-*")); len(left) != 0 {
		t.Fatalf("a refused file's working files were left: %v", left)
	}
	// The same backup, while HOPS still lists it: refused, naming it (owner 2026-12-05), and nothing is stored.
	code, body = uploadTo(t, h, "/api/backups/upload", "renamed.zip", "application/zip", archive, nil, session, csrf)
	existing, _ := body["existing"].(map[string]any)
	if code != http.StatusConflict || existing["createdAt"] != madeAt || existing["name"] != name || existing["reason"] != "by-you" ||
		!strings.HasPrefix(fmt_(body["error"]), "HOPS already has this backup") {
		t.Fatalf("a backup HOPS already has: %d %v", code, body)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 1 {
		t.Fatalf("%d rows after a refused copy", n)
	}
	// Once its row is deleted it is no longer a match: added.
	if code, _ := send(t, h, http.MethodDelete, "/api/backups/"+name, nil, session, csrf); code != http.StatusOK {
		t.Fatalf("delete: %d", code)
	}
	code, body = uploadTo(t, h, "/api/backups/upload", "mine.zip", "application/zip", archive, nil, session, csrf)
	added, _ := body["name"].(string)
	if code != http.StatusOK || !strings.HasSuffix(added, "_uploaded.db.gz") {
		t.Fatalf("add from a file: %d %v", code, body)
	}
	var row map[string]any
	for _, b := range backupRows(backupsListed(t, h, session)) {
		if b["name"] == added {
			row = b
		}
	}
	if row == nil || row["reason"] != "added" || row["pinned"] != true || row["createdAt"] != madeAt || fmt_(row["addedAt"]) == "" {
		t.Fatalf("the added backup (made %v): %v", madeAt, row)
	}
}

// A visitor gets none of the backups' routes, and restoring a backup is refused until its own part.
func TestBackupsTablesVisitorsAndRestore(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name := made["name"].(string)
	for _, c := range [][2]string{{http.MethodGet, "/api/backups"}, {http.MethodPost, "/api/backups"},
		{http.MethodGet, "/api/backups/" + name}, {http.MethodGet, "/api/backups/" + name + "?images=1"},
		{http.MethodPatch, "/api/backups/" + name}, {http.MethodDelete, "/api/backups/" + name},
		{http.MethodPost, "/api/backups/upload"}, {http.MethodGet, "/api/backups/cleanup"},
		{http.MethodPost, "/api/backups/cleanup"}, {http.MethodDelete, "/api/backups/leftover"},
		{http.MethodGet, "/api/backups/leftover?name=" + name}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c[0], c[1], strings.NewReader("{}")))
		if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), name) {
			t.Fatalf("visitor %s %s: %d %s", c[0], c[1], w.Code, w.Body.String())
		}
	}
	// Signed in without the CSRF token: refused, nothing changed.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodDelete, "/api/backups/"+name, nil, session, ""))
	if w.Code != http.StatusForbidden {
		t.Fatalf("no CSRF token: %d", w.Code)
	}
	// A visitor's restore is refused like every change (above, with the rest): nothing staged.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/backups/"+name, strings.NewReader(`{"password":"a-new-password-1"}`)))
	if w.Code != http.StatusUnauthorized || backupsListed(t, h, session)["pendingRestore"] == true {
		t.Fatalf("visitor restore: %d %s", w.Code, w.Body.String())
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

// Phase 3.6b: Restore on the backups table: refused without a new admin password, staged with one (with its
// pinned safety backup) and the restart asked for; the waiting restore is listed, and Cancel removes it.
// A restore whose safety backup can't be made is refused, the cause in plain words, and nothing is staged.
func TestBackupsTablesRestoreIsRefusedWhenTheSafetyBackupFails(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name := made["name"].(string)
	r.backups.SetHooks(store.BackupHooks{Create: func(string) error {
		return &fs.PathError{Op: "write", Path: "hops-backup.db", Err: syscall.ENOSPC}
	}})
	code, b := send(t, h, http.MethodPost, "/api/backups/"+name, map[string]any{"password": "a-new-password-1"}, session, csrf)
	if code != http.StatusInternalServerError ||
		!strings.HasPrefix(fmt_(b["error"]), "Couldn't take a safety backup first, so nothing was restored: the disk is full.") {
		t.Fatalf("restore: %d %v", code, b)
	}
	if _, err := os.Stat(filepath.Join(r.config.DataDir, "hops.db.restore-pending")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused restore was staged: %v", err)
	}
}

// Task 9.06 (R06-1): a damaged database is copied aside instead of the safety backup; when that copy can't be kept
// either, the restore is refused and says so, as the factory reset does.
func TestBackupsTablesRestoreSaysTheDamagedCopyCouldntBeKept(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	live := store.LiveDBPath(r.config.DataDir)
	r.backups.SetHooks(store.BackupHooks{Create: func(string) error {
		if err := os.Rename(live, live+".gone"); err != nil {
			t.Error(err)
		}
		return &store.DatabaseDamaged{Detail: "the test's damage"}
	}})
	code, b := send(t, h, http.MethodPost, "/api/backups/"+made["name"].(string), map[string]any{"password": "a-new-password-1"}, session, csrf)
	if want := "Couldn't take a safety backup first, so nothing was restored. HOPS's database is damaged, and a copy of it couldn't " +
		"be kept aside either. Run Check database on Settings › Database."; code != http.StatusInternalServerError || b["error"] != want {
		t.Fatalf("restore: %d %v\nwant %q", code, b, want)
	}
	if r.backups.PendingRestore() {
		t.Fatal("a refused restore was staged")
	}
}

// A refused restore reads one lead, then the reason as its own sentence, and says once that nothing was restored
// (3.6b browser review S4); a restore that couldn't be got ready names the disk only when the disk is the cause
// (server review S12).
func TestBackupsTablesRestoreRefusalsSayNothingWasRestoredOnce(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name := made["name"].(string)
	once := func(what, msg string) {
		t.Helper()
		// No bracket but the bin button's own name (dbcheck.DeleteButton, review 3.6c list r9, R9-8): never a raw cause.
		if n := strings.Count(strings.ToLower(msg), "nothing was restored"); n != 1 || strings.Contains(strings.ReplaceAll(msg, dbcheck.DeleteButton, ""), "(") {
			t.Fatalf("%s: %q", what, msg)
		}
	}
	// Getting it ready fails (something sits where the staged file goes) for a cause that isn't the disk.
	pending := filepath.Join(r.config.DataDir, "hops.db.restore-pending")
	if err := os.MkdirAll(filepath.Join(pending, "in-the-way"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, b := send(t, h, http.MethodPost, "/api/backups/"+name, map[string]any{"password": "a-new-password-1"}, session, csrf)
	msg := fmt_(b["error"])
	if code != http.StatusInternalServerError || !strings.HasPrefix(msg, "Couldn't restore the backup: HOPS couldn't get the backup ready to restore. ") ||
		!strings.HasSuffix(msg, " Nothing was restored.") || strings.Contains(msg, "disk") {
		t.Fatalf("not got ready: %d %q", code, msg)
	}
	once("not got ready", msg)
	if err := os.RemoveAll(pending); err != nil {
		t.Fatal(err)
	}
	// The backup's file is gone from the backups folder.
	if err := os.Remove(filepath.Join(r.config.DataDir, "backups", name)); err != nil {
		t.Fatal(err)
	}
	code, b = send(t, h, http.MethodPost, "/api/backups/"+name, map[string]any{"password": "a-new-password-1"}, session, csrf)
	msg = fmt_(b["error"])
	if code != http.StatusUnprocessableEntity || !strings.HasPrefix(msg, "This backup can't be restored: This backup's file isn't") ||
		!strings.HasSuffix(msg, " Nothing was restored.") {
		t.Fatalf("file gone: %d %q", code, msg)
	}
	once("file gone", msg)
}

// A restore keeps HOPS on the port and Listen on it is using (owner, 2026-12-26), not the backup's, and not a change
// saved since that waits for a restart.
func TestBackupsTablesRestoreKeepsWhereHOPSListens(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	ctx := context.Background()
	save := func(port string) {
		t.Helper()
		if err := store.SetSetting(ctx, db, settings.KeyServerPort, port); err != nil {
			t.Fatal(err)
		}
	}
	save("9000")
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	save("9500")
	r.SetServing(Serving{Port: 8123, Listen: settings.ListenLocal})
	code, b := send(t, h, http.MethodPost, "/api/backups/"+made["name"].(string), map[string]any{"password": "a-new-password-1"}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("restore: %d %v", code, b)
	}
	select {
	case <-r.ShutdownRequested():
	case <-time.After(5 * time.Second):
		t.Fatal("no restart was asked for")
	}
	staged, err := sql.Open("sqlite", "file:"+r.backups.PendingRestorePath()+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = staged.Close() }()
	if port, listen, err := store.SavedListen(ctx, staged); err != nil || port != 8123 || listen != settings.ListenLocal {
		t.Fatalf("the restored HOPS will listen at %d %s (%v), want 8123 local", port, listen, err)
	}
}

func TestBackupsTablesRestoreIsStagedAndCanBeCancelled(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name := made["name"].(string)
	for _, pw := range []any{nil, "short"} {
		body := map[string]any{}
		if pw != nil {
			body["password"] = pw
		}
		code, b := send(t, h, http.MethodPost, "/api/backups/"+name, body, session, csrf)
		if code != http.StatusBadRequest || !strings.Contains(fmt_(b["error"]), "Choose a new admin password") ||
			!strings.Contains(fmt_(b["error"]), "Nothing was restored") {
			t.Fatalf("password %v: %d %v", pw, code, b)
		}
	}
	if backupsListed(t, h, session)["pendingRestore"] == true {
		t.Fatal("a refused restore was staged")
	}
	if code, b := send(t, h, http.MethodPost, "/api/backups/not-a-backup", map[string]any{"password": "a-new-password-1"}, session, csrf); code != http.StatusBadRequest {
		t.Fatalf("no such backup: %d %v", code, b)
	}
	code, b := send(t, h, http.MethodPost, "/api/backups/"+name, map[string]any{"password": "a-new-password-1"}, session, csrf)
	if code != http.StatusOK || b["restarting"] != true || !strings.Contains(fmt_(b["message"]), "Everyone is signed out") ||
		b["olderBackup"] != nil { // this HOPS's own form: nothing to convert at the restart (3.6b review S7)
		t.Fatalf("restore: %d %v", code, b)
	}
	select {
	case <-r.ShutdownRequested():
	case <-time.After(5 * time.Second):
		t.Fatal("no restart was asked for")
	}
	listed := backupsListed(t, h, session)
	if listed["pendingRestore"] != true {
		t.Fatalf("not waiting: %v", listed["pendingRestore"])
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason = 'before-restore' AND pinned = 1`); n != 1 {
		t.Fatalf("%d pinned safety backups", n)
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/pending-restore", nil, session, csrf); code != http.StatusOK {
		t.Fatalf("cancel: %d %v", code, b)
	}
	if backupsListed(t, h, session)["pendingRestore"] == true {
		t.Fatal("still waiting after Cancel")
	}
	if code, _ := send(t, h, http.MethodDelete, "/api/backups/pending-restore", nil, session, csrf); code != http.StatusNotFound {
		t.Fatalf("cancel again: %d", code)
	}
}

// Phase 3.6b: a copy of a damaged database kept beside hops.db is listed, downloads as it is only when asked
// (junk can't be scrubbed: 409 first), and Delete removes it.
func TestBackupsTablesDamagedCopyIsListedDownloadedAndDeleted(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	const name = "hops.db.damaged-2026-11-25_05-00-00"
	if err := os.WriteFile(filepath.Join(r.config.DataDir, name), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	copies := listOf(backupsListed(t, h, session), "damagedCopies")
	if len(copies) != 1 || copies[0]["name"] != name || !strings.HasSuffix(fmt_(copies[0]["createdAt"]), "Z") {
		t.Fatalf("listed: %v", copies)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/damaged-copy?name="+name, nil, session, csrf))
	if w.Code != http.StatusConflict {
		t.Fatalf("scrubbed download of junk: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/damaged-copy?name="+name+"&raw=1", nil, session, csrf))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("download as it is: %d %s", w.Code, w.Header())
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/damaged-copy?name="+name, nil, session, csrf); code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, b)
	}
	if _, err := os.Stat(filepath.Join(r.config.DataDir, name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the copy after Delete: %v", err)
	}
	if code, _ := send(t, h, http.MethodDelete, "/api/backups/damaged-copy?name="+name, nil, session, csrf); code != http.StatusNotFound {
		t.Fatalf("delete again: %d", code)
	}
}

// Task 9.02 (A02-3): a cleaned copy HOPS couldn't make is never answered as the damage (409, which offers the copy with
// its secrets), and a data folder it can't look in never as a copy that has gone (404).
func TestADamagedCopyHOPSCouldntMakeOrLookForIsSaidSo(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	const name = "hops.db.damaged-2026-11-25_05-00-00"
	dir := t.TempDir()
	for _, f := range []string{name, "backups"} { // a file where the backups folder should be
		if err := os.WriteFile(filepath.Join(dir, f), []byte("not a database"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const check = " Check that HOPS can use its data folder " + plainerr.DataFolderWhere
	for _, c := range []struct{ what, dataDir, method, want string }{
		{"no folder to make it in", dir, http.MethodGet, "HOPS couldn't make its download file." + check +
			", then click the down-arrow button (Download) on its row again."},
		{"can't look", filepath.Join(dir, name), http.MethodGet, "HOPS couldn't look for it in its data folder." + check + ", then reload the page."},
		{"can't look, Delete", filepath.Join(dir, name), http.MethodDelete, "HOPS couldn't look for it in its data folder." + check + ", then reload the page."},
	} {
		r.backups = store.NewBackupService(nil, c.dataDir, nil, nil)
		code, b := send(t, h, c.method, "/api/backups/damaged-copy?name="+name, nil, session, csrf)
		if code != http.StatusInternalServerError || b["error"] != c.want {
			t.Errorf("%s: %d %q, want 500 %q", c.what, code, b["error"], c.want)
		}
	}
}

// The backup's unpacked file a restore that failed at a start set aside is listed with the damaged copies, with
// its journal: a scrubbed Download (named as such) and Delete, which removes the journal too (3.6b review S2).
func TestBackupsTablesTheSetAsideRestoreIsListedDownloadedAndDeleted(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	const name = "hops.db.restore-failed"
	kept := filepath.Join(r.config.DataDir, name)
	if _, err := db.ExecContext(t.Context(), `VACUUM INTO ?`, kept); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kept+"-journal", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	copies := listOf(backupsListed(t, h, session), "damagedCopies")
	if len(copies) != 1 || copies[0]["name"] != name || copies[0]["restoreFailed"] != true ||
		!strings.HasSuffix(fmt_(copies[0]["createdAt"]), "Z") {
		t.Fatalf("listed: %v", copies)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/damaged-copy?name="+name, nil, session, csrf))
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "hops-restore-that-failed-") {
		t.Fatalf("scrubbed download: %d %v %s", w.Code, w.Header(), w.Body.String())
	}
	if code, b := send(t, h, http.MethodDelete, "/api/backups/damaged-copy?name="+name, nil, session, csrf); code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, b)
	}
	for _, p := range []string{kept, kept + "-journal"} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s after Delete: %v", filepath.Base(p), err)
		}
	}
}

// A backup file HOPS has no row for downloads as it is (so it can be added back with Add a backup from a file),
// named by the one namer; a name HOPS lists, or no such file, is refused (3.6b review S3).
func TestBackupsTablesALeftoverBackupFileDownloads(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	listedName := made["name"].(string)
	const name = "hops-backup-2026-11-20_10-00-00Z-by-you.db.gz"
	if err := os.WriteFile(filepath.Join(r.config.DataDir, "backups", name), []byte("the file as it is"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/leftover?name="+name, nil, session, csrf))
	if w.Code != http.StatusOK || w.Body.String() != "the file as it is" ||
		!strings.Contains(w.Header().Get("Content-Disposition"), `filename="hops-backup-file-`) ||
		!strings.Contains(w.Header().Get("Content-Disposition"), `.db.gz"`) {
		t.Fatalf("download: %d %v %q", w.Code, w.Header(), w.Body.String())
	}
	for _, n := range []string{listedName, "hops-backup-2026-11-21_10-00-00Z-by-you.db.gz", "../hops.db"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/leftover?name="+n, nil, session, csrf))
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", n, w.Code)
		}
	}
}

// Every change to the tables is backed up first: one backup for the change, listed; a second change made at once
// has its own.
func TestBackupsTablesBackupBeforeEachChange(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	index, _ := store.Index(t.Context(), db)
	d := wireOf(t, h, session, index[0].ID)
	code, body := send(t, h, http.MethodPut, "/api/dashboards/"+index[0].ID, saveBody(d, d["revision"]), session, csrf)
	if code != http.StatusOK || fmt_(body["warning"]) != "" {
		t.Fatalf("save: %d %v", code, body)
	}
	rows := backupRows(backupsListed(t, h, session))
	if len(rows) != 1 || rows[0]["reason"] != "before-save" || rows[0]["pinned"] != false {
		t.Fatalf("listed: %v", rows)
	}
	// Reading, and the backups' own buttons, make none.
	backupsListed(t, h, session)
	send(t, h, http.MethodPatch, "/api/backups/"+rows[0]["name"].(string), map[string]any{"pinned": true}, session, csrf)
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 1 {
		t.Fatalf("%d backups", n)
	}
}

// The daily clean-up is the tables' own: the unpinned backups beyond the number go, row and file together, and
// a pinned one stays.
func TestBackupsTablesDailyCleanup(t *testing.T) {
	r, _, db := tablesInstall(t, "v2_basic.v31.json")
	pinned, err := r.backups.Make(t.Context(), store.BackupByYou, "")
	if err != nil {
		t.Fatal(err)
	}
	r.backups.SetKeep(func() store.BackupKeep { return store.BackupKeep{Count: 100} })
	var names []string
	for range 3 {
		made, err := r.backups.Make(t.Context(), store.BackupBeforeSave, "")
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, made.Backup.FileName)
	}
	r.backups.SetKeep(func() store.BackupKeep { return store.BackupKeep{Count: 1} })
	r.backupCleanupOnce()
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason = 'before-save'`); n != 1 {
		t.Fatalf("%d before-save backups after the daily clean-up", n)
	}
	dir := filepath.Join(r.config.DataDir, "backups")
	for _, gone := range names[:2] {
		if _, err := os.Stat(filepath.Join(dir, gone)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: %v", gone, err)
		}
	}
	for _, kept := range []string{names[2], pinned.Backup.FileName} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Fatalf("kept: %v", err)
		}
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE pinned = 1`); n != 2 { // yours, and the install's upgrade backup
		t.Fatalf("%d pinned backups left", n)
	}
}

// A change that is refused (a bad request, a dashboard no longer there, a stale revision, a built-in icon or
// category) makes no backup and deletes none in a clean-up: with Number of backups kept at 1, the one backup of
// a real save is still there after every refusal, and no other backup or file was added.
func TestBackupsTablesRefusedChangeTakesNoBackup(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	r.backups.SetKeep(func() store.BackupKeep { return store.BackupKeep{Count: 1} })
	index, _ := store.Index(t.Context(), db)
	id := index[0].ID
	d := wireOf(t, h, session, id)
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/"+id, saveBody(d, d["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	before := backupRows(backupsListed(t, h, session))
	if len(before) != 1 {
		t.Fatalf("after the real save: %v", before)
	}
	kept := before[0]["name"].(string)
	dir := filepath.Join(r.config.DataDir, "backups")
	files := func() int {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		return len(entries)
	}
	nFiles := files()
	rows := tableCount(t, db, `SELECT count(*) FROM backups`)
	for _, c := range []struct {
		method, path string
		body         any
		want         int
	}{
		{http.MethodPut, "/api/dashboards/" + id, saveBody(d, d["revision"]), http.StatusConflict}, // stale revision
		{http.MethodDelete, "/api/dashboards/" + id, nil, http.StatusBadRequest},                   // no revision
		{http.MethodDelete, "/api/dashboards/no-such-dashboard?revision=1", nil, http.StatusNotFound},
		{http.MethodDelete, "/api/icons/mdi:account", nil, http.StatusBadRequest},
		{http.MethodDelete, "/api/icon-categories/media", nil, http.StatusBadRequest},
	} {
		code, body := send(t, h, c.method, c.path, c.body, session, csrf)
		if code != c.want {
			t.Fatalf("%s %s: %d %v", c.method, c.path, code, body)
		}
		after := backupRows(backupsListed(t, h, session))
		if len(after) != 1 || after[0]["name"] != kept {
			t.Fatalf("after the refused %s %s, the backups are %v (the real save's %s should be the only one)", c.method, c.path, after, kept)
		}
		if n := files(); n != nFiles {
			t.Fatalf("after the refused %s %s: %d files in the backups folder, %d before", c.method, c.path, n, nFiles)
		}
		if n := tableCount(t, db, `SELECT count(*) FROM backups`); n != rows {
			t.Fatalf("after the refused %s %s: %d backup rows, %d before", c.method, c.path, n, rows)
		}
	}
	// A change that goes ahead still makes its backup, and the clean-up then keeps the number.
	d = wireOf(t, h, session, id)
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/"+id, saveBody(d, d["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("second save: %d %v", code, body)
	}
	if after := backupRows(backupsListed(t, h, session)); len(after) != 1 || after[0]["name"] == kept {
		t.Fatalf("after the second real save: %v", after)
	}
}

// A backup made while HOPS couldn't check its database is said on Settings › Backups (why, and that the file
// itself wasn't checked), not only by the row's mark.
func TestBackupsTablesUncheckedBackupIsSaid(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	r.backups.SetHooks(store.BackupHooks{Check: func() error { return errors.New("database is locked") }})
	if code, b := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf); code != http.StatusOK || b["unchecked"] != true {
		t.Fatalf("create: %d %v", code, b)
	}
	p := problemOf(backupsListed(t, h, session), "database-unchecked")
	if p == nil || p["trigger"] != "backup" || p["fileUnchecked"] != true || !strings.Contains(fmt_(p["reason"]), "couldn't run") {
		t.Fatalf("problems: %v", p)
	}
}

// Task 172 (R3.5 MUST): a new install's automatic clean-ups don't wait; an upgrade that moved 3.0/3.1's three
// backup settings to one number makes the first one wait a day after it, and Settings › Backups says until when.
func TestBackupsTablesFirstCleanUpWaitsADayOnlyAfterTheMove(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	if w := r.backups.Facts().CleanupWaitUntil; w != 0 {
		t.Fatalf("no older backup settings, yet the clean-ups wait until %d", w)
	}
	r2, h2, storeDB := tablesInstall(t, "v2_basic.v31.json")
	at := hopstime.NowMillis() - 3600_000 // upgraded an hour ago
	mustExecAPI(t, storeDB, fmt.Sprintf(`INSERT INTO once_done (name, done_at) VALUES ('first-cleanup-wait', %d)`, at))
	r2.startBackups()
	if w := r2.backups.Facts().CleanupWaitUntil; w != at+store.FirstCleanupWait {
		t.Fatalf("upgraded: waits until %d, want %d", w, at+store.FirstCleanupWait)
	}
	body := backupsListed(t, h2, loginTestUser(t, h2))
	ret, _ := body["retention"].(map[string]any)
	if ret == nil || ret["cleanupWaitUntil"] != hopstime.MillisText(at+store.FirstCleanupWait) {
		t.Fatalf("Settings › Backups isn't told until when: %v", body["retention"])
	}
	// And says so (phase 3.6c): the upgrade's list says until when, and how many the first clean-up deletes.
	_, cfg, _ := getJSON(t, h2, "/api/config?dashboard=", loginTestUser(t, h2))
	up := noticeWithText(t, cfg, "HOPS upgraded your data to") // its one report (round 29)
	var line map[string]any
	for _, l := range up["lines"].([]any) {
		if m := l.(map[string]any); strings.HasPrefix(fmt.Sprint(m["text"]), "The first automatic clean-up of your backups waits until ") && m["topic"] == "Backups" {
			line = m
		}
	}
	if line == nil || line["at"] != hopstime.Stamp(time.UnixMilli(at+store.FirstCleanupWait)) ||
		!strings.Contains(fmt.Sprint(line["text"]), fmt.Sprint(line["atText"])) || !strings.Contains(fmt.Sprint(line["text"]), "As things are now it deletes ") {
		t.Fatalf("the first clean-up's line: %v", up["lines"])
	}
	// A day on, nothing waits.
	mustExecAPI(t, storeDB, fmt.Sprintf(`UPDATE once_done SET done_at = %d WHERE name = 'first-cleanup-wait'`, at-store.FirstCleanupWait))
	r2.startBackups()
	if w := r2.backups.Facts().CleanupWaitUntil; w > hopstime.NowMillis() {
		t.Fatalf("a day after the move it still waits until %d", w)
	}
	_, cfg, _ = getJSON(t, h2, "/api/config?dashboard=", loginTestUser(t, h2))
	if strings.Contains(jsonText(t, cfg["notices"]), "first automatic clean-up of your backups waits until") {
		t.Fatal("the line stays once nothing waits")
	}
}

// Phase 3.6c: a restore the start couldn't apply is the store's notice; Settings › Backups lists it as it always
// has (the page frames it with the backup's time), with its technical cause behind Details.
func TestBackupsTablesListTheStoresRestoreFailed(t *testing.T) {
	_, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	madeAt := hopstime.NowMillis() - 7200_000
	err := &restoreswap.StagedNotUsable{Err: &store.RestoreStepFailed{Step: store.RestoreStepSwap, Err: errors.New("rename: permission denied")},
		KeptAs: "hops.db.restore-failed"}
	if e := store.RaiseRestoreFailed(t.Context(), storeDB, err, madeAt, hopstime.NowMillis()); e != nil {
		t.Fatal(e)
	}
	body := backupsListed(t, h, loginTestUser(t, h))
	ps, _ := body["problems"].([]any)
	if len(ps) == 0 {
		t.Fatalf("no problems: %v", body)
	}
	p := ps[0].(map[string]any)
	if p["kind"] != "restore-failed" || p["backupAt"] != hopstime.Stamp(time.UnixMilli(madeAt)) ||
		p["detail"] != nil || // the technical cause is in HOPS's log, never sent (fix round 25)
		fmt.Sprint(p["reason"]) != "HOPS couldn't put it in place of today's data. HOPS is still running on the data it had before. "+
			"Restart HOPS from Settings › Global settings, then on Settings › Backups click the circular-arrow button (Restore) on the backup's row again. The backup's unpacked copy is "+
			"kept in the list on Settings › Backups as \"Restore that failed\", with the down-arrow button (Download) and the bin button (Delete)" {
		t.Fatalf("%v", p)
	}
}

// Review R1 (round 3): Settings › Backups frames a stored notice's words with its own moment, so the words it is
// sent name no moment: the moment is said once, by the page, through the one formatter. And nothing the browser shows
// carries a time HOPS wrote in words itself: the answer names moments only as stamps.
func TestBackupsTablesSayAStoredNoticesMomentOnce(t *testing.T) {
	_, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	raised := time.Date(2026, 12, 5, 9, 0, 1, 0, time.UTC)
	if err := store.RaiseNotice(t.Context(), storeDB, store.NewNotice{Kind: "restore-recovered", Subject: "undone",
		At: raised.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	body := backupsListed(t, h, loginTestUser(t, h))
	var got map[string]any
	for _, p := range listOf(body, "problems") {
		if p["kind"] == "restore-recovered" {
			got = p
		}
	}
	want := "A restore was interrupted, so HOPS undid it when it started again: your data is as it was before the " +
		"restore. Try the restore again on Settings › Backups"
	if got == nil || got["reason"] != want || got["at"] != hopstime.Stamp(raised) {
		t.Fatalf("the page's row: %v\nwant reason %q", got, want)
	}
	if all := jsonText(t, body); strings.Contains(all, hopstime.Words(raised)) || strings.Contains(all, store.MomentMark) {
		t.Fatalf("a moment in words in the answer: %s", all)
	}
}

// Phase 3.6e (review 3.6c list L2): the old files HOPS no longer uses are listed with their name and folder, and Delete
// takes them one at a time; anything else is refused, one already gone is "already gone", and a delete that fails says
// why and what to do. (Which old files are listed in each build: the store's tests.)
func TestBackupsTablesOldFilesAreListedAndDeleted(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	tmp := ".outside-copy-77"
	if err := os.WriteFile(filepath.Join(r.config.DataDir, tmp), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldFiles := func() []map[string]any {
		left, _ := backupsListed(t, h, session)["leftovers"].(map[string]any)
		if e, _ := left["oldFilesError"].(string); e != "" {
			t.Fatalf("couldn't list: %s", e)
		}
		if _, ok := left["oldFiles"].([]any); !ok {
			t.Fatalf("no old files list (never left out): %v", left)
		}
		return listOf(left, "oldFiles")
	}
	var found map[string]any
	for _, o := range oldFiles() {
		if o["path"] == tmp {
			found = o
		}
	}
	if found == nil || found["name"] != tmp || found["in"] != "" || found["size"] != float64(4) {
		t.Fatalf("the temporary copy: %v", found)
	}
	for _, rel := range []string{"hops.db", "../x", "backups"} {
		if code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", map[string]any{"kind": "old-file", "name": rel}, session, csrf); code != http.StatusNotFound {
			t.Fatalf("delete of %q: %d %v", rel, code, b)
		}
	}
	// A delete the disk refuses: why, and what to do; the file stays listed.
	r.backups.SetHooks(store.BackupHooks{Remove: func(string) error { return &fs.PathError{Op: "remove", Path: tmp, Err: syscall.EACCES} }})
	code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", map[string]any{"kind": "old-file", "name": tmp}, session, csrf)
	if want := "Couldn't delete the file: HOPS wasn't allowed to delete it, so the file is still there. Check that HOPS can use its data folder " +
		"(About HOPS, ⓘ in the top bar, shows where), then click the bin button (Delete) on its row again."; code != http.StatusInternalServerError || b["error"] != want {
		t.Fatalf("a refused delete: %d %v", code, b)
	}
	r.backups.SetHooks(store.BackupHooks{})
	if code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", map[string]any{"kind": "old-file", "name": tmp}, session, csrf); code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, b)
	}
	// Review 3.6e F7: one already gone is done (the page drops its row), never a red alert.
	if code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", map[string]any{"kind": "old-file", "name": tmp}, session, csrf); code != http.StatusOK {
		t.Fatalf("delete again: %d %v", code, b)
	}
	for _, o := range oldFiles() {
		if o["path"] == tmp {
			t.Fatalf("still listed: %v", o)
		}
	}
	if _, err := os.Stat(filepath.Join(r.config.DataDir, "hops.db")); err != nil {
		t.Fatal(err)
	}
}

// Review 3.6e fixes G6: an empty old folder that now has something in it is refused with its own true words, never
// "already gone, or HOPS uses it now". (A dev build doesn't list the old folders yet: there the name is refused as one
// the list never offers.)
func TestBackupsTablesAnOldFolderThatNowHasFilesIsSaidSo(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	dir := filepath.Join(r.config.DataDir, "attic", "backgrounds")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	left, _ := backupsListed(t, h, session)["leftovers"].(map[string]any)
	listed := false
	for _, o := range listOf(left, "oldFiles") {
		listed = listed || o["path"] == "attic/backgrounds"
	}
	if err := os.WriteFile(filepath.Join(dir, "new.png"), []byte("n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", map[string]any{"kind": "old-file", "name": "attic/backgrounds"}, session, csrf)
	if !listed {
		if code != http.StatusNotFound {
			t.Fatalf("a dev build's old folder: %d %v", code, b)
		}
		return
	}
	want := "Couldn't delete the folder: it now has files in it, so HOPS left it as it was. The list below is up to date: " +
		"its files are listed one by one."
	if code != http.StatusConflict || b["error"] != want {
		t.Fatalf("got %d %q\nwant %d %q", code, b["error"], http.StatusConflict, want)
	}
}

// Review 3.6e fixes G4: Delete of an old file whose old folder is a link to a place HOPS can't reach now says so, and
// what to do: never "Deleted", never the data folder. (A dev build doesn't list the old folders yet: there the name is
// refused as one the list never offers.)
func TestBackupsTablesAnOldFileHOPSCantReachIsNeverDeleted(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	disk := t.TempDir()
	if err := os.MkdirAll(filepath.Join(disk, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(disk, "icons", "a.png"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(disk, "icons"), filepath.Join(r.config.DataDir, "icons")); err != nil {
		t.Fatal(err)
	}
	left, _ := backupsListed(t, h, session)["leftovers"].(map[string]any)
	listed := false
	for _, o := range listOf(left, "oldFiles") {
		listed = listed || o["path"] == "icons/a.png"
	}
	away := disk + "-away"
	if err := os.Rename(disk, away); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(away, disk) })
	code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", map[string]any{"kind": "old-file", "name": "icons/a.png"}, session, csrf)
	if !listed {
		if code != http.StatusNotFound {
			t.Fatalf("a dev build's old file: %d %v", code, b)
		}
		return
	}
	want := "Couldn't delete the file: that folder links to a disk HOPS can't reach, so the file is still there. Check that " +
		"the disk is connected, then click the bin button (Delete) on its row again."
	if code != http.StatusConflict || b["error"] != want {
		t.Fatalf("got %d %q\nwant %d %q", code, b["error"], http.StatusConflict, want)
	}
	if _, err := os.Stat(filepath.Join(away, "icons", "a.png")); err != nil {
		t.Fatalf("the file: %v", err)
	}
}

// Review 3.6e-g H7: an old folder that is a link to a folder HOPS isn't allowed to open is said so (never "connect the
// disk"), on its row and in Delete's and Download's answers.
func TestBackupsTablesAnOldFolderHOPSMayNotOpenIsSaidSo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Log("running as root: permissions can't be tested")
		return
	}
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	private := filepath.Join(t.TempDir(), "private")
	if err := os.MkdirAll(filepath.Join(private, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(private, "icons", "a.png"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(private, "icons"), filepath.Join(r.config.DataDir, "icons")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(private, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(private, 0o755) })
	left, _ := backupsListed(t, h, session)["leftovers"].(map[string]any)
	if left["oldFilesError"] != nil {
		t.Fatalf("the list failed: %v", left["oldFilesError"])
	}
	var row map[string]any
	for _, o := range listOf(left, "oldFiles") {
		if o["path"] == "icons" {
			row = o
		}
	}
	if row == nil { // a dev build doesn't list the old folders yet
		return
	}
	if row["unreachable"] != "denied" || row["unreachableWords"] != "HOPS isn't allowed to open the folder this links to, "+
		"so its old files can't be listed: let HOPS read that folder, then reload the page" {
		t.Fatalf("the row: %v", row)
	}
	code, b := send(t, h, http.MethodDelete, "/api/backups/leftover", map[string]any{"kind": "old-file", "name": "icons/a.png"}, session, csrf)
	want := "Couldn't delete the file: HOPS isn't allowed to open the folder that folder links to, so the file is still " +
		"there. Let HOPS change it, then click the bin button (Delete) on its row again."
	if code != http.StatusConflict || b["error"] != want {
		t.Fatalf("Delete: %d %q\nwant %q", code, b["error"], want)
	}
}

// Review 3.6e fixes G9: an old picture that may be the only copy downloads from its row, admin only, as it is, named
// as every download is; only a listed old picture file, nothing outside the data folder. (A dev build doesn't list the
// old folders yet: there every name is refused.)
func TestBackupsTablesAnOldPictureDownloadsAndNothingElse(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	pic := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), "mine"...)
	dir := r.config.DataDir
	if err := os.MkdirAll(filepath.Join(dir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "icons", "router.png"), pic, 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outside, pic, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "icons", "link.png")); err != nil {
		t.Fatal(err)
	}
	// Review 3.6e-h J2: a picture only an older backup used is never downloaded, real picture or not (owner, 2026-12-10, H4).
	for _, rel := range []string{"attic/icons/old.png", "backups/.images/b1/icons/old.png"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, pic, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Review 3.6e-h J1 (owner, 2026-12-10, "a"): a released HOPS named an uploaded icon by a code; where HOPS still knows
	// the icon's name (its own list, by the file's bytes), the download is named after it, made safe for a file name.
	named := map[string]string{} // old file → the download's header
	if r.storeDB != nil {
		pics := store.NewPictures(filepath.Join(dir, "pictures"))
		for i, n := range []struct{ name, header string }{
			{"Router", `attachment; filename=Router.png`},
			{"Rack 2: Router/Switch*", `attachment; filename="Rack 2 Router Switch.png"`},
			{"Mein Gerät", `attachment; filename*=utf-8''Mein%20Ger%C3%A4t.png`},
		} {
			b := append(append([]byte{}, pic...), n.name...)
			a, err := pics.AddIcon(context.Background(), r.storeDB, store.NewPicture{AddedBy: store.AddedByUpload, Bytes: b, Name: n.name})
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(b)
			if err := os.Remove(filepath.Join(dir, "pictures", hex.EncodeToString(sum[:])+".png")); err != nil { // HOPS's copy lost
				t.Fatalf("%v (%v)", err, a)
			}
			code := "icons/3fa9c0e1d2b34f5a6b7c8d9e0f1a2b3" + strconv.Itoa(i) + ".png"
			if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(code)), b, 0o600); err != nil {
				t.Fatal(err)
			}
			named[code] = n.header
		}
	}
	get := func(name string, signedIn bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		target := "/api/backups/leftover?kind=old-file&name=" + url.QueryEscape(name)
		if signedIn {
			h.ServeHTTP(w, authedRequest(http.MethodGet, target, nil, session, csrf))
		} else {
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
		}
		return w
	}
	if w := get("icons/router.png", false); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "mine") {
		t.Fatalf("a visitor: %d %q", w.Code, w.Body.String())
	}
	left, _ := backupsListed(t, h, session)["leftovers"].(map[string]any)
	var row map[string]any
	for _, o := range listOf(left, "oldFiles") {
		if o["path"] == "icons/router.png" {
			row = o
		}
	}
	refused := []string{"icons/link.png", "icons", "hops.db", "../x", "icons/../hops.db", "/etc/passwd", "backups",
		"attic/icons/old.png", "backups/.images/b1/icons/old.png"}
	if row == nil { // a dev build
		refused = append(refused, "icons/router.png")
	} else {
		if row["ownCopy"] != "none" || row["picture"] != "icon" || row["ext"] != "png" {
			t.Fatalf("the row: %v", row)
		}
		w := get("icons/router.png", true)
		if w.Code != http.StatusOK || w.Body.String() != string(pic) ||
			w.Header().Get("Content-Disposition") != `attachment; filename=router.png` { // no name HOPS knows: its own (J1)
			t.Fatalf("download: %d %v %q", w.Code, w.Header(), w.Body.String())
		}
		if len(named) != 3 {
			t.Fatalf("named: %v", named)
		}
		for code, header := range named {
			if w := get(code, true); w.Code != http.StatusOK || w.Header().Get("Content-Disposition") != header {
				t.Errorf("%s: %d %q, want %q", code, w.Code, w.Header().Get("Content-Disposition"), header)
			}
		}
	}
	for _, n := range refused {
		w := get(n, true)
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "mine") {
			t.Fatalf("%s: %d %q", n, w.Code, w.Body.String())
		}
	}
	// Review 3.6e-g H2, H3: a file HOPS can't read is said of the download, with one lead and the data-folder sentence.
	if row != nil && os.Geteuid() != 0 {
		file := filepath.Join(dir, "icons", "router.png")
		if err := os.Chmod(file, 0); err != nil {
			t.Fatal(err)
		}
		w := get("icons/router.png", true)
		_ = os.Chmod(file, 0o600)
		var b map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &b)
		want := "Couldn't download the file: HOPS couldn't read it. Check that HOPS can use its " +
			"data folder (About HOPS, ⓘ in the top bar, shows where), then click the " +
			"down-arrow button (Download) on its row again."
		if w.Code != http.StatusInternalServerError || b["error"] != want {
			t.Fatalf("unreadable: %d %q\nwant %q", w.Code, b["error"], want)
		}
	}
	if w := get("icons/gone.png", true); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(),
		"That file isn't in HOPS's data folder any more, or isn't a picture HOPS can download, so nothing was downloaded. The list below is up to date.") {
		t.Fatalf("gone: %d %q", w.Code, w.Body.String())
	}
}

// Temporary files the start's sweep couldn't remove from the backups folder are said on Settings ›
// Backups and as a notice, from the backups' own fact (never the old manager's), in the same words.
func TestBackupsTablesTempFilesLeftAreSaidOnThePageAndAsANotice(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, _ := loginTestUserWithCSRF(t, h)
	stuck := filepath.Join(r.backups.Dir(), ".making-stuck")
	if err := os.MkdirAll(filepath.Join(stuck, "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(stuck, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) })
	if err := r.backups.SweepBackupTemps(); err == nil {
		t.Fatal("setup: the sweep removed the stuck folder")
	}
	const lead = "HOPS couldn't remove the temporary files left in its backups folder by an interrupted backup, upload or download"
	var onPage bool
	for _, p := range listOf(backupsListed(t, h, session), "problems") {
		onPage = onPage || (p["kind"] == dbcheck.ProblemTempFilesLeft && strings.HasPrefix(fmt_(p["reason"]), lead))
	}
	if !onPage {
		t.Fatalf("not on Settings › Backups: %v", backupsListed(t, h, session)["problems"])
	}
	var said bool
	for _, n := range r.backupNotices(true) {
		said = said || strings.HasPrefix(n.Text, lead)
	}
	if !said {
		t.Fatalf("no notice: %+v", r.backupNotices(true))
	}
}

// A backup added with no known making time is named on the page as added, never by a made-up making time (layout
// review #14, Task 5.A3b): every answer that names a backup by its time says so.
func TestABackupWithNoKnownTimeIsSaidSoWhereverItIsNamed(t *testing.T) {
	b := store.Backup{FileName: "hops-backup-x_uploaded.db.gz", MadeAt: 1800000003000, Reason: "added", MadeAtUnknown: true}
	if got := backupNamed(b); !got.MadeAtUnknown || got.CreatedAt != hopstime.MillisText(b.MadeAt) {
		t.Errorf("the backup HOPS already has: %+v", got)
	}
	if got := backupDeletion(b, "older"); !got.MadeAtUnknown || got.CreatedAt != hopstime.MillisText(b.MadeAt) {
		t.Errorf("a backup the clean-up would delete: %+v", got)
	}
	if got := notDeleted([]store.RotationFailure{{FileName: b.FileName, MadeAt: b.MadeAt, Reason: b.Reason, MadeAtUnknown: true}}); len(got) != 1 || !got[0].MadeAtUnknown {
		t.Errorf("a backup the clean-up couldn't delete: %+v", got)
	}
}

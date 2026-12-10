package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review 3.6e-j L4 (R2): when HOPS can't read its list of icons while finding an old picture's name, the Download
// answers 500 with its plain words and sends no bytes: never the file under its code name.
func TestAnOldPicturesDownloadFailsWhenItsNameCantBeRead(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	dir := r.config.DataDir
	b := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), "router"...)
	if _, err := store.NewPictures(filepath.Join(dir, "pictures")).AddIcon(context.Background(), r.storeDB,
		store.NewPicture{AddedBy: store.AddedByUpload, Bytes: b, Name: "Router"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "icons", "3fa9.png"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	listed := false // a dev build doesn't list the old folders yet: there every name is refused
	left, _ := backupsListed(t, h, session)["leftovers"].(map[string]any)
	for _, o := range listOf(left, "oldFiles") {
		listed = listed || o["path"] == "icons/3fa9.png"
	}
	if _, err := r.storeDB.Exec(`ALTER TABLE icons RENAME TO icons_away`); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/backups/leftover?kind=old-file&name="+url.QueryEscape("icons/3fa9.png"), nil, session, csrf))
	var got map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	want := "Couldn't download the file: HOPS couldn't read its list of icons. Check that HOPS can use its data folder " +
		"(About HOPS, ⓘ in the top bar, shows where), then click the down-arrow button (Download) on its row again."
	if !listed {
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "router") {
			t.Fatalf("a dev build: %d %q", w.Code, w.Body.String())
		}
		return
	}
	if w.Code != http.StatusInternalServerError || got["error"] != want || strings.Contains(w.Body.String(), "router") ||
		w.Header().Get("Content-Disposition") != "" {
		t.Fatalf("%d %v %q\nwant %q", w.Code, w.Header(), w.Body.String(), want)
	}
}

// Review 3.6e-j L5 (R29, R5): "(About HOPS, ⓘ in the top bar, shows where)" sits straight after "data folder", so it
// says where the data folder is, not where the backups are.
func TestTheBackupsFolderNoticesSayWhereTheDataFolderIs(t *testing.T) {
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	const missing = "HOPS's backups folder is missing from its data folder (About HOPS, ⓘ in the top bar, shows where), so " +
		"there are no backups. Create backup, above, makes the folder again with a new backup."
	got := listingProblems(nil, database.BackupListing{FolderMissing: true}, nil, false, now)
	if len(got) != 1 || got[0].Reason != missing {
		t.Errorf("the old list, folder missing: %+v", got)
	}

	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, _ := loginTestUserWithCSRF(t, h)
	reasons := func() []string {
		var out []string
		for _, p := range listOf(backupsListed(t, h, session), "problems") {
			out = append(out, p["reason"].(string))
		}
		return out
	}
	if err := os.RemoveAll(filepath.Join(r.config.DataDir, "backups")); err != nil {
		t.Fatal(err)
	}
	const rows = "HOPS's backups folder isn't in its data folder (About HOPS, ⓘ in the top bar, shows where), so none of " +
		"the backups listed below can be restored or downloaded. If it was moved, or the disk it is on isn't connected, put " +
		"it back and reload this page. If it is gone for good, Create backup, above, makes the folder again with a new backup."
	if got := reasons(); !hasLine(got, rows) {
		t.Errorf("folder missing, with rows: %q\nwant %q", got, rows)
	}
	if _, err := r.storeDB.Exec(`DELETE FROM backups`); err != nil {
		t.Fatal(err)
	}
	if got := reasons(); !hasLine(got, missing) {
		t.Errorf("folder missing, no rows: %q\nwant %q", got, missing)
	}
}

func hasLine(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

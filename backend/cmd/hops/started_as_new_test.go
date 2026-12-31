package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 8.39 (owner, 2026-12-29): a start that finds no dashboards makes a new HOPS, as it always has; when the backups
// folder already holds backups from before, the signed-in admin is told, and where to restore one. A database emptied
// by accident looks the same as a first start, and the backups are what tells them apart.

const startedAsNew = "started-as-new"

// putBackupsFolder makes dir's backups folder with files in it.
func putBackupsFolder(t *testing.T, dir string, files ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, "backups", f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// startedAsNewSaid is the subject of each such notice the start left to say.
func startedAsNewSaid(st started) []string {
	var out []string
	for _, n := range st.Outcome.Notices {
		if n.Kind == startedAsNew {
			out = append(out, n.Subject)
		}
	}
	return out
}

func TestANewInstallSaysTheBackupsFromBeforeItFound(t *testing.T) {
	three := []string{"hops-backup-2026-10-01_09-00-00Z_startup.db.gz", "hops-backup-2026-10-02_09-00-00Z_manual.db.gz", "hops-backup-2026-10-03_09-00-00Z_manual.db"}
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  string // the notice's subject; "" for no notice
	}{
		{"no backups folder", func(*testing.T, string) {}, ""},
		{"an empty backups folder", func(t *testing.T, dir string) { putBackupsFolder(t, dir) }, ""},
		{"only files that aren't backups", func(t *testing.T, dir string) {
			putBackupsFolder(t, dir, "readme.txt", "hops.db", ".hops-backup-x.db.gz.tmp")
			if err := os.Mkdir(filepath.Join(dir, "backups", "hops-backup-folder.db.gz"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, ""},
		{"1 backup", func(t *testing.T, dir string) { putBackupsFolder(t, dir, three[0], "readme.txt") }, "1"},
		{"3 backups", func(t *testing.T, dir string) { putBackupsFolder(t, dir, three...) }, "3"},
		{"a backups folder it can't look in", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "backups"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "no-look"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			c.setup(t, dir)
			logs := captureStartLogs(t)
			st := runStart(t, dir, "3.2.0")
			if st.Unsafe != nil || st.Outcome.Failed || dashboardsIn(t, st.Store) != 2 {
				t.Fatalf("HOPS didn't start as new: %+v %+v", st.Unsafe, st.Outcome)
			}
			if got := strings.Join(startedAsNewSaid(st), ","); got != c.want {
				t.Fatalf("said %q, want %q", got, c.want)
			}
			// The log's own line: Info for a true first install, else a warning.
			warned, informed := strings.Contains(logs.String(), "level=WARN"), strings.Contains(logs.String(), `level=INFO msg="made a new install"`)
			if warned != (c.want != "") || informed != (c.want == "") {
				t.Fatalf("warned %v, informed %v: %s", warned, informed, logs)
			}
			// A later start isn't new, so it finds nothing to say again, though the start-up backup is there now.
			makeStartBackup(store.SharedBackups(st.Store, dir))
			_ = st.Store.Close()
			if again := runStart(t, dir, "3.2.0"); len(startedAsNewSaid(again)) != 0 {
				t.Fatalf("a later start said it again: %+v", again.Outcome.Notices)
			}
		})
	}
}

// The count is what Settings › Backups lists under the list as files HOPS has no details of: one rule, not two.
func TestTheBackupsFromBeforeAreTheOnesThePageLists(t *testing.T) {
	dir := t.TempDir()
	putBackupsFolder(t, dir, "hops-backup-a.db.gz", "hops-backup-b.db", "hops-backup-c.zip", "notes.txt")
	st := runStart(t, dir, "3.2.0")
	backups := store.SharedBackups(st.Store, dir)
	makeStartBackup(backups)
	list, err := backups.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := startedAsNewSaid(st); len(list.FilesWithNoRow) != 2 || len(got) != 1 || got[0] != "2" {
		t.Fatalf("said %v; the page lists %+v", got, list.FilesWithNoRow)
	}
}

// servedAs is HOPS serving dir's started data, asked as main serves it.
type servedAs struct {
	t *testing.T
	h http.Handler
}

func serveStarted(t *testing.T, dir string, st started) servedAs {
	t.Helper()
	cfg := &config.Config{DataDir: dir}
	settingsSvc, unreadable := openSettingsAtStart(dir, st.Store)
	if unreadable != nil {
		t.Fatalf("%+v", unreadable)
	}
	orch := discovery.NewOrchestrator(store.ScanSink{DB: st.Store}, settingsSvc)
	r, h := api.NewRouter(st.Store, newSignIns(st.Store), cfg, settingsSvc, time.Now(), orch)
	t.Cleanup(r.Stop)
	r.SetUpgradeOutcome(st.Outcome)
	giveParts(r, st.Store, settingsSvc)
	return servedAs{t, h}
}

func (s servedAs) ask(method, path, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	s.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1"
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
		if c.Name == "hops_csrf" {
			req.Header.Set("X-CSRF-Token", c.Value)
		}
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, req)
	return w
}

type servedNotice struct {
	ID, Kind, Text, Level string
	Sticky                bool
	Link                  *struct{ Href, Label string }
}

// notices are the started-as-new notices GET /api/config answers.
func (s servedAs) notices(cookies []*http.Cookie) []servedNotice {
	s.t.Helper()
	w := s.ask(http.MethodGet, "/api/config", "", cookies)
	var body struct{ Notices []servedNotice }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil {
		s.t.Fatalf("GET /api/config: %d %s", w.Code, w.Body)
	}
	var out []servedNotice
	for _, n := range body.Notices {
		if n.Kind == startedAsNew {
			out = append(out, n)
		}
	}
	if len(out) == 0 && strings.Contains(w.Body.String(), "HOPS started as a new HOPS") {
		s.t.Fatalf("said under another kind: %s", w.Body)
	}
	return out
}

const adminPasswordHere = "a-password-of-the-admin"

// signedIn is the admin's cookies, with a password of the admin's own.
func (s servedAs) signedIn(st started) []*http.Cookie {
	s.t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(adminPasswordHere), bcrypt.MinCost)
	if err != nil {
		s.t.Fatal(err)
	}
	if err := store.SetAdmin(context.Background(), st.Store, store.Admin{Username: "admin", PasswordHash: string(h)}); err != nil {
		s.t.Fatal(err)
	}
	w := s.ask(http.MethodPost, "/api/auth/login", `{"password":"`+adminPasswordHere+`"}`, nil)
	if w.Code != http.StatusOK {
		s.t.Fatalf("sign in: %d %s", w.Code, w.Body)
	}
	return w.Result().Cookies()
}

// Only the signed-in admin sees it, as a warning with a Dismiss and the way to the page; it is still there after a
// restart, and once dismissed it stays away.
func TestTheStartedAsNewNoticeStaysUntilDismissed(t *testing.T) {
	dir := t.TempDir()
	putBackupsFolder(t, dir, "hops-backup-a.db.gz", "hops-backup-b.db.gz", "hops-backup-c.db.gz")
	restart := func(st started) started {
		t.Helper()
		if err := st.Store.Close(); err != nil {
			t.Fatal(err)
		}
		return runStart(t, dir, "3.2.0")
	}
	st := runStart(t, dir, "3.2.0")
	s := serveStarted(t, dir, st)
	if got := s.notices(nil); len(got) != 0 {
		t.Fatalf("a visitor is told: %+v", got)
	}
	got := s.notices(s.signedIn(st))
	if len(got) != 1 || got[0].Level != "warning" || got[0].Sticky || !strings.Contains(got[0].Text, "its data folder held 3 backups from before, but no dashboards.") ||
		got[0].Link == nil || got[0].Link.Href != "/settings/backups" {
		t.Fatalf("%+v", got)
	}

	st = restart(st)
	s = serveStarted(t, dir, st)
	admin := s.signedIn(st)
	got = s.notices(admin)
	if len(got) != 1 {
		t.Fatalf("after a restart: %+v", got)
	}
	if w := s.ask(http.MethodPost, "/api/notices/"+got[0].ID+"/dismiss", "", admin); w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", w.Code, w.Body)
	}
	if got := s.notices(admin); len(got) != 0 {
		t.Fatalf("dismissed, and still there: %+v", got)
	}
	st = restart(st)
	s = serveStarted(t, dir, st)
	if got := s.notices(s.signedIn(st)); len(got) != 0 {
		t.Fatalf("dismissed, and back after a restart: %+v", got)
	}
}

// A restore ends it, and so does a factory reset; neither makes the next start a new one, so nothing brings it back.
func TestTheStartedAsNewNoticeGoesWithARestoreOrAFactoryReset(t *testing.T) {
	stored := func(st started) int {
		t.Helper()
		var n int
		if err := st.Store.QueryRow(`SELECT count(*) FROM notices WHERE kind = ?`, startedAsNew).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	begin := func(t *testing.T) (string, started) {
		t.Helper()
		dir := t.TempDir()
		putBackupsFolder(t, dir, "hops-backup-a.db.gz")
		st := runStart(t, dir, "3.2.0")
		serveStarted(t, dir, st)
		if stored(st) != 1 {
			t.Fatal("the notice wasn't kept")
		}
		return dir, st
	}
	t.Run("restore", func(t *testing.T) {
		dir, st := begin(t)
		made, err := store.SharedBackups(st.Store, dir).Make(context.Background(), store.BackupByYou, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Store.Close(); err != nil {
			t.Fatal(err)
		}
		stageIn(t, dir, func(*store.BackupService) string { return made.Backup.FileName })
		r, unsafe := applyRestoreAtStart(context.Background(), dir, "3.2.0", noFetch)
		if unsafe != nil || r.Err != nil || !r.applied() {
			t.Fatalf("%+v %+v", unsafe, r)
		}
		after := runStart(t, dir, "3.2.0")
		if len(startedAsNewSaid(after)) != 0 || stored(after) != 0 {
			t.Fatalf("after a restore: said %v, kept %d", startedAsNewSaid(after), stored(after))
		}
	})
	t.Run("factory reset", func(t *testing.T) {
		dir, st := begin(t)
		if _, err := store.SharedBackups(st.Store, dir).FactoryReset(context.Background(), store.FactoryResetOptions{}); err != nil {
			t.Fatal(err)
		}
		if n := stored(st); n != 0 {
			t.Fatalf("%d kept after a factory reset", n)
		}
		_ = st.Store.Close()
		after := runStart(t, dir, "3.2.0")
		if len(startedAsNewSaid(after)) != 0 || stored(after) != 0 {
			t.Fatalf("the start after a factory reset: said %v, kept %d", startedAsNewSaid(after), stored(after))
		}
	})
}

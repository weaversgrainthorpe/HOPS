package main

import (
	"database/sql"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/syslogsend"
)

// One start for every build. A build without the dev tag (a release) starts an empty data folder as a
// new install and serves HOPS, never the page that said it can't run yet.
func TestAnEmptyDataFolderStartsAndServesHOPS(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{DataDir: dir}
	storeDB, out, _, ok := startData(cfg)
	if !ok {
		t.Fatal("the start was refused")
	}
	t.Cleanup(func() { _ = storeDB.Close() })
	if out.Failed {
		t.Fatalf("%+v", out)
	}
	settingsSvc, unreadable := openSettingsAtStart(dir, storeDB)
	if unreadable != nil {
		t.Fatalf("%+v", unreadable)
	}
	orch := discovery.NewOrchestrator(store.ScanSink{DB: storeDB}, settingsSvc)
	r, h := api.NewRouter(storeDB, newSignIns(storeDB), cfg, settingsSvc, time.Now(), orch)
	t.Cleanup(r.Stop)
	r.SetUpgradeOutcome(out)
	giveParts(r, storeDB, settingsSvc)
	rec := httptest.NewRecorder()
	// Asked by HOPS's own address: HOPS answers only to names it knows, and the test request's own name
	// (example.com) isn't one of them.
	req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	req.Host = "127.0.0.1"
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Sample 3.2") {
		t.Fatalf("GET /api/config: %d %s", rec.Code, rec.Body.String())
	}
}

// released310Data is a data folder as HOPS 3.1.0 left it: its tables word for word and its seeds (the store's fixtures,
// testdata/oldtables), with the dashboards document v2_basic.v31.json. It returns the folder.
func released310Data(t *testing.T) string {
	t.Helper()
	return released310(t, fixtureDoc(t, "v2_basic.v31.json"))
}

// released310 is released310Data holding the dashboards document doc.
func released310(t *testing.T, doc string) string {
	t.Helper()
	return releasedData(t, "v3.1.0", doc)
}

// releasedData is a data folder as the release (v2.2.1, v3.0.1 or v3.1.0) left it, its tables and seeds the store's
// fixtures for it, holding the dashboards document doc. It returns the folder.
func releasedData(t *testing.T, release, doc string) string {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlitefile.Open(store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, name := range []string{release + ".sql", release + "-seeds.sql"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "internal", "store", "testdata", "oldtables", name))
		if err != nil {
			t.Fatal(err)
		}
		runFixture(t, db, string(b))
	}
	if _, err := db.Exec(`INSERT INTO config (id, data) VALUES (1, ?)`, doc); err != nil {
		t.Fatal(err)
	}
	return dir
}

var addColumn = regexp.MustCompile(`(?s)^ALTER TABLE (\w+) ADD COLUMN (\w+) `)

// runFixture runs a fixture's statements as the store's tests do: an ALTER TABLE … ADD COLUMN only when the column
// is missing, as each release's addColumnIfMissing does.
func runFixture(t *testing.T, db *sql.DB, script string) {
	t.Helper()
	for _, stmt := range strings.Split(script, ";\n") {
		var lines []string
		for _, l := range strings.Split(stmt, "\n") {
			if !strings.HasPrefix(strings.TrimSpace(l), "--") {
				lines = append(lines, l)
			}
		}
		s := strings.TrimSpace(strings.Join(lines, "\n"))
		if s == "" {
			continue
		}
		if m := addColumn.FindStringSubmatch(s); m != nil {
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, m[1], m[2]).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				continue
			}
		}
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// No start makes or leaves the old code's copy of the database (hops-old.db, the batch-3 switch's, which
// HOPS no longer has): not a new install, not the upgrade of a released 3.1 data folder, not a later start of data in this HOPS's
// form. And nothing in HOPS's code names it, so nothing opens it.
func TestNoStartMakesOrOpensTheOldCopy(t *testing.T) {
	const oldCopy = "hops-old.db"
	noCopy := func(which, dir string) {
		t.Helper()
		found, err := filepath.Glob(filepath.Join(dir, oldCopy+"*"))
		if err != nil || len(found) != 0 {
			t.Errorf("%s: %v %v", which, found, err)
		}
	}
	fresh := t.TempDir()
	st := runStart(t, fresh, "3.2.0")
	if st.Unsafe != nil || st.Outcome.Failed {
		t.Fatalf("new install: %+v %+v", st.Unsafe, st.Outcome)
	}
	noCopy("new install", fresh)
	_ = st.Store.Close()
	later := runStart(t, fresh, "3.2.0")
	if later.Unsafe != nil || later.Outcome.Failed {
		t.Fatalf("later start: %+v %+v", later.Unsafe, later.Outcome)
	}
	noCopy("later start", fresh)

	old := released310Data(t)
	up := runStart(t, old, "3.2.0")
	if up.Unsafe != nil || up.Outcome.Failed || !up.Outcome.Reported || dashboardsIn(t, up.Store) == 0 {
		t.Fatalf("3.1.0 upgrade: %+v %+v", up.Unsafe, up.Outcome)
	}
	noCopy("3.1.0 upgrade", old)

	root := filepath.Join("..", "..")
	var looked int
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		b, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			return err
		}
		looked++
		if strings.Contains(string(b), oldCopy) {
			t.Errorf("%s names %s", path, oldCopy)
		}
		return nil
	})
	if err != nil || looked < 100 {
		t.Fatalf("looked at %d files: %v", looked, err)
	}
}

// giveParts gives a test's router the parts that main gives it before HOPS answers its first request: the status
// checker and the syslog sender, neither started.
func giveParts(r *api.Router, db *sql.DB, svc *store.LiveSettings) {
	checker := status.NewChecker(db, svc)
	r.SetStatusHealth(checker.Health)
	r.SetSyslog(syslogsend.New("test"))
	r.SetLinkScanner(checker)
}

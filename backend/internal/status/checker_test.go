package status

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	_ "modernc.org/sqlite"
)

// newTestChecker builds a Checker over the tables holding the given v2
// dashboard config JSON, first made a v3 document with configdoc.MigrateV2WithLayout
// (newTestCheckerRaw).
func newTestChecker(t *testing.T, configJSON string) (*Checker, *sql.DB, tableSettings) {
	t.Helper()
	var v2 configdoc.Obj
	if err := json.Unmarshal([]byte(configJSON), &v2); err != nil {
		t.Fatalf("fixture json: %v", err)
	}
	v3, err := migrateV2(v2)
	if err != nil {
		t.Fatalf("MigrateV2: %v", err)
	}
	return newTestCheckerDoc(t, v3)
}

func newTestCheckerDoc(t *testing.T, doc configdoc.Obj) (*Checker, *sql.DB, tableSettings) {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return newTestCheckerRaw(t, string(b))
}

// newTestCheckerRaw builds a Checker over a new database with the tables as HOPS makes them (store.Create), holding
// the dashboards of configJSON (any released form), converted and saved as an upgrade would (
// store.ConvertAndSave). The settings are HOPS's live settings over the same database.
func newTestCheckerRaw(t *testing.T, configJSON string) (*Checker, *sql.DB, tableSettings) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "hops.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	db.SetMaxOpenConns(1) // one connection, as HOPS keeps it
	t.Cleanup(func() { db.Close() })
	if err := store.Create(ctx, db); err != nil {
		t.Fatalf("store.Create: %v", err)
	}
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(configJSON), &doc); err != nil {
		t.Fatalf("fixture json: %v", err)
	}
	if ds, _ := doc["dashboards"].([]any); len(ds) > 0 {
		fillIDs(doc)
		pics := store.NewPictures(filepath.Join(t.TempDir(), "pictures"))
		if err := pics.WithPictures(ctx, db, func(tx *sql.Tx, add *store.Adder) error {
			_, _, err := store.ConvertAndSave(ctx, tx, add, doc, noOldPictures{})
			return err
		}); err != nil {
			t.Fatalf("ConvertAndSave: %v", err)
		}
		putTodaysSettings(t, db, doc)
	}
	svc, err := store.OpenSettings(ctx, db)
	if err != nil {
		t.Fatalf("OpenSettings: %v", err)
	}
	return NewChecker(db, svc), db, tableSettings{svc}
}

// migrateV2 is a v2 fixture in the 3.2 form, as the upgrade's first step makes it (configdoc.MigrateV2WithLayout), for
// a test to change before it is stored.
func migrateV2(v2 configdoc.Obj) (configdoc.Obj, error) {
	v3, _, _, _, err := configdoc.MigrateV2WithLayout(v2)
	if err != nil {
		return nil, err
	}
	return configdoc.JSONForm(v3)
}

// fillIDs gives each tab and folder of a 3.2 document with no id one (the fixtures name only what the tests
// look at; HOPS's own data always has them).
func fillIDs(doc configdoc.Obj) {
	n := 0
	var walk func(o configdoc.Obj)
	walk = func(o configdoc.Obj) {
		if o["kind"] == "folder" && o["id"] == nil {
			n++
			o["id"] = fmt.Sprintf("folder-%d", n)
		}
		for _, k := range []string{"root", "content"} {
			if c, ok := o[k].(configdoc.Obj); ok {
				walk(c)
			}
		}
		kids, _ := o["children"].([]any)
		for _, k := range kids {
			if c, ok := k.(configdoc.Obj); ok {
				walk(c)
			}
		}
	}
	ds, _ := doc["dashboards"].([]any)
	for _, d := range ds {
		tabs, _ := d.(configdoc.Obj)["tabs"].([]any)
		for _, tb := range tabs {
			tab := tb.(configdoc.Obj)
			if tab["id"] == nil {
				n++
				tab["id"] = fmt.Sprintf("tab-%d", n)
			}
			walk(tab)
		}
	}
}

// noOldPictures: the fixtures have no pictures.
type noOldPictures struct{}

func (noOldPictures) Picture(string, string) (store.OldPicture, bool, error) {
	return store.OldPicture{}, false, nil
}

// tableSettings is HOPS's live settings over a test's tables, with a test's Set.
type tableSettings struct{ *store.LiveSettings }

func (s tableSettings) Set(key, value string) error {
	_, err := s.LiveSettings.Set(context.Background(), key, value)
	return err
}

// mustExec runs one statement on a test's tables.
func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// storedResult seeds tile id's stored result as an earlier pass would have left it.
func storedResult(t *testing.T, db *sql.DB, id, outcome string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO tile_status (item_id, checked_at, outcome) VALUES (?, 1, ?)`, id, outcome)
}

// outcomeOf is tile id's stored outcome and code ("" when it has no result).
func outcomeOf(t *testing.T, db *sql.DB, id string) (string, int) {
	t.Helper()
	var o string
	var code sql.NullInt64
	err := db.QueryRow(`SELECT outcome, http_code FROM tile_status WHERE item_id = ?`, id).Scan(&o, &code)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0
	}
	if err != nil {
		t.Fatalf("read tile_status: %v", err)
	}
	return o, int(code.Int64)
}

// hitCounter is an httptest server that records which paths were requested.
type hitCounter struct {
	mu   sync.Mutex
	hits map[string]int
	srv  *httptest.Server
}

func newHitCounter(t *testing.T) *hitCounter {
	h := &hitCounter{hits: map[string]int{}}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.hits[r.URL.Path]++
		h.mu.Unlock()
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *hitCounter) count(path string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hits[path]
}

func configWith(base string) string {
	return `{"dashboards":[{"id":"d1","name":"D","path":"/d1","tabs":[{"groups":[{"entries":[
		{"id":"on","url":"` + base + `/on","statusCheck":{"type":"http","enabled":true,"interval":60}},
		{"id":"off","url":"` + base + `/off","statusCheck":{"type":"http","enabled":false,"interval":60}},
		{"id":"none","url":"` + base + `/none"},
		{"id":"inh","url":"` + base + `/inh","statusCheck":{"type":"http","enabled":null}},
		{"id":"note","type":"note","url":"` + base + `/note","statusCheck":{"enabled":true}},
		{"id":"ssh","type":"sshScript","url":"` + base + `/ssh","statusCheck":{"enabled":true}}
	]}]}]}]}`
}

// newTwoDash builds two dashboards (tiles a1, b1 both ticked, so On) through MigrateV2 and then sets d2's
// per-dashboard overrides (MigrateV2 resets settings to all-null).
func newTwoDash(t *testing.T, base, d2Settings string) (*Checker, *sql.DB, tableSettings) {
	t.Helper()
	var v2 configdoc.Obj
	if err := json.Unmarshal([]byte(twoDashConfig(base)), &v2); err != nil {
		t.Fatal(err)
	}
	doc, err := migrateV2(v2)
	if err != nil {
		t.Fatal(err)
	}
	var ov configdoc.Obj
	if err := json.Unmarshal([]byte(d2Settings), &ov); err != nil {
		t.Fatal(err)
	}
	doc["dashboards"].([]any)[1].(configdoc.Obj)["settings"] = ov
	return newTestCheckerDoc(t, doc)
}

func twoDashConfig(base string) string {
	return `{"dashboards":[
	 {"id":"d1","name":"A","path":"/a","tabs":[{"id":"t1","groups":[{"id":"g1","entries":[
	  {"id":"a1","url":"` + base + `/a1","statusCheck":{"enabled":true}}]}]}]},
	 {"id":"d2","name":"B","path":"/b","tabs":[{"id":"t2","groups":[{"id":"g2","entries":[
	  {"id":"b1","url":"` + base + `/b1","statusCheck":{"enabled":true}}]}]}]}
	]}`
}

func cachedIDs(t *testing.T, db *sql.DB) map[string]bool {
	t.Helper()
	rows, err := db.Query("SELECT item_id FROM tile_status")
	if err != nil {
		t.Fatalf("query tile_status: %v", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[id] = true
	}
	return out
}

// A tile is probed iff it is On and every gate above it is Enabled. "on" is
// ticked; "off", "none" (no setting) and "inh" (enabled null) are Off; a note
// tile is never probed, even when ticked.
func TestCheckAllEntries_ProbesOnlyOnTiles(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTestChecker(t, configWith(h.srv.URL))

	c.checkAllEntries()

	if got := h.count("/on"); got != 1 {
		t.Errorf("tile /on is On: want 1 request, got %d", got)
	}
	for _, p := range []string{"/off", "/none", "/inh", "/note", "/ssh"} {
		if got := h.count(p); got != 0 {
			t.Errorf("tile %s is Off or a note but was probed %d time(s)", p, got)
		}
	}
	if ids := cachedIDs(t, db); !ids["on"] || len(ids) != 1 {
		t.Errorf("tile_status should hold only the On tile, got %v", ids)
	}
}

// A tile whose check was switched off must not keep showing its old result.
func TestCheckAllEntries_DropsCacheRowsForTilesNoLongerChecked(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTestChecker(t, configWith(h.srv.URL))
	storedResult(t, db, "off", "ok")

	c.checkAllEntries()

	if ids := cachedIDs(t, db); ids["off"] {
		t.Errorf("the stale result of a tile no longer checked survived: %v", ids)
	}
}

// The global switch Disabled checks nothing, whatever the tiles say; stale
// rows of every tile are pruned.
func TestCheckAllEntries_GlobalDisabledChecksNothing(t *testing.T) {
	h := newHitCounter(t)
	c, db, svc := newTestChecker(t, configWith(h.srv.URL))
	storedResult(t, db, "on", "ok")
	storedResult(t, db, "inh", "ok")
	if err := svc.Set(settings.KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	c.checkAllEntries()

	for _, p := range []string{"/on", "/inh", "/off", "/none"} {
		if got := h.count(p); got != 0 {
			t.Errorf("global checks Disabled but tile %s was probed %d time(s)", p, got)
		}
	}
	if ids := cachedIDs(t, db); len(ids) != 0 {
		t.Errorf("tile_status should be empty, got %v", ids)
	}
}

// A tile that is On under a dashboard whose checks are Disabled is not probed.
func TestCheckAllEntries_TileOnUnderDashboardDisabledIsNotProbed(t *testing.T) {
	h := newHitCounter(t)
	c, _, _ := newTwoDash(t, h.srv.URL, `{"statusChecksEnabled":false,"statusCheckIntervalMinutes":7,"statusCheckTimeoutSeconds":3}`)
	entries, err := c.entriesToCheck()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.ID == "b1" {
			t.Fatalf("b1 (tile On, dashboard Disabled) scheduled: %+v", entries)
		}
	}
	c.checkAllEntries()
	if h.count("/b1") != 0 || h.count("/a1") != 1 {
		t.Errorf("probes a1=%d b1=%d, want a1=1 b1=0", h.count("/a1"), h.count("/b1"))
	}
}

// A tab Disabled stops its On tiles.
func TestCheckAllEntries_TabDisabledStopsOnTiles(t *testing.T) {
	h := newHitCounter(t)
	var v2 configdoc.Obj
	if err := json.Unmarshal([]byte(configWith(h.srv.URL)), &v2); err != nil {
		t.Fatal(err)
	}
	doc, err := migrateV2(v2)
	if err != nil {
		t.Fatal(err)
	}
	tab := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)
	tab["statusChecksEnabled"] = false
	c, _, _ := newTestCheckerDoc(t, doc)

	c.checkAllEntries()

	if got := h.count("/on"); got != 0 {
		t.Errorf("On tile under a Disabled tab probed %d time(s)", got)
	}
}

// nestInOuter puts the folder holding tile "on" inside a new folder "outer" on the same tab, whose status checks
// stop (stops) or not: a folder nested in a folder, as the tile editor makes it.
func nestInOuter(t *testing.T, db *sql.DB, stops bool) {
	t.Helper()
	var inner, tab string
	if err := db.QueryRow(`SELECT f.id, f.tab_id FROM items i JOIN items f ON f.id = i.parent_folder_id WHERE i.id = 'on'`).
		Scan(&inner, &tab); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('outer', 'folder', ?, 1, 0, 20, 'Outer')`, tab)
	mustExec(t, db, `INSERT INTO folders (item_id, open, open_w, open_h, stops_status_checks) VALUES ('outer', 1, 48, 10, ?)`, stops)
	mustExec(t, db, `UPDATE folders SET open_w = NULL, open_h = NULL WHERE item_id = ?`, inner)
	mustExec(t, db, `UPDATE items SET tab_id = NULL, x = NULL, y = NULL, parent_folder_id = 'outer', position = 0 WHERE id = ?`, inner)
}

// A folder Disabled stops the On tiles inside it, at any depth, even when the
// dashboard is Enabled.
func TestCheckAllEntries_FolderDisabledStopsOnTiles(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTestChecker(t, configWith(h.srv.URL))
	nestInOuter(t, db, true)

	c.checkAllEntries()

	if got := h.count("/on"); got != 0 {
		t.Errorf("On tile under a Disabled folder probed %d time(s)", got)
	}
}

// A tile in a folder nested inside a folder is still found and probed.
func TestCheckAllEntries_NestedFolderTileIsChecked(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTestChecker(t, configWith(h.srv.URL))
	nestInOuter(t, db, false)

	c.checkAllEntries()

	if got := h.count("/on"); got != 1 {
		t.Errorf("nested tile: want 1 request, got %d", got)
	}
	if ids := cachedIDs(t, db); !ids["on"] {
		t.Errorf("nested tile has no stored result: %v", ids)
	}
}

// A dashboard overriding statusChecksEnabled=false is not probed and its old
// cache rows are pruned; other dashboards are unaffected.
func TestCheckAllEntries_DashboardOverrideOffChecksNothingThere(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTwoDash(t, h.srv.URL, `{"statusChecksEnabled":false}`)
	storedResult(t, db, "b1", "ok")

	c.checkAllEntries()

	if got := h.count("/a1"); got != 1 {
		t.Errorf("enabled dashboard tile: want 1 request, got %d", got)
	}
	if got := h.count("/b1"); got != 0 {
		t.Errorf("disabled dashboard tile probed %d time(s)", got)
	}
	if ids := cachedIDs(t, db); !ids["a1"] || ids["b1"] {
		t.Errorf("want only a1 cached, got %v", ids)
	}
}

// An Enabled dashboard does not reopen a Disabled global switch.
func TestCheckAllEntries_GlobalDisabledBeatsDashboardEnabled(t *testing.T) {
	h := newHitCounter(t)
	c, _, svc := newTwoDash(t, h.srv.URL, `{"statusChecksEnabled":true}`)
	if err := svc.Set(settings.KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatal(err)
	}

	c.checkAllEntries()

	if h.count("/a1") != 0 || h.count("/b1") != 0 {
		t.Errorf("want nothing probed, got a1=%d b1=%d", h.count("/a1"), h.count("/b1"))
	}
}

// Entries are due only after their dashboard's interval; not-due entries keep
// their cache rows and make no request.
func TestCheckAllEntries_RespectsPerDashboardInterval(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTwoDash(t, h.srv.URL, `{"statusCheckIntervalMinutes":3}`)
	clock := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return clock }

	c.checkAllEntries() // both due (never checked)
	if h.count("/a1") != 1 || h.count("/b1") != 1 {
		t.Fatalf("first pass: a1=%d b1=%d", h.count("/a1"), h.count("/b1"))
	}

	clock = clock.Add(time.Minute)
	c.checkAllEntries()
	if h.count("/a1") != 1 || h.count("/b1") != 1 {
		t.Errorf("1 minute later nothing should be due: a1=%d b1=%d", h.count("/a1"), h.count("/b1"))
	}
	if ids := cachedIDs(t, db); !ids["a1"] || !ids["b1"] {
		t.Errorf("not-due rows must be kept, got %v", ids)
	}

	clock = clock.Add(2 * time.Minute) // 3 min since first pass: d2 (3) due, d1 (default 5) not
	c.checkAllEntries()
	if h.count("/a1") != 1 || h.count("/b1") != 2 {
		t.Errorf("at 3 min only b1 is due: a1=%d b1=%d", h.count("/a1"), h.count("/b1"))
	}

	clock = clock.Add(2 * time.Minute) // 5 min since first pass; a1 due
	c.checkAllEntries()
	if h.count("/a1") != 2 {
		t.Errorf("at 5 min a1 is due: a1=%d", h.count("/a1"))
	}
}

// Per-entry last-checked state is dropped when the entry stops being checked.
func TestCheckAllEntries_ForgetsRemovedEntries(t *testing.T) {
	h := newHitCounter(t)
	c, db, _ := newTwoDash(t, h.srv.URL, `{}`)
	c.checkAllEntries()
	// Turn d2's status checks off.
	mustExec(t, db, `UPDATE dashboards SET status_checks_enabled = 0 WHERE id = 'd2'`)
	c.checkAllEntries()
	c.lastMu.Lock()
	_, hasB := c.lastChecked["b1"]
	_, hasA := c.lastChecked["a1"]
	c.lastMu.Unlock()
	if hasB || !hasA {
		t.Errorf("lastChecked: b1 present=%v (want false), a1 present=%v (want true)", hasB, hasA)
	}
}

// The per-request timeout is the entry's dashboard timeout.
func TestCheckAllEntries_UsesDashboardTimeout(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/b1" {
			return // d1 (default 10s timeout) answers at once
		}
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	t.Cleanup(slow.Close)
	c, db, _ := newTwoDash(t, slow.URL, `{"statusCheckTimeoutSeconds":1}`)
	start := time.Now()
	c.checkAllEntries()
	if time.Since(start) > 2500*time.Millisecond {
		t.Errorf("pass took %v; 1s dashboard timeout not applied", time.Since(start))
	}
	if o, _ := outcomeOf(t, db, "b1"); o != store.OutcomeTimeout {
		t.Errorf("b1 outcome=%q, want %q", o, store.OutcomeTimeout)
	}
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// When the tiles can't be read: no probes, stored results untouched, error logged.
func TestCheckAllEntries_TableReadFailureKeepsResultsAndLogsError(t *testing.T) {
	h := newHitCounter(t)
	buf := captureLogs(t)
	c, db, _ := newTestChecker(t, configWith(h.srv.URL))
	storedResult(t, db, "on", "ok")
	storedResult(t, db, "off", "refused")
	mustExec(t, db, `ALTER TABLE tabs RENAME TO tabs_gone`)
	c.checkAllEntries()
	if h.count("/on") != 0 {
		t.Errorf("probed despite tiles that couldn't be read")
	}
	if ids := cachedIDs(t, db); !ids["on"] || !ids["off"] || len(ids) != 2 {
		t.Errorf("stored results must be untouched, got %v", ids)
	}
	out := buf.String()
	if !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "couldn't read the tiles to check") {
		t.Errorf("expected ERROR log, got %q", out)
	}
}

// Real data: a real config (39 unticked tiles, 1 ticked) under a global that
// is on. The upgrade pins v2's unticked tiles Off and the ticked one On, so
// exactly the tiles ticked in v2 are probed (no mass enablement), and none at
// all when checks are switched off globally, as in v2.
func TestGetEntries_RealWeaversProbesOnlyTickedTiles(t *testing.T) {
	raw, err := os.ReadFile("../configdoc/testdata/real_weavers.json")
	if err != nil {
		t.Fatal(err)
	}
	var v2 configdoc.Obj
	if err := json.Unmarshal(raw, &v2); err != nil {
		t.Fatal(err)
	}
	doc, err := migrateV2(v2)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	tiles := 0
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] != "tile" {
			return true
		}
		tiles++
		if typ, _ := n["type"].(string); typ == "note" {
			return true
		}
		// A tile ticked in v2 converts to On; an unticked one is pinned Off.
		sc, _ := n["statusCheck"].(configdoc.Obj)
		if u(n) != "" && sc["enabled"] == true {
			want[n["id"].(string)] = true
		}
		return true
	})
	// Both cases must be present: some ticked tiles to probe, and more
	// unticked v2 tiles that must stay unprobed after the upgrade.
	if len(want) == 0 || tiles <= len(want) {
		t.Fatalf("fixture no longer exercises the case: %d tiles, %d enabled", tiles, len(want))
	}
	c, _, svc := newTestCheckerDoc(t, doc)
	entries, err := c.entriesToCheck()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range entries {
		got[e.ID] = true
	}
	if len(got) != len(want) {
		t.Fatalf("probed %d tiles %v, want exactly the %d ticked %v", len(got), got, len(want), want)
	}
	for id := range want {
		if !got[id] {
			t.Errorf("tile %s should be probed but was not", id)
		}
	}

	// v2.2.1's Checks Enabled off meant HOPS contacted nothing: after the
	// upgrade, with the global switch off, not even the ticked tiles are probed.
	if err := svc.Set(settings.KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	entries, err = c.entriesToCheck()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("checks switched off globally, but %d converted tiles would still be probed", len(entries))
	}
}

func u(n configdoc.Obj) string { s, _ := n["url"].(string); return s }

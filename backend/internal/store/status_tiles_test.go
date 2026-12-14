package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// gateCase is one row of testdata/status_checks_cases.json (conventions in its README): the gate matrix in the
// tables' typed form, run by the old copy's resolver and the browser's gatesAbove too.
type gateCase struct {
	Name      string `json:"name"`
	Global    bool   `json:"global"`
	Dashboard bool   `json:"dashboard"`
	Tab       bool   `json:"tab"`
	Folders   []bool `json:"folders"`
	Tile      bool   `json:"tile"`
	Want      struct {
		On        bool   `json:"on"`
		Source    string `json:"source"`
		SourceIdx *int   `json:"sourceIdx"`
	} `json:"want"`
}

func mustSQL(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// statusLayout writes dashboard id (named name) with one tab, tabID, at position pos.
func statusLayout(t *testing.T, db *sql.DB, id, name string, pos int, checksOff bool, tabID string, tabStops bool) {
	t.Helper()
	var sc any
	if checksOff {
		sc = 0
	}
	mustSQL(t, db, `INSERT INTO dashboards (id, name, path, position, revision, status_checks_enabled) VALUES (?, ?, ?, ?, 1, ?)`,
		id, name, "/"+id, pos, sc)
	mustSQL(t, db, `INSERT INTO tabs (id, dashboard_id, position, name, stops_status_checks) VALUES (?, ?, 0, ?, ?)`,
		tabID, id, "Tab "+tabID, tabStops)
}

// statusFolder writes folder id in the tab (parent "") or in folder parent.
func statusFolder(t *testing.T, db *sql.DB, id, tab, parent string, pos int, stops bool) {
	t.Helper()
	statusItem(t, db, id, "folder", tab, parent, pos)
	mustSQL(t, db, `INSERT INTO folders (item_id, open, stops_status_checks) VALUES (?, 1, ?)`, id, stops)
}

// statusLink writes a link tile with address url (none when "") and its own status check On or Off.
func statusLink(t *testing.T, db *sql.DB, id, tab, parent string, pos int, url string, on bool) {
	t.Helper()
	statusItem(t, db, id, "link", tab, parent, pos)
	var u any
	if url != "" {
		u = url
	}
	mustSQL(t, db, `INSERT INTO link_tiles (item_id, url, status_check) VALUES (?, ?, ?)`, id, u, on)
}

func statusItem(t *testing.T, db *sql.DB, id, kind, tab, parent string, pos int) {
	t.Helper()
	if parent == "" {
		mustSQL(t, db, `INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES (?, ?, ?, ?, ?, 0, ?)`,
			id, kind, tab, pos, pos, "Name "+id)
		return
	}
	mustSQL(t, db, `INSERT INTO items (id, kind, parent_folder_id, position, name) VALUES (?, ?, ?, ?, ?)`,
		id, kind, parent, pos, "Name "+id)
}

func setGlobal(t *testing.T, db *sql.DB, key, value string) {
	t.Helper()
	if err := SetSetting(context.Background(), db, key, value); err != nil {
		t.Fatalf("SetSetting %s: %v", key, err)
	}
}

func checkedByID(t *testing.T, db *sql.DB) map[string]CheckedTile {
	t.Helper()
	tiles, err := CheckedTiles(context.Background(), db)
	if err != nil {
		t.Fatalf("CheckedTiles: %v", err)
	}
	out := map[string]CheckedTile{}
	for _, c := range tiles {
		if _, dup := out[c.ID]; dup {
			t.Fatalf("tile %s listed twice", c.ID)
		}
		out[c.ID] = c
	}
	return out
}

// The shared gate matrix, on the tables: each case is a fresh database with its dashboard, tab, folders and tile.
func TestCheckedTiles_SharedGateCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/status_checks_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []gateCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("status_checks_cases.json has no cases")
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			db := created(t)
			setGlobal(t, db, settings.KeyStatusChecksEnabled, fmt.Sprint(c.Global))
			statusLayout(t, db, "d", "Home", 0, !c.Dashboard, "t", !c.Tab)
			parent := ""
			for i, enabled := range c.Folders {
				id := fmt.Sprintf("f%d", i)
				statusFolder(t, db, id, "t", parent, 0, !enabled)
				parent = id
			}
			statusLink(t, db, "x", "t", parent, 1, "http://x.example.lan", c.Tile)

			got := checkedByID(t, db)
			if len(got) != 1 {
				t.Fatalf("got %d tiles, want the one tile x: %+v", len(got), got)
			}
			x := got["x"]
			wantID := map[string]string{"global": "", "dashboard": "d", "tab": "t", "tile": "x"}[c.Want.Source]
			if c.Want.Source == "folder" {
				if c.Want.SourceIdx == nil {
					t.Fatal("a folder source needs sourceIdx")
				}
				wantID = fmt.Sprintf("f%d", *c.Want.SourceIdx)
			}
			if x.On != c.Want.On || string(x.Source) != c.Want.Source || x.SourceID != wantID {
				t.Errorf("got (%v, %q, %q), want (%v, %q, %q)", x.On, x.Source, x.SourceID, c.Want.On, c.Want.Source, wantID)
			}
		})
	}
}

// Only link tiles with an address are listed; an ssh:// address (in any case) is a TCP check; a script tile and a
// note never are.
func TestCheckedTiles_KindsAndAddresses(t *testing.T) {
	db := created(t)
	statusLayout(t, db, "d", "Home", 0, false, "t", false)
	statusLink(t, db, "web", "t", "", 0, "https://nas.example.lan:8443/", true)
	statusLink(t, db, "ssh", "t", "", 1, "ssh://admin@nas.example.lan:22", true)
	statusLink(t, db, "ssh2", "t", "", 2, "SSH://nas.example.lan", false)
	statusLink(t, db, "none", "t", "", 3, "", true)
	statusItem(t, db, "n", "note", "t", "", 4)
	mustSQL(t, db, `INSERT INTO note_tiles (item_id) VALUES ('n')`)
	mustSQL(t, db, `INSERT INTO helpers VALUES ('h1', 'NAS', x'01', 1, 2, 3, 3, 1, 'linux', 'amd64', '1.0.0', 'hops', 0, 0, 0, 0, 0)`)
	statusItem(t, db, "s", "script", "t", "", 5)
	mustSQL(t, db, `INSERT INTO script_tiles VALUES ('s', 'script', 'h1', 'backup.sh', 1, 'run', 5, 1)`)

	got := checkedByID(t, db)
	var ids []string
	for id := range got {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if !reflect.DeepEqual(ids, []string{"ssh", "ssh2", "web"}) {
		t.Fatalf("listed %v, want ssh, ssh2 and web (no note, script tile or link with no address)", ids)
	}
	if got["web"].TCP || !got["ssh"].TCP || !got["ssh2"].TCP {
		t.Errorf("TCP: web %v, ssh %v, ssh2 %v; want false, true, true", got["web"].TCP, got["ssh"].TCP, got["ssh2"].TCP)
	}
	if !got["ssh"].On || got["ssh2"].On {
		t.Errorf("On: ssh %v, ssh2 %v; want true, false", got["ssh"].On, got["ssh2"].On)
	}
}

// Interval and wait: the dashboard's own, else the global setting; the tile's own wait wins. The rules and the
// place's names and ids come with each tile, in dashboard, tab and tile order.
func TestCheckedTiles_SettingsRulesAndPlaces(t *testing.T) {
	db := created(t)
	setGlobal(t, db, settings.KeyStatusCheckIntervalMinutes, "3")
	setGlobal(t, db, settings.KeyStatusCheckTimeoutSeconds, "12")
	statusLayout(t, db, "d2", "Second", 1, false, "t2", false)
	statusLayout(t, db, "d1", "First", 0, false, "t1", false)
	mustSQL(t, db, `UPDATE dashboards SET status_interval_minutes = 7, status_timeout_seconds = 20 WHERE id = 'd1'`)
	statusFolder(t, db, "outer", "t1", "", 0, false)
	statusFolder(t, db, "inner", "", "outer", 0, false)
	statusLink(t, db, "deep", "", "inner", 0, "http://deep.example.lan", true)
	statusLink(t, db, "own", "t1", "", 1, "http://own.example.lan", true)
	mustSQL(t, db, `UPDATE link_tiles SET check_timeout_seconds = 30, check_must_contain = 'Welcome' WHERE item_id = 'own'`)
	mustSQL(t, db, `INSERT INTO link_tile_up_codes VALUES ('own', 404, 404), ('own', 200, 299)`)
	statusLink(t, db, "plain", "t2", "", 0, "http://plain.example.lan", true)

	tiles, err := CheckedTiles(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, c := range tiles {
		order = append(order, c.ID)
	}
	if !reflect.DeepEqual(order, []string{"deep", "own", "plain"}) {
		t.Fatalf("order %v, want deep, own, plain (dashboard, tab and tile order)", order)
	}
	deep, own, plain := tiles[0], tiles[1], tiles[2]
	if deep.IntervalMinutes != 7 || deep.TimeoutSeconds != 20 {
		t.Errorf("deep: every %d min, wait %d s; want the dashboard's 7 and 20", deep.IntervalMinutes, deep.TimeoutSeconds)
	}
	if own.IntervalMinutes != 7 || own.TimeoutSeconds != 30 {
		t.Errorf("own: every %d min, wait %d s; want 7 and the tile's own 30", own.IntervalMinutes, own.TimeoutSeconds)
	}
	if plain.IntervalMinutes != 3 || plain.TimeoutSeconds != 12 {
		t.Errorf("plain: every %d min, wait %d s; want the global 3 and 12", plain.IntervalMinutes, plain.TimeoutSeconds)
	}
	wantRules := configdoc.StatusRules{TimeoutSeconds: 30, MustContain: "Welcome",
		UpCodes: []configdoc.CodeRange{{Lo: 200, Hi: 299}, {Lo: 404, Hi: 404}}}
	if !reflect.DeepEqual(own.Rules, wantRules) {
		t.Errorf("own rules %+v, want %+v", own.Rules, wantRules)
	}
	if !reflect.DeepEqual(deep.Rules, configdoc.StatusRules{}) {
		t.Errorf("deep rules %+v, want none", deep.Rules)
	}
	if deep.URL != "http://deep.example.lan" || deep.Name != "Name deep" || deep.DashboardID != "d1" ||
		deep.Dashboard != "First" || deep.TabID != "t1" || deep.Tab != "Tab t1" ||
		!reflect.DeepEqual(deep.FolderIDs, []string{"outer", "inner"}) ||
		!reflect.DeepEqual(deep.Folders, []string{"Name outer", "Name inner"}) {
		t.Errorf("deep's place: %+v", deep)
	}
	if len(own.FolderIDs) != 0 || len(own.Folders) != 0 || plain.Dashboard != "Second" || plain.Tab != "Tab t2" {
		t.Errorf("own's or plain's place: %+v / %+v", own, plain)
	}
}

// probe is the result of probing tile c as it was read, at at.
func probe(c CheckedTile, at time.Time, outcome string, code int) Result {
	ms := int64(15)
	return Result{ItemID: c.ID, URL: c.URL, Rules: c.Rules, CheckedAt: at, ResponseMS: &ms, Outcome: outcome, HTTPCode: code}
}

func statusRows(t *testing.T, db *sql.DB) []string {
	t.Helper()
	return rowsText(t, db, `SELECT item_id, checked_at, outcome, coalesce(http_code, '-'), coalesce(failing_since_at, '-')
  FROM tile_status ORDER BY item_id`)
}

// A result is written only while its tile is as the probe saw it: a tile deleted since, or with another address
// or other rules, or turned Off, is skipped and counted, never a failed batch.
func TestWriteResults_SkipsChangedAndDeletedTiles(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	statusLayout(t, db, "d", "Home", 0, false, "t", false)
	for i, id := range []string{"kept", "gone", "moved", "wait", "text", "codes", "off"} {
		statusLink(t, db, id, "t", "", i, "http://"+id+".example.lan", true)
	}
	mustSQL(t, db, `UPDATE link_tiles SET check_timeout_seconds = 5, check_must_contain = 'OK' WHERE item_id IN ('kept', 'wait', 'text')`)
	mustSQL(t, db, `INSERT INTO link_tile_up_codes VALUES ('kept', 200, 299), ('codes', 200, 299)`)
	tiles := checkedByID(t, db)

	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	var results []Result
	for _, id := range []string{"kept", "gone", "moved", "wait", "text", "codes", "off"} {
		results = append(results, probe(tiles[id], at, "ok", 200))
	}
	// The changes made while the probes ran.
	mustSQL(t, db, `DELETE FROM items WHERE id = 'gone'`)
	mustSQL(t, db, `UPDATE link_tiles SET url = 'http://elsewhere.example.lan' WHERE item_id = 'moved'`)
	mustSQL(t, db, `UPDATE link_tiles SET check_timeout_seconds = 6 WHERE item_id = 'wait'`)
	mustSQL(t, db, `UPDATE link_tiles SET check_must_contain = 'Ready' WHERE item_id = 'text'`)
	mustSQL(t, db, `INSERT INTO link_tile_up_codes VALUES ('codes', 404, 404)`)
	mustSQL(t, db, `UPDATE link_tiles SET status_check = 0 WHERE item_id = 'off'`)

	got, err := WriteResults(ctx, db, results)
	if err != nil {
		t.Fatalf("WriteResults: %v", err)
	}
	if got.Written != 1 || got.Skipped != 6 {
		t.Errorf("written %d, skipped %d; want 1 and 6", got.Written, got.Skipped)
	}
	wantRowsEqual(t, statusRows(t, db), []string{fmt.Sprintf("kept|%d|ok|200|-", at.UnixMilli())})
}

// failing_since_at starts at the first failure, is kept while the tile keeps failing, and goes when a check is ok.
func TestWriteResults_FailingSince(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	statusLayout(t, db, "d", "Home", 0, false, "t", false)
	statusLink(t, db, "a", "t", "", 0, "http://a.example.lan", true)
	a := checkedByID(t, db)["a"]
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	step := func(min int, outcome string, code int, want string) {
		t.Helper()
		at := t0.Add(time.Duration(min) * time.Minute)
		if _, err := WriteResults(ctx, db, []Result{probe(a, at, outcome, code)}); err != nil {
			t.Fatalf("WriteResults: %v", err)
		}
		wantRowsEqual(t, statusRows(t, db), []string{want})
	}
	ms := func(min int) int64 { return t0.Add(time.Duration(min) * time.Minute).UnixMilli() }
	step(0, "timeout", 0, fmt.Sprintf("a|%d|timeout|-|%d", ms(0), ms(0)))
	step(5, "code", 503, fmt.Sprintf("a|%d|code|503|%d", ms(5), ms(0)))
	step(10, "refused", 0, fmt.Sprintf("a|%d|refused|-|%d", ms(10), ms(0)))
	step(15, "ok", 200, fmt.Sprintf("a|%d|ok|200|-", ms(15)))
	step(20, "name", 0, fmt.Sprintf("a|%d|name|-|%d", ms(20), ms(20)))
}

// Every time is the caller's clock's moment, stored as ms since 1970 UTC and read back in UTC, whatever zone it was
// given in; a result with no time is refused and nothing of the batch is written.
func TestWriteResults_TimesAreMillisUTCFromTheCallersClock(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	statusLayout(t, db, "d", "Home", 0, false, "t", false)
	statusLink(t, db, "a", "t", "", 0, "http://a.example.lan", true)
	statusLink(t, db, "b", "t", "", 1, "http://b.example.lan", true)
	tiles := checkedByID(t, db)
	at := time.Date(2026, 12, 14, 15, 30, 0, 123456789, time.FixedZone("five ahead", 5*3600))

	if _, err := WriteResults(ctx, db, []Result{probe(tiles["a"], at, "ok", 200), probe(tiles["b"], time.Time{}, "ok", 200)}); err == nil {
		t.Fatal("a result with no time was written")
	}
	wantRowsEqual(t, statusRows(t, db), nil)

	if _, err := WriteResults(ctx, db, []Result{probe(tiles["a"], at, "tls", 0)}); err != nil {
		t.Fatal(err)
	}
	wantRowsEqual(t, statusRows(t, db), []string{fmt.Sprintf("a|%d|tls|-|%d", at.UnixMilli(), at.UnixMilli())})
	read, err := ReadResults(ctx, db, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(read) != 1 || !read[0].CheckedAt.Equal(at.Truncate(time.Millisecond)) || read[0].CheckedAt.Location() != time.UTC ||
		!read[0].FailingSince.Equal(read[0].CheckedAt) || read[0].FailingSince.Location() != time.UTC {
		t.Errorf("read back %+v, want %v and failing since then, in UTC", read, at.UTC().Truncate(time.Millisecond))
	}
}

// An outcome HOPS doesn't know is refused before anything is written.
func TestWriteResults_RefusesAnUnknownOutcome(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	statusLayout(t, db, "d", "Home", 0, false, "t", false)
	statusLink(t, db, "a", "t", "", 0, "http://a.example.lan", true)
	a := checkedByID(t, db)["a"]
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	if _, err := WriteResults(ctx, db, []Result{probe(a, at, "ok", 200), probe(a, at, "maybe", 0)}); err == nil {
		t.Fatal("an unknown outcome was accepted")
	}
	wantRowsEqual(t, statusRows(t, db), nil)
}

// PruneUnchecked removes the results of every tile not in the list it is given, and says how many.
func TestPruneUnchecked(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	statusLayout(t, db, "d", "Home", 0, false, "t", false)
	var results []Result
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	for i, id := range []string{"a", "b", "c"} {
		statusLink(t, db, id, "t", "", i, "http://"+id+".example.lan", true)
	}
	tiles := checkedByID(t, db)
	for _, id := range []string{"a", "b", "c"} {
		results = append(results, probe(tiles[id], at, "ok", 200))
	}
	if _, err := WriteResults(ctx, db, results); err != nil {
		t.Fatal(err)
	}
	n, err := PruneUnchecked(ctx, db, []string{"a", "not-a-tile"})
	if err != nil || n != 2 {
		t.Fatalf("pruned %d, %v; want 2", n, err)
	}
	wantRowsEqual(t, statusRows(t, db), []string{fmt.Sprintf("a|%d|ok|200|-", at.UnixMilli())})
	n, err = PruneUnchecked(ctx, db, nil)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d, %v with nothing checked; want the last 1", n, err)
	}
	wantRowsEqual(t, statusRows(t, db), nil)
}

// ReadResults reads the requested tiles only: 3 of 12, one of them never checked.
func TestReadResults_OnlyTheRequestedTiles(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	statusLayout(t, db, "d", "Home", 0, false, "t", false)
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	var results []Result
	for i := 0; i < 12; i++ {
		statusLink(t, db, fmt.Sprintf("l%02d", i), "t", "", i, fmt.Sprintf("http://l%d.example.lan", i), true)
	}
	tiles := checkedByID(t, db)
	for i := 0; i < 11; i++ { // l11 is never checked
		results = append(results, probe(tiles[fmt.Sprintf("l%02d", i)], at.Add(time.Duration(i)*time.Second), "code", 500+i))
	}
	if _, err := WriteResults(ctx, db, results); err != nil {
		t.Fatal(err)
	}
	got, err := ReadResults(ctx, db, []string{"l07", "l02", "l11", "l04"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range got {
		ids = append(ids, r.ItemID)
		i := map[string]int{"l02": 2, "l04": 4, "l07": 7}[r.ItemID]
		if r.Outcome != "code" || r.HTTPCode != 500+i || !r.CheckedAt.Equal(at.Add(time.Duration(i)*time.Second)) ||
			r.ResponseMS == nil || *r.ResponseMS != 15 || !r.FailingSince.Equal(r.CheckedAt) {
			t.Errorf("%s read as %+v", r.ItemID, r)
		}
	}
	sort.Strings(ids)
	if !reflect.DeepEqual(ids, []string{"l02", "l04", "l07"}) {
		t.Errorf("read %v, want l02, l04 and l07 only", ids)
	}
	if got, err := ReadResults(ctx, db, nil); err != nil || len(got) != 0 {
		t.Errorf("no ids read %v, %v; want nothing", got, err)
	}
}

func wantRowsEqual(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tile_status rows:\n got %q\nwant %q", got, want)
	}
}

// Every cause today's checker tells apart is an outcome tile_status holds (owner, 2026-12-14: the list grows to hold
// them), each written as a fact with no code; the database itself refuses an outcome off the list.
func TestWriteResults_AcceptsEveryCauseTheCheckerReports(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	statusLayout(t, db, "d", "Home", 0, false, "t", false)
	statusLink(t, db, "a", "t", "", 0, "http://a.example.lan", true)
	a := checkedByID(t, db)["a"]
	at := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	for _, outcome := range []string{OutcomeNotWeb, OutcomeBadAddress, OutcomeBlocked, OutcomeRedirectBlocked,
		OutcomeTooManyRedirects, OutcomeRedirectNotWeb, OutcomeReadFailed, OutcomeReset, OutcomeUnreachable,
		OutcomeNameLookup, OutcomeUnknown} {
		if _, err := WriteResults(ctx, db, []Result{probe(a, at, outcome, 0)}); err != nil {
			t.Errorf("%s: %v", outcome, err)
			continue
		}
		wantRowsEqual(t, statusRows(t, db), []string{fmt.Sprintf("a|%d|%s|-|%d", at.UnixMilli(), outcome, at.UnixMilli())})
	}
	if _, err := db.ExecContext(ctx, `UPDATE tile_status SET outcome = 'maybe'`); err == nil {
		t.Error("the database took an outcome off the list")
	}
	if _, err := db.ExecContext(ctx, `UPDATE tile_status SET outcome = 'reset', http_code = 502`); err == nil {
		t.Error("the database took a code with an outcome that had no answer")
	}
}

// Check all links now's read: every link tile, those with no address too, with its dashboard's address and whether
// it opens Inside HOPS; and the note and script tiles counted, never listed.
func TestScanTiles_EveryLinkTileAndTheOthersCounted(t *testing.T) {
	db := created(t)
	statusLayout(t, db, "d", "Home", 0, false, "t", false)
	statusLink(t, db, "web", "t", "", 0, "https://nas.example.lan/", false)
	mustSQL(t, db, `UPDATE link_tiles SET open_mode = 'iframe' WHERE item_id = 'web'`)
	statusLink(t, db, "none", "t", "", 1, "", true)
	statusItem(t, db, "n", "note", "t", "", 2)
	mustSQL(t, db, `INSERT INTO note_tiles (item_id) VALUES ('n')`)
	mustSQL(t, db, `INSERT INTO helpers VALUES ('h1', 'NAS', x'01', 1, 2, 3, 3, 1, 'linux', 'amd64', '1.0.0', 'hops', 0, 0, 0, 0, 0)`)
	statusItem(t, db, "s", "script", "t", "", 3)
	mustSQL(t, db, `INSERT INTO script_tiles VALUES ('s', 'script', 'h1', 'backup.sh', 1, 'run', 5, 1)`)

	got, err := ScanTiles(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if got.Notes != 1 || got.Scripts != 1 || len(got.Tiles) != 2 {
		t.Fatalf("got %d notes, %d scripts, tiles %+v; want 1, 1 and web and none", got.Notes, got.Scripts, got.Tiles)
	}
	web, none := got.Tiles[0], got.Tiles[1]
	if web.ID != "web" || !web.InsideHOPS || web.DashboardPath != "/d" || web.On {
		t.Errorf("web: %+v", web)
	}
	if none.ID != "none" || none.URL != "" || none.InsideHOPS || !none.On {
		t.Errorf("none: %+v", none)
	}
	if only := checkedByID(t, db); len(only) != 1 || only["web"].DashboardPath != "/d" || !only["web"].InsideHOPS {
		t.Errorf("CheckedTiles: %+v, want web alone, with its dashboard's address and Inside HOPS", only)
	}
	mustSQL(t, db, `ALTER TABLE note_tiles RENAME TO note_tiles_gone`)
	if _, err := ScanTiles(context.Background(), db); err == nil {
		t.Error("a count that couldn't be read gave no error")
	}
}

// CheckedTilesOf (the badges, phase 3.10 b4) reads only the tiles asked for, and what their gates and places need,
// each exactly as CheckedTiles reads it (those with no address too), with whether its dashboard is Admin only. An
// id that isn't a link tile (a folder, a note, a made-up one) isn't in the answer.
func TestCheckedTilesOf_OnlyTheAskedTilesAsCheckedTilesReadsThem(t *testing.T) {
	db := created(t)
	setGlobal(t, db, settings.KeyStatusCheckIntervalMinutes, "3")
	statusLayout(t, db, "d1", "First", 0, false, "t1", false)
	statusLayout(t, db, "d2", "Second", 1, true, "t2", false)
	mustSQL(t, db, `UPDATE dashboards SET admin_only = 1 WHERE id = 'd2'`)
	statusFolder(t, db, "outer", "t1", "", 0, false)
	statusFolder(t, db, "inner", "", "outer", 0, true)
	statusLink(t, db, "deep", "", "inner", 0, "http://deep.example.lan", true)
	statusLink(t, db, "own", "t1", "", 1, "http://own.example.lan", true)
	mustSQL(t, db, `INSERT INTO link_tile_up_codes VALUES ('own', 404, 404)`)
	statusLink(t, db, "bare", "t1", "", 2, "", true)
	statusLink(t, db, "hidden", "t2", "", 0, "http://hidden.example.lan", true)
	statusItem(t, db, "n", "note", "t1", "", 3)

	all := checkedByID(t, db)
	got, err := CheckedTilesOf(context.Background(), db, []string{"deep", "own", "hidden", "bare", "n", "outer", "nope", "own"})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]CheckedTile{}
	for _, c := range got {
		byID[c.ID] = c
	}
	if len(got) != 4 || len(byID) != 4 {
		t.Fatalf("got %d tiles (%v), want deep, own, hidden and bare once each", len(got), byID)
	}
	for _, id := range []string{"deep", "own", "hidden"} {
		want := all[id]
		want.AdminOnly = id == "hidden"
		if !reflect.DeepEqual(byID[id], want) {
			t.Errorf("%s:\n got  %+v\n want %+v", id, byID[id], want)
		}
	}
	if b := byID["bare"]; b.URL != "" || !b.On || b.Source != SourceTile {
		t.Errorf("a tile with no address: %+v", b)
	}
	if d := byID["deep"]; d.On || d.Source != SourceFolder || d.SourceID != "inner" {
		t.Errorf("deep's gate: %+v", d)
	}
	if h := byID["hidden"]; h.On || h.Source != SourceDashboard || !h.AdminOnly {
		t.Errorf("hidden: %+v", h)
	}
	if none, err := CheckedTilesOf(context.Background(), db, nil); err != nil || len(none) != 0 {
		t.Fatalf("no ids: %v, %v", none, err)
	}
}

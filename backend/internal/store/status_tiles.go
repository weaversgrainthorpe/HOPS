package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Status checks on the tables (phase 3.10): which tiles the checker may probe, and their results in tile_status.
// Only the outcome is stored, as a fact; up or down and the words come from code (owner, 2026-11-28).

// CheckSource names the level that decided a tile's status check: the outermost gate that stops it, or the tile
// itself (On or Off by its own setting).
type CheckSource string

const (
	SourceGlobal    CheckSource = "global"
	SourceDashboard CheckSource = "dashboard"
	SourceTab       CheckSource = "tab"
	SourceFolder    CheckSource = "folder"
	SourceTile      CheckSource = "tile"
)

// CheckedTile is one link tile the checker could probe (a link tile with an address), with its status check as
// decided now, what a probe of it needs, and where it is, for words.
type CheckedTile struct {
	ID   string
	Name string
	URL  string
	// TCP: an ssh:// address (in any case) gets a TCP connect check; an HTTP request can't work on it.
	TCP bool
	// On: the tile is checked: it is On and every gate above it is Enabled. Source and SourceID are the level that
	// decided (SourceID is "" for the global setting).
	On       bool
	Source   CheckSource
	SourceID string
	// IntervalMinutes and TimeoutSeconds are in effect for this tile: the dashboard's own, else the global setting;
	// the tile's own wait (Rules.TimeoutSeconds) wins over both.
	IntervalMinutes int
	TimeoutSeconds  int
	// Rules are the tile's own rules as stored: its wait (0: none), its "must contain" text and its up codes in
	// order. A result is kept only while they, and the address, are still the tile's (WriteResults).
	Rules configdoc.StatusRules
	// InsideHOPS: the tile opens Inside HOPS (its "When clicked, open").
	InsideHOPS bool
	// Where it is: the dashboard (its id, name and address in HOPS), the tab and the folders holding it (outermost
	// first).
	DashboardID   string
	Dashboard     string
	DashboardPath string
	// AdminOnly: the dashboard is for a signed-in admin only; to anyone else its tiles are unknown.
	AdminOnly bool
	TabID     string
	Tab       string
	FolderIDs []string
	Folders   []string
}

// Plain words of the status checks' failures. The checker runs on its own, so it says what it couldn't do and that it
// tries again; it is never "no tiles" or "nothing found" (R2).
const (
	statusTilesReadFailed = "couldn't read which tiles to check, so no status checks ran this time. HOPS tries again at " +
		"its next check; if it keeps happening, restart HOPS from Settings › Global settings"
	statusWriteFailed = "couldn't save the latest status checks, so the tiles still show their earlier results. HOPS " +
		"tries again at its next check; if it keeps happening, restart HOPS from Settings › Global settings"
	statusPruneFailed = "couldn't remove the results of tiles that are no longer checked. HOPS tries again at its next " +
		"check; if it keeps happening, restart HOPS from Settings › Global settings"
	statusResultsReadFailed = "couldn't read the tiles' status results. Reload the page; if it keeps happening, restart " +
		"HOPS from Settings › Global settings"
)

// CheckedTiles lists every link tile with an address, in dashboard, tab and tile order, each with whether it is
// checked and the level that decided, what a probe needs, and its place. It reads the settings row and every
// dashboard, tab, folder and link tile once, in one read-only transaction (it runs every minute, on a Pi Zero
// too): never a dashboard at a time. A tile whose tab or folder can't be found is a *Failure naming it, never a
// quiet gap.
//
// The gates, outermost first: the global setting, the dashboard (status_checks_enabled 0), the tab and then the
// folders, outermost first (stops_status_checks). A tile is checked only when it is On (status_check) and every
// gate is Enabled; the outermost gate that stops it is named. Twin of the browser's gatesAbove and tileSetting
// (frontend/src/lib/editor/statusChecks.ts); shared cases: backend/internal/store/testdata/status_checks_cases.json.
func CheckedTiles(ctx context.Context, db *sql.DB) ([]CheckedTile, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(statusTilesReadFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	return checkedTiles(ctx, tx, false, nil)
}

// CheckedTilesOf is CheckedTiles for the tiles in ids only (a page's status badges, every 30 s, on a Pi Zero too):
// it reads the settings, the dashboards and tabs (a few rows each), the folders holding those tiles, and those tiles
// and their up codes; never every tile. Link tiles with no address are in the answer too (their gates still say
// whether they are checked). An id that isn't a link tile isn't in the answer. At most maxTilesOf ids.
func CheckedTilesOf(ctx context.Context, db *sql.DB, ids []string) ([]CheckedTile, error) {
	only := map[string]bool{}
	for _, id := range ids {
		only[id] = true
	}
	if len(only) == 0 {
		return nil, nil
	}
	if len(only) > maxTilesOf {
		return nil, failure(statusTilesReadFailed, "reading the asked tiles", fmt.Errorf("%d tiles asked for, at most %d", len(only), maxTilesOf))
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(statusTilesReadFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	list := make([]string, 0, len(only))
	for id := range only {
		list = append(list, id)
	}
	sort.Strings(list)
	return checkedTiles(ctx, tx, true, list)
}

// maxTilesOf bounds CheckedTilesOf's ids (one statement's values); the status batch asks for at most 200.
const maxTilesOf = 1000

// TilesToScan is what Check all links now (Settings › Dashboards › Dead links) reads: every link tile as
// CheckedTiles reads it, those with no address too (URL ""), and how many note and script tiles there are, which it
// never probes.
type TilesToScan struct {
	Tiles   []CheckedTile
	Notes   int
	Scripts int
}

// ScanTiles reads TilesToScan in one read-only transaction, as CheckedTiles does.
func ScanTiles(ctx context.Context, db *sql.DB) (TilesToScan, error) {
	var out TilesToScan
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, failure(statusTilesReadFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	if out.Tiles, err = checkedTiles(ctx, tx, true, nil); err != nil {
		return TilesToScan{}, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM note_tiles), (SELECT count(*) FROM script_tiles)`).
		Scan(&out.Notes, &out.Scripts); err != nil {
		return TilesToScan{}, failure(statusTilesReadFailed, "counting the note and script tiles", err)
	}
	return out, nil
}

type gateDash struct {
	name, path string
	position   int
	adminOnly  bool
	own        DashSettings // its status checks settings (DashSettings.Effective)
}

type gateTab struct {
	dash, name string
	position   int
	stops      bool
}

type gateFolder struct {
	name, tab, parent string
	position          int
	stops             bool
}

type sortedTile struct {
	tile CheckedTile
	key  []int // dashboard position, tab position, then each position down to the tile's
}

// checkedTiles reads the link tiles with an address, and with noAddress those without one too; with only (not nil),
// just those tiles and the folders holding them.
func checkedTiles(ctx context.Context, q querier, noAddress bool, only []string) ([]CheckedTile, error) {
	var onlyArgs []any
	for _, id := range only {
		onlyArgs = append(onlyArgs, id)
	}
	inOnly := func(col string) string { return col + ` IN (` + placeholders(len(only)) + `)` }
	set, err := readSettingsFrom(ctx, q, settings.Definitions)
	if err != nil {
		return nil, err
	}
	global := set.Bool(settings.KeyStatusChecksEnabled)

	dashes := map[string]gateDash{}
	if err := eachRow(ctx, q, `SELECT id, name, path, position, status_checks_enabled IS NOT NULL, status_interval_minutes,
  status_timeout_seconds, admin_only FROM dashboards`, func(s scanner) error {
		var id string
		var d gateDash
		var off bool
		var interval, timeout sql.NullInt64
		if err := s.Scan(&id, &d.name, &d.path, &d.position, &off, &interval, &timeout, &d.adminOnly); err != nil {
			return err
		}
		if off {
			d.own.StatusChecksEnabled = new(bool) // Off: its one value besides following the global setting
		}
		if interval.Valid {
			d.own.StatusCheckIntervalMinutes = new(int(interval.Int64))
		}
		if timeout.Valid {
			d.own.StatusCheckTimeoutSeconds = new(int(timeout.Int64))
		}
		dashes[id] = d
		return nil
	}); err != nil {
		return nil, failure(statusTilesReadFailed, "reading the dashboards", err)
	}
	tabs := map[string]gateTab{}
	if err := eachRow(ctx, q, `SELECT id, dashboard_id, name, position, stops_status_checks FROM tabs`, func(s scanner) error {
		var id string
		var t gateTab
		if err := s.Scan(&id, &t.dash, &t.name, &t.position, &t.stops); err != nil {
			return err
		}
		tabs[id] = t
		return nil
	}); err != nil {
		return nil, failure(statusTilesReadFailed, "reading the tabs", err)
	}
	folders := map[string]gateFolder{}
	folderQuery, folderArgs := `SELECT i.id, i.name, coalesce(i.tab_id, ''), coalesce(i.parent_folder_id, ''), i.position,
  f.stops_status_checks FROM items i JOIN folders f ON f.item_id = i.id`, []any(nil)
	if only != nil { // the folders holding the asked tiles, from the tile up
		folderQuery = `WITH RECURSIVE up(id) AS (SELECT parent_folder_id FROM items WHERE ` + inOnly("id") + `
    AND parent_folder_id IS NOT NULL
  UNION SELECT p.parent_folder_id FROM items p JOIN up ON p.id = up.id WHERE p.parent_folder_id IS NOT NULL)
` + folderQuery + ` WHERE i.id IN (SELECT id FROM up)`
		folderArgs = onlyArgs
	}
	if err := eachRow(ctx, q, folderQuery, func(s scanner) error {
		var id string
		var f gateFolder
		if err := s.Scan(&id, &f.name, &f.tab, &f.parent, &f.position, &f.stops); err != nil {
			return err
		}
		folders[id] = f
		return nil
	}, folderArgs...); err != nil {
		return nil, failure(statusTilesReadFailed, "reading the folders", err)
	}
	codes := map[string][]configdoc.CodeRange{}
	codeQuery, codeArgs := `SELECT item_id, from_code, to_code FROM link_tile_up_codes ORDER BY item_id, from_code`, []any(nil)
	if only != nil {
		codeQuery = `SELECT item_id, from_code, to_code FROM link_tile_up_codes WHERE ` + inOnly("item_id") +
			` ORDER BY item_id, from_code`
		codeArgs = onlyArgs
	}
	if err := eachRow(ctx, q, codeQuery,
		func(s scanner) error {
			var id string
			var r configdoc.CodeRange
			if err := s.Scan(&id, &r.Lo, &r.Hi); err != nil {
				return err
			}
			codes[id] = append(codes[id], r)
			return nil
		}, codeArgs...); err != nil {
		return nil, failure(statusTilesReadFailed, "reading the tiles' up codes", err)
	}

	var out []sortedTile
	var damaged error
	addressed, tileArgs := "", []any(nil)
	if only != nil {
		addressed, tileArgs = ` WHERE `+inOnly("i.id"), onlyArgs
	}
	if err := eachRow(ctx, q, `SELECT i.id, i.name, coalesce(i.tab_id, ''), coalesce(i.parent_folder_id, ''), i.position,
  coalesce(l.url, ''), l.status_check, coalesce(l.check_timeout_seconds, 0), coalesce(l.check_must_contain, ''),
  l.open_mode IS 'iframe'
  FROM items i JOIN link_tiles l ON l.item_id = i.id`+addressed, func(s scanner) error {
		var c CheckedTile
		var tabID, parent string
		var position int
		var on bool
		if err := s.Scan(&c.ID, &c.Name, &tabID, &parent, &position, &c.URL, &on, &c.Rules.TimeoutSeconds,
			&c.Rules.MustContain, &c.InsideHOPS); err != nil {
			return err
		}
		if !noAddress && !Checkable(&Item{Kind: KindLink, Link: &Link{URL: c.URL}}) {
			return nil // never probed: the one rule (Checkable)
		}
		c.Rules.UpCodes = codes[c.ID]
		c.TCP = strings.HasPrefix(strings.ToLower(c.URL), "ssh://")
		key, err := placeTile(&c, tabID, parent, position, tabs, folders)
		if err != nil {
			damaged = err
			return err
		}
		d, ok := dashes[c.DashboardID]
		if !ok {
			damaged = fmt.Errorf("the tile %s is on tab %s of dashboard %s, which isn't there", c.ID, c.TabID, c.DashboardID)
			return damaged
		}
		c.Dashboard, c.DashboardPath, c.AdminOnly = d.name, d.path, d.adminOnly
		key = append([]int{d.position}, key...)

		eff := d.own.Effective(set)
		c.IntervalMinutes, c.TimeoutSeconds = eff.StatusCheckIntervalMinutes, eff.StatusCheckTimeoutSeconds
		if c.Rules.TimeoutSeconds > 0 {
			c.TimeoutSeconds = c.Rules.TimeoutSeconds
		}

		// The gates, outermost first; the first that stops the tile decides.
		folderStops := make([]bool, len(c.FolderIDs))
		for i, id := range c.FolderIDs {
			folderStops[i] = folders[id].stops
		}
		c.On, c.Source = decideCheck(global, d.own.ChecksOff(), tabs[c.TabID].stops, folderStops, on)
		switch c.Source { // the global setting has no id
		case SourceDashboard:
			c.SourceID = c.DashboardID
		case SourceTab:
			c.SourceID = c.TabID
		case SourceTile:
			c.SourceID = c.ID
		case SourceFolder:
			c.SourceID = c.FolderIDs[folderIndex(folderStops)]
		}
		out = append(out, sortedTile{c, key})
		return nil
	}, tileArgs...); err != nil {
		if damaged != nil {
			return nil, failure(statusTilesReadFailed, "placing a link tile", fmt.Errorf("%w: %v", errDamagedPlace, damaged))
		}
		return nil, failure(statusTilesReadFailed, "reading the link tiles", err)
	}
	sort.Slice(out, func(i, j int) bool { return slices.Compare(out[i].key, out[j].key) < 0 })
	tiles := make([]CheckedTile, len(out))
	for i, s := range out {
		tiles[i] = s.tile
	}
	return tiles, nil
}

// errDamagedPlace: a tile's tab, folder or dashboard isn't there, or its folders hold one another in a ring.
var errDamagedPlace = errors.New("a tile's place is damaged")

// placeTile fills in c's tab, dashboard id and folders (outermost first) and returns the positions from the tab's
// down to the tile's, led by the tab's.
func placeTile(c *CheckedTile, tabID, parent string, position int, tabs map[string]gateTab,
	folders map[string]gateFolder) ([]int, error) {
	key := []int{position}
	for parent != "" {
		f, ok := folders[parent]
		if !ok {
			return nil, fmt.Errorf("the tile %s is in folder %s, which isn't there", c.ID, parent)
		}
		if len(c.FolderIDs) > len(folders) {
			return nil, fmt.Errorf("the folders holding the tile %s hold one another in a ring", c.ID)
		}
		c.FolderIDs = append([]string{parent}, c.FolderIDs...)
		c.Folders = append([]string{f.name}, c.Folders...)
		key = append([]int{f.position}, key...)
		tabID, parent = f.tab, f.parent
	}
	t, ok := tabs[tabID]
	if !ok {
		return nil, fmt.Errorf("the tile %s is on tab %q, which isn't there", c.ID, tabID)
	}
	c.TabID, c.Tab, c.DashboardID = tabID, t.name, t.dash
	return append([]int{t.position}, key...), nil
}

// decideCheck is the gate rule: the global setting, the dashboard, the tab, then the folders outermost first; the
// first that stops the tile decides, otherwise the tile's own On or Off.
func decideCheck(global, dashOff, tabStops bool, folderStops []bool, tileOn bool) (bool, CheckSource) {
	switch {
	case !global:
		return false, SourceGlobal
	case dashOff:
		return false, SourceDashboard
	case tabStops:
		return false, SourceTab
	case folderIndex(folderStops) >= 0:
		return false, SourceFolder
	}
	return tileOn, SourceTile
}

// folderIndex is the outermost folder that stops the checks, or -1.
func folderIndex(stops []bool) int { return slices.Index(stops, true) }

// Result is one probe's result, with the address and rules the probe used, so it is kept only while they are still
// the tile's.
type Result struct {
	ItemID string
	// URL and Rules are the tile's as CheckedTiles read them for the probe.
	URL   string
	Rules configdoc.StatusRules
	// CheckedAt is when the probe ran, by the checker's clock; stored as ms since 1970, UTC. A zero time is refused.
	CheckedAt  time.Time
	ResponseMS *int64 // nil: none measured
	Outcome    string // one of StatusOutcomes
	HTTPCode   int    // 0: none
	// SentTo: a connection that failed where the tile's own address sent the check on to (a redirect): that place's
	// address (scheme, host and port); "" otherwise. Task 5.A8b, W2.
	SentTo string
}

// StatusSentToMaxChars is the most characters tile_status.sent_to holds (a longer address is cut, ending in "…").
const StatusSentToMaxChars = 300

// ResultsWritten is how WriteResults went: Written results were saved; Skipped ones were for a tile deleted since
// the probe, or one whose address or rules changed, or that was turned Off (its result would be old data, R3).
type ResultsWritten struct {
	Written int
	Skipped int
}

// writeResult saves ?1's result only while its link tile is as the probe saw it: On, with the same address, wait,
// "must contain" text and up codes. failing_since_at starts at the first failure, is kept while it fails, and goes
// with an ok.
const writeResult = `INSERT INTO tile_status (item_id, checked_at, response_ms, outcome, http_code, failing_since_at, sent_to)
SELECT l.item_id, ?2, ?3, ?4, ?5,
  CASE WHEN ?4 = 'ok' THEN NULL
    ELSE coalesce((SELECT s.failing_since_at FROM tile_status s WHERE s.item_id = l.item_id), ?2) END,
  ?10
FROM link_tiles l
WHERE l.item_id = ?1 AND l.status_check = 1 AND l.url IS ?6 AND l.check_timeout_seconds IS ?7
  AND l.check_must_contain IS ?8
  AND (SELECT group_concat(c.from_code || '-' || c.to_code, ',' ORDER BY c.from_code)
    FROM link_tile_up_codes c WHERE c.item_id = l.item_id) IS ?9
ON CONFLICT (item_id) DO UPDATE SET checked_at = excluded.checked_at, response_ms = excluded.response_ms,
  outcome = excluded.outcome, http_code = excluded.http_code, failing_since_at = excluded.failing_since_at,
  sent_to = excluded.sent_to`

// WriteResults saves the results in one transaction. A result for a tile that is gone or changed since its probe
// is skipped and counted, never a failed batch. A result HOPS can't hold (no tile, no time, an outcome it doesn't
// know) is a fault in HOPS: nothing of the batch is written. A failed write writes nothing.
func WriteResults(ctx context.Context, db *sql.DB, results []Result) (ResultsWritten, error) {
	var w ResultsWritten
	for _, r := range results {
		var bad string
		switch {
		case r.ItemID == "":
			bad = "a result names no tile"
		case r.CheckedAt.IsZero():
			bad = "the result for tile " + r.ItemID + " has no time"
		case !slices.Contains(StatusOutcomes, r.Outcome):
			bad = fmt.Sprintf("the result for tile %s has the outcome %q, not one of %s", r.ItemID, r.Outcome,
				strings.Join(StatusOutcomes, ", "))
		case r.ResponseMS != nil && *r.ResponseMS < 0:
			bad = "the result for tile " + r.ItemID + " has a negative response time"
		}
		if bad != "" {
			return w, failure(statusWriteFailed, "checking the results", fmt.Errorf("%w: %s", errFaultInHOPS, bad))
		}
	}
	if len(results) == 0 {
		return w, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return w, failure(statusWriteFailed, "starting the write", err)
	}
	defer func() { _ = tx.Rollback() }() // after a commit it does nothing; before one, nothing is written
	stmt, err := tx.PrepareContext(ctx, writeResult)
	if err != nil {
		return w, failure(statusWriteFailed, "preparing the write", err)
	}
	defer func() { _ = stmt.Close() }() // closed with the transaction; its error changes nothing written
	for _, r := range results {
		var response, code any
		if r.ResponseMS != nil {
			response = *r.ResponseMS
		}
		if r.HTTPCode != 0 {
			code = r.HTTPCode
		}
		res, err := stmt.ExecContext(ctx, r.ItemID, r.CheckedAt.UTC().UnixMilli(), response, r.Outcome, code,
			nullText(r.URL), nullCount(r.Rules.TimeoutSeconds), nullText(r.Rules.MustContain), upCodesText(r.Rules.UpCodes),
			nullText(truncRunes(r.SentTo, StatusSentToMaxChars)))
		if err != nil {
			return ResultsWritten{}, failure(statusWriteFailed, "writing the result for tile "+r.ItemID, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return ResultsWritten{}, failure(statusWriteFailed, "counting the result written for tile "+r.ItemID, err)
		}
		if n == 0 {
			w.Skipped++
		} else {
			w.Written++
		}
	}
	if err := tx.Commit(); err != nil {
		return ResultsWritten{}, failure(statusWriteFailed, "committing the results", err)
	}
	return w, nil
}

// upCodesText is the up codes as writeResult's group_concat spells them ("200-299,404-404"), or nil for none.
func upCodesText(codes []configdoc.CodeRange) any {
	if len(codes) == 0 {
		return nil
	}
	parts := make([]string, len(codes))
	for i, c := range codes {
		parts[i] = strconv.Itoa(c.Lo) + "-" + strconv.Itoa(c.Hi)
	}
	return strings.Join(parts, ",")
}

// PruneUnchecked removes the result of every tile not in checked (the tiles the checker checks now), and says how
// many it removed.
func PruneUnchecked(ctx context.Context, db *sql.DB, checked []string) (int, error) {
	keep := make(map[string]bool, len(checked))
	for _, id := range checked {
		keep[id] = true
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, failure(statusPruneFailed, "starting the removal", err)
	}
	defer func() { _ = tx.Rollback() }() // after a commit it does nothing; before one, nothing is removed
	var gone []any
	if err := eachRow(ctx, tx, `SELECT item_id FROM tile_status`, func(s scanner) error {
		var id string
		if err := s.Scan(&id); err != nil {
			return err
		}
		if !keep[id] {
			gone = append(gone, id)
		}
		return nil
	}); err != nil {
		return 0, failure(statusPruneFailed, "reading the results", err)
	}
	for start := 0; start < len(gone); start += idChunk {
		part := gone[start:min(start+idChunk, len(gone))]
		if _, err := tx.ExecContext(ctx, `DELETE FROM tile_status WHERE item_id IN (`+placeholders(len(part))+`)`,
			part...); err != nil {
			return 0, failure(statusPruneFailed, "removing the results", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, failure(statusPruneFailed, "committing the removal", err)
	}
	return len(gone), nil
}

// idChunk is how many ids one statement names, well inside SQLite's limit on parameters.
const idChunk = 500

func placeholders(n int) string { return "?" + strings.Repeat(", ?", n-1) }

// TileStatus is one tile's stored result.
type TileStatus struct {
	ItemID       string
	CheckedAt    time.Time // UTC
	ResponseMS   *int64    // nil: none measured
	Outcome      string
	HTTPCode     int       // 0: none
	FailingSince time.Time // UTC; zero while the check isn't failing
	SentTo       string    // Result.SentTo
}

// ReadResults reads the stored results of the tiles in ids, and only those; a tile with no result (never checked,
// or its result removed) isn't in the answer.
func ReadResults(ctx context.Context, db *sql.DB, ids []string) ([]TileStatus, error) {
	seen := map[string]bool{}
	var args []any
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			args = append(args, id)
		}
	}
	var out []TileStatus
	for start := 0; start < len(args); start += idChunk {
		part := args[start:min(start+idChunk, len(args))]
		if err := eachRow(ctx, db, `SELECT item_id, checked_at, response_ms, outcome, http_code, failing_since_at, coalesce(sent_to, '')
  FROM tile_status WHERE item_id IN (`+placeholders(len(part))+`)`, func(s scanner) error {
			var r TileStatus
			var checked int64
			var response, code, failing sql.NullInt64
			if err := s.Scan(&r.ItemID, &checked, &response, &r.Outcome, &code, &failing, &r.SentTo); err != nil {
				return err
			}
			r.CheckedAt = time.UnixMilli(checked).UTC()
			if response.Valid {
				ms := response.Int64
				r.ResponseMS = &ms
			}
			r.HTTPCode = int(code.Int64)
			if failing.Valid {
				r.FailingSince = time.UnixMilli(failing.Int64).UTC()
			}
			out = append(out, r)
			return nil
		}, part...); err != nil {
			return nil, failure(statusResultsReadFailed, "reading the status results", err)
		}
	}
	return out, nil
}

// truncRunes is s cut to n characters, ending in "…" when it was longer.
func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

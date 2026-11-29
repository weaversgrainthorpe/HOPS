package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// The old tables → the new model (design §5.2 steps 1 and 3; plan phase 2.2). A database a released HOPS
// (2.x, 3.0, 3.1) or a 3.2 development build made holds, beside its dashboards document (phase 2.1), its
// settings, icons and their categories, detectors, Discovery's categories, helpers, notices and one-time
// records, the admin and the server's secrets in tables of its own form. ReadOldTables reads them, each by
// name: a table the release didn't have is allowed (listed where that matters), and each table's columns are
// checked first, so a table that is there but can't be read is a failure naming it, never "nothing there"
// (R2). Write then puts what they hold into the new tables inside the transaction it is given, with every
// change listed (the 2.1 Change facts, convert_words.go).
//
// Reading and writing are two steps because the new tables take some of the old tables' names (icons,
// sessions, helpers…): the start-up upgrade (phase 2.4) reads, sets the old tables aside, makes the new ones
// and writes, all in its one transaction. ConvertOldTables does the read and the write for a caller that
// keeps the two apart itself.
//
// Not read: config (the dashboards document: phase 2.1's converter), config_archive (owner: "Drop them"),
// Discovery's scans (decision 8: cleared, and said), last_run_version (phase 2.4's version check).
// Unwired: nothing in HOPS calls it yet (phase 2.4 does).

// An OldForm is which HOPS made the old database, as phase 2.4 finds it (design §5.1): it decides the
// defaults of decision 6 and which tables are expected.
type OldForm string

const (
	// OldHOPS2: HOPS 2.0 to 2.2.1 (a config document of schemaVersion 2).
	OldHOPS2 OldForm = "2.x"
	// OldHOPS3: HOPS 3.0.x and 3.1.x (schemaVersion 3, layoutVersion 2): one schema.
	OldHOPS3 OldForm = "3.0-3.1"
	// OldHOPS32Dev: a 3.2 development build (layoutVersion 3, no dashboards table): accepted, not promised
	// (decision 11, "Accept, no extra code").
	OldHOPS32Dev OldForm = "3.2-dev"
)

// oldTable is one old table as it is read: the columns read (each must be there) and the ones read when
// they are (added by a later release).
type oldTable struct {
	name      string
	need, opt []string
	count     bool // only how many rows it holds is read
}

// oldTables are every old table the conversion reads, in reading order.
var oldTables = []oldTable{
	{name: "users", need: []string{"id", "username", "password_hash"}, opt: []string{"must_change_password"}},
	{name: "server_secrets", need: []string{"name", "value", "created_at"}},
	{name: "app_settings", need: []string{"key", "value"}},
	{name: "settings_once", need: []string{"id", "detail"}, opt: []string{"applied_at"}},
	{name: "icon_categories", need: []string{"id", "name", "icon", "order_num", "is_preset"}},
	{name: "icons", need: []string{"id", "name", "icon", "category_id", "color", "image_url", "is_preset"}},
	{name: "discovery_categories", need: []string{"slug", "name", "icon"}, opt: []string{"created_at"}},
	{name: "user_detectors", need: []string{"id", "name", "icon", "category", "description", "ports", "paths",
		"url_path", "body_contains", "title_contains", "header_keys", "confidence", "enabled", "created_at",
		"updated_at"}, opt: []string{"favicon_hashes", "body_patterns", "title_patterns", "header_patterns",
		"cert_names", "cert_patterns", "base_hash"}},
	{name: "helpers", need: []string{"id", "name", "secret_hash", "account", "os", "arch", "version", "link",
		"last_seen", "created_at", "paired_at"}},
	{name: "helper_codes", need: []string{"hash", "expires_at", "used"}},
	{name: "helper_move_keys", need: []string{"helper_id", "public_key"}},
	{name: "status_history", need: []string{"started_at"}},
	{name: "dismissed_notices", need: []string{"id"}},
	{name: "armed_notices", need: []string{"id", "text"}, opt: []string{"created_at"}},
	{name: "once_markers", need: []string{"name", "state"}, opt: []string{"updated_at"}},
	// Only counted: what they held isn't carried, and the count is what is said.
	{name: "sessions", count: true},
	{name: "scans", count: true},
	{name: "status_cache", count: true},
	{name: "status_failing", count: true},
	{name: "version_check", count: true},
	{name: "removed_pictures", count: true},
}

// expectedOldTables are the tables each form always has and whose absence matters, so a missing one is
// listed (R2: "can't find it" is said, never taken as "it held nothing").
var expectedOldTables = map[OldForm][]string{
	OldHOPS2:     {"users", "app_settings", "icon_categories", "icons"},
	OldHOPS3:     {"users", "app_settings", "icon_categories", "icons"},
	OldHOPS32Dev: {"users", "app_settings", "icon_categories", "icons"},
}

// normallyFilledOldTables are the tables a HOPS always fills by itself, so an empty one is listed (R2).
var normallyFilledOldTables = []string{"users", "app_settings", "icon_categories"}

// oldTableWords names each old table for the admin: what it held.
var oldTableWords = map[string]string{
	"users": "the admin's sign-in", "server_secrets": "HOPS's own secret keys", "app_settings": "settings",
	"settings_once": "records of one-time steps", "icon_categories": "icon categories", "icons": "icons",
	"discovery_categories": "Discovery's categories", "user_detectors": "detectors",
	"helpers": "HOPS helpers (paired computers)", "helper_codes": "pairing codes",
	"helper_move_keys": "HOPS helpers' Move keys", "status_history": "the date status tracking began",
	"dismissed_notices": "dismissed notices", "armed_notices": "notices", "once_markers": "records of one-time steps",
	"sessions": "sign-ins", "scans": "Discovery's scans", "status_cache": "status check results",
	"status_failing": "the times links started failing", "version_check": "the last check for a new release",
	"removed_pictures": "lists of removed pictures",
}

// oldRow is one row as read: each column's value as SQLite gave it (int64, float64, string, []byte or nil).
type oldRow map[string]any

// OldTables is what the old tables hold, read into memory (design §5.2 step 3).
type OldTables struct {
	Form   OldForm
	rows   map[string][]oldRow // by table; a table that isn't there has no key
	counts map[string]int      // the counted tables that are there
}

// The plain words of a failure to read.
func oldTableUnreadable(table string) string {
	what := oldTableWords[table]
	if what == "" {
		what = "records"
	}
	return "HOPS couldn't read its old table of " + what + " (" + table + "), so it changed nothing and keeps your " +
		"data as it was. Open Details to see why. Restore your latest backup in Settings › Backups if it keeps happening"
}

// ReadOldTables reads every old table q holds, each by name, into memory. A table that is there but lacks a
// column it needs, or can't be read, is a failure naming it (nothing is read further, nothing written).
func ReadOldTables(ctx context.Context, q querier, form OldForm) (*OldTables, error) {
	if _, ok := expectedOldTables[form]; !ok {
		return nil, failure(convertFailed, "reading the old tables", fmt.Errorf("no such old form %q", form))
	}
	out := &OldTables{Form: form, rows: map[string][]oldRow{}, counts: map[string]int{}}
	for _, t := range oldTables {
		cols, there, err := oldColumns(ctx, q, t.name)
		if err != nil {
			return nil, failure(oldTableUnreadable(t.name), "reading the columns of the old table "+t.name, err)
		}
		if !there {
			continue
		}
		if t.count {
			var n int
			if err := q.QueryRowContext(ctx, `SELECT count(*) FROM "`+t.name+`"`).Scan(&n); err != nil {
				return nil, failure(oldTableUnreadable(t.name), "counting the rows of the old table "+t.name, err)
			}
			out.counts[t.name] = n
			continue
		}
		read := []string{}
		for _, c := range t.need {
			if !cols[c] {
				return nil, failure(oldTableUnreadable(t.name), "the old table "+t.name+" has no column "+c, nil)
			}
			read = append(read, c)
		}
		for _, c := range t.opt {
			if cols[c] {
				read = append(read, c)
			}
		}
		rows, err := readOldRows(ctx, q, t.name, read)
		if err != nil {
			return nil, failure(oldTableUnreadable(t.name), "reading the old table "+t.name, err)
		}
		out.rows[t.name] = rows
	}
	return out, nil
}

// oldColumns is the columns of table, and whether it is there at all.
func oldColumns(ctx context.Context, q querier, table string) (map[string]bool, bool, error) {
	var kind string
	err := q.QueryRowContext(ctx, `SELECT type FROM sqlite_master WHERE name = ? AND type IN ('table', 'view') ORDER BY type`, table).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if kind != "table" {
		return nil, true, fmt.Errorf("it is a %s, not a table", kind)
	}
	rows, err := q.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = rows.Close() }() // read-only; an error reading is returned by rows.Err below
	cols := map[string]bool{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, true, err
		}
		cols[c] = true
	}
	if err := rows.Err(); err != nil {
		return nil, true, err
	}
	if len(cols) == 0 {
		return nil, true, errors.New("SQLite lists no columns for it")
	}
	return cols, true, nil
}

// readOldRows reads cols of every row of table, in the order SQLite keeps them.
func readOldRows(ctx context.Context, q querier, table string, cols []string) ([]oldRow, error) {
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = `"` + c + `"`
	}
	rows, err := q.QueryContext(ctx, `SELECT `+strings.Join(quoted, ", ")+` FROM "`+table+`" ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() // read-only; an error reading is returned by rows.Err below
	var out []oldRow
	for rows.Next() {
		vals := make([]any, len(cols))
		dest := make([]any, len(cols))
		for i := range vals {
			dest[i] = &vals[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		r := oldRow{}
		for i, c := range cols {
			r[c] = vals[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// text is a column as text ("" for none); a BLOB reads as its bytes.
func (r oldRow) text(col string) string {
	switch v := r[col].(type) {
	case string:
		return v
	case []byte:
		return string(v)
	case int64:
		return fmt.Sprint(v)
	case float64:
		return fmt.Sprint(v)
	case time.Time: // the driver reads a DATETIME column as a time
		return hopstime.StampNano(v)
	}
	return ""
}

// integer is a column as a whole number; false when it isn't one.
func (r oldRow) integer(col string) (int64, bool) {
	switch v := r[col].(type) {
	case int64:
		return v, true
	case float64:
		if v == float64(int64(v)) {
			return int64(v), true
		}
	case string:
		var n int64
		if _, err := fmt.Sscan(strings.TrimSpace(v), &n); err == nil {
			return n, true
		}
	}
	return 0, false
}

// yes is a 0/1 (or true/false) column; false for anything else.
func (r oldRow) yes(col string) bool {
	if n, ok := r.integer(col); ok {
		return n != 0
	}
	s := strings.ToLower(r.text(col))
	return s == "true" || s == "t"
}

// bytes is a column as bytes (a text reads as its bytes).
func (r oldRow) bytes(col string) []byte {
	switch v := r[col].(type) {
	case []byte:
		return v
	case string:
		return []byte(v)
	}
	return nil
}

// OldConverted is what Write did.
type OldConverted struct {
	// Changes is every change made, as facts (the upgrade's listing, design §5.3).
	Changes []Change
	// StatusTrackingSince is when status tracking began (status_history; the upgrade's time when the old
	// database has none): data_facts.status_tracking_since_at, which phase 2.4 writes with last_run_version.
	StatusTrackingSince int64
	// IconCategories is each old icon category's id → the category it is now, as a pointer ("yours:<id>" or a
	// built-in's key), for the icons of yours that phase 2.3 brings in.
	IconCategories map[string]string
	// YourIconPictures are the icons of yours whose picture is a file in the old data folder: phase 2.3 brings
	// each in through the one door, with its name and category.
	YourIconPictures []OldIconPicture
	// PictureUses are the rows (a category's or a detector's icon) that point at a picture of yours: phase 2.3
	// points each at its icon once the picture is in (until then each shows HOPS's generic icon).
	PictureUses []OldPictureUse
	// NotConverted are the old tables read but not converted in this phase, with how many rows each holds,
	// for the report (status_cache and status_failing: see the phase report's question).
	NotConverted map[string]int
}

// OldIconPicture is one icon of yours whose picture is a file.
type OldIconPicture struct {
	OldID    string
	Name     string
	Category string // a pointer: "yours:<id>" or a built-in category's key
	Address  string // the old image_url ("/icons/upload-1.png")
	Colour   string // its colour, if it had one (kept only on a built-in; listed if dropped by phase 2.3)
}

// OldPictureUse is one row that points at a picture of yours.
type OldPictureUse struct {
	Table   string // icon_categories, discovery_categories or detectors
	RowID   int64
	Address string // the old picture address ("/icons/upload-1.png")
}

// ConvertOldTables reads the old tables from old and writes them into the new tables in tx (which must
// already hold the new schema), at now (HOPS's clock, ms).
func ConvertOldTables(ctx context.Context, old querier, tx querier, form OldForm, now int64) (*OldConverted, error) {
	d, err := ReadOldTables(ctx, old, form)
	if err != nil {
		return nil, err
	}
	return d.Write(ctx, tx, now)
}

// oldConv is one Write.
type oldConv struct {
	ctx context.Context
	q   querier
	d   *OldTables
	now int64
	out *OldConverted
	// iconRows: built-in keys with a thin row this conversion made, and the old row's name that made it.
	iconRows map[string]string
	// discoveryCats: each old discovery category's slug → its pointer now.
	discoveryCats map[string]string
}

func (c *oldConv) note(ch Change) { c.out.Changes = append(c.out.Changes, ch) }

// writeFailed is any write's failure: nothing is kept (the caller rolls back).
func writeFailed(step string, err error) error { return failure(convertFailed, step, err) }

// Write puts what the old tables hold into the new tables in q, a transaction holding the new schema (and,
// for its thin rows, anything else the upgrade writes in it), at now. Every change is listed. A failure is
// returned and the caller rolls the transaction back, so nothing is half written.
func (d *OldTables) Write(ctx context.Context, q querier, now int64) (*OldConverted, error) {
	c := &oldConv{ctx: ctx, q: q, d: d, now: now, iconRows: map[string]string{}, discoveryCats: map[string]string{},
		out: &OldConverted{IconCategories: map[string]string{}, NotConverted: map[string]int{}, StatusTrackingSince: now}}
	c.tablesThere()
	steps := []func() error{c.admin, c.secrets, c.settings, c.iconCategories, c.icons, c.discoveryCategories,
		c.detectors, c.helpers, c.onceRecords, c.statusHistory}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, err
		}
	}
	c.notices()
	c.notCarried()
	return c.out, nil
}

// tablesThere lists an expected table that isn't there, and a normally filled one that is empty.
func (c *oldConv) tablesThere() {
	for _, t := range expectedOldTables[c.d.Form] {
		if _, ok := c.d.rows[t]; !ok {
			c.note(Change{Kind: ChangeOldTableMissing, Field: t})
		}
	}
	for _, t := range normallyFilledOldTables {
		if rows, ok := c.d.rows[t]; ok && len(rows) == 0 {
			c.note(Change{Kind: ChangeOldTableEmpty, Field: t})
		}
	}
}

// admin: the one admin (R13). The first user is the admin; any other is listed and not kept. A user with no
// password (a backup copy's scrub) gives no admin row: the restore asks for one, as today (R17).
func (c *oldConv) admin() error {
	users := c.d.rows["users"]
	sort.SliceStable(users, func(i, j int) bool {
		a, _ := users[i].integer("id")
		b, _ := users[j].integer("id")
		return a < b
	})
	for i, u := range users {
		if i > 0 {
			c.note(Change{Kind: ChangeEntryDropped, Field: "users", Old: u.text("username"), Reason: reasonSecondAdmin})
			continue
		}
		name, hash := strings.TrimSpace(u.text("username")), u.text("password_hash")
		if name == "" || hash == "" {
			c.note(Change{Kind: ChangeNoAdmin})
			continue
		}
		if _, err := c.q.ExecContext(c.ctx, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, ?, ?, ?)`,
			name, hash, boolInt(u.yes("must_change_password"))); err != nil {
			return writeFailed("writing the admin", err)
		}
	}
	if len(users) == 0 {
		if _, there := c.d.rows["users"]; there {
			c.note(Change{Kind: ChangeNoAdmin})
		}
	}
	return nil
}

// secrets: HOPS's own secret keys, their moment as a number.
func (c *oldConv) secrets() error {
	for _, s := range c.d.rows["server_secrets"] {
		name, value := s.text("name"), s.bytes("value")
		if name == "" || value == nil {
			c.note(Change{Kind: ChangeEntryDropped, Field: "server_secrets", Old: name, Reason: reasonUnreadable})
			continue
		}
		if _, err := c.q.ExecContext(c.ctx, `INSERT INTO server_secrets (name, value, created_at) VALUES (?, ?, ?)`,
			name, value, c.moment(s.text("created_at"))); err != nil {
			return writeFailed("writing the secret key "+trunc(name), err)
		}
	}
	return nil
}

// moment is an old stored moment in milliseconds; the upgrade's time when it can't be read.
func (c *oldConv) moment(s string) int64 {
	if ms, ok := oldMoment(s); ok {
		return ms
	}
	return c.now
}

// statusHistory: when status tracking began, for data_facts (phase 2.4 writes it).
func (c *oldConv) statusHistory() error {
	for _, r := range c.d.rows["status_history"] {
		if ms, ok := oldMoment(r.text("started_at")); ok {
			c.out.StatusTrackingSince = ms
		} else {
			c.note(Change{Kind: ChangeEntryDropped, Field: "status_history", Old: r.text("started_at"), Reason: reasonUnreadable})
		}
	}
	return nil
}

// notCarried says what isn't carried (R2): the sign-ins (everyone signs in again), Discovery's scans
// (decision 8), a 3.2 build's removed-pictures lists and version check. Status results aren't converted in
// this phase (see the report's question): only counted.
func (c *oldConv) notCarried() {
	if n := c.d.counts["scans"]; n > 0 {
		c.note(Change{Kind: ChangeScansCleared, Count: n})
	}
	for _, t := range []string{"sessions", "removed_pictures", "version_check"} {
		if n := c.d.counts[t]; n > 0 {
			c.note(Change{Kind: ChangeNotCarried, Field: t, Count: n})
		}
	}
	for _, t := range []string{"status_cache", "status_failing"} {
		if n, ok := c.d.counts[t]; ok {
			c.out.NotConverted[t] = n
		}
	}
}

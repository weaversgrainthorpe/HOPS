package store

import (
	"context"
	"database/sql"
	"strings"
)

// The read side's wire (design §4.1, §4.2; phase 3.1): what GET /api/config sends about dashboards, written
// from the tables. The browser's types for it are generated from these structs (cmd/twinsgen, R28), so the
// two can't drift.

// ReadFormat is the one format number GET /api/config's answer carries for this wire form (design §4.1).
const ReadFormat = 1

// IndexEntry is what a viewer reads of a dashboard that isn't open: the switcher, the "/" redirect, the
// staleness check, the animation gates and the status tooltips (today's index entry, api/config_partial.go).
type IndexEntry struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Path      string       `json:"path"`
	Position  int          `json:"position"`
	Revision  int64        `json:"revision"`
	AdminOnly bool         `json:"adminOnly"`
	Header    Header       `json:"header,omitzero"`
	Settings  DashSettings `json:"settings,omitzero"`
}

// WireDisplay is computed per read from the settings, never stored.
type WireDisplay struct {
	AnimatedFolderBackgrounds bool   `json:"animatedFolderBackgrounds"`
	Animations                string `json:"animations"` // "on" | "off" | "always"
	StickyBars                bool   `json:"stickyBars"`
}

// WireIndexEntry is an index entry as sent: always partial (it has no tabs).
type WireIndexEntry struct {
	IndexEntry
	Display WireDisplay `json:"display"`
	Partial bool        `json:"partial"`
}

// WireDashboard is one dashboard sent in full: the tree, the pictures it points at, and what is computed per
// read.
type WireDashboard struct {
	*Dashboard
	Display     WireDisplay    `json:"display"`
	Icons       []PictureEntry `json:"icons"`
	Backgrounds []PictureEntry `json:"backgrounds"`
	// SignedOutView: the signed-out view of the dashboard, never saved back.
	SignedOutView bool `json:"signedOutView,omitempty"`
}

// WireConfig is GET /api/config's answer about the dashboards (design §4.1): each dashboard whole
// (*WireDashboard) or as an index entry (*WireIndexEntry), and the read's global facts, computed per read and never
// stored. The api package adds an admin's notices beside it (not layout). Its browser type is generated
// (cmd/twinsgen): `dashboards` is the union its tsunion tag names.
type WireConfig struct {
	Format     int   `json:"format"`
	Dashboards []any `json:"dashboards" tsunion:"WireDashboard,WireIndexEntry"`
	// ConfigRevision changes whenever any dashboard's id, path, name, place, revision or display does.
	ConfigRevision string `json:"configRevision"`
	// SignedOutButtons: the global "Show the edit and Settings buttons when signed out".
	SignedOutButtons bool `json:"signedOutButtons"`
	// DateStyle: the global "Date and time style"; TimeZone: the HOPS time zone (an IANA name).
	DateStyle string `json:"dateStyle"`
	TimeZone  string `json:"timeZone"`
	// PartyCycle: computed per read (dashboard_handlers.go).
	PartyCycle bool `json:"partyCycle,omitempty"`
	// SignedOutView: the answer is the signed-out view; AllAdminOnly: every dashboard is Admin only (the
	// viewer's "/" says so, not "No dashboards yet").
	SignedOutView bool `json:"signedOutView,omitempty"`
	AllAdminOnly  bool `json:"allAdminOnly,omitempty"`
	// Missing: the ?dashboard= key that matched no dashboard (the page decides where to go).
	Missing string `json:"missing,omitempty"`
}

// WireDashboardAnswer is GET /api/config/dashboard/{id}'s answer: the one dashboard, whole.
type WireDashboardAnswer struct {
	Format         int            `json:"format"`
	Dashboard      *WireDashboard `json:"dashboard"`
	Revision       int64          `json:"revision"`
	ConfigRevision string         `json:"configRevision"`
	SignedOutView  bool           `json:"signedOutView,omitempty"`
}

// Index is every dashboard's index entry, in their order.
func Index(ctx context.Context, db *sql.DB) ([]IndexEntry, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(readFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	return readIndex(ctx, tx)
}

// ReadIndexAndOne reads every dashboard's index entry and, in the same read transaction (so a save in between
// can't give a mixed view), the dashboard pick chooses from them in full ("" picks none: tree is nil).
func ReadIndexAndOne(ctx context.Context, db *sql.DB, pick func([]IndexEntry) string) ([]IndexEntry, *Tree, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, failure(readFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	index, err := readIndex(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	id := pick(index)
	if id == "" {
		return index, nil, nil
	}
	tree, _, err := assemble(ctx, tx, id)
	if err != nil {
		return nil, nil, err
	}
	return index, tree, nil
}

// ReadAll reads every dashboard in full, in their order, in one read transaction.
func ReadAll(ctx context.Context, db *sql.DB) ([]IndexEntry, []*Tree, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, failure(readFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	index, err := readIndex(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	trees := make([]*Tree, 0, len(index))
	for _, e := range index {
		tree, _, err := assemble(ctx, tx, e.ID)
		if err != nil {
			return nil, nil, err
		}
		trees = append(trees, tree)
	}
	return index, trees, nil
}

func readIndex(ctx context.Context, q querier) ([]IndexEntry, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, path, position, revision, admin_only, header_left, header_left_text,
  header_title, header_title_text, status_checks_enabled, status_interval_minutes, status_timeout_seconds, edit_idle_minutes,
  animated_folder_backgrounds FROM dashboards ORDER BY position`)
	if err != nil {
		return nil, failure(readFailed, "reading the dashboards list", err)
	}
	defer func() { _ = rows.Close() }() // read-only; an error reading is returned by rows.Err below
	out := []IndexEntry{}
	for rows.Next() {
		var (
			e                                IndexEntry
			left, leftText, title, titleText sql.NullString
			checks, interval, timeout, idle  sql.NullInt64
			animated                         sql.NullInt64
		)
		if err := rows.Scan(&e.ID, &e.Name, &e.Path, &e.Position, &e.Revision, &e.AdminOnly, &left, &leftText, &title, &titleText,
			&checks, &interval, &timeout, &idle, &animated); err != nil {
			return nil, failure(readFailed, "reading the dashboards list", err)
		}
		e.Header = Header{Left: left.String, LeftText: leftText.String, Title: title.String, TitleText: titleText.String}
		e.Settings = DashSettings{StatusChecksEnabled: optBool(checks), StatusCheckIntervalMinutes: optInt(interval),
			StatusCheckTimeoutSeconds: optInt(timeout), EditIdleTimeoutMinutes: optInt(idle),
			AnimatedFolderBackgrounds: optBool(animated)}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(readFailed, "reading the dashboards list", err)
	}
	return out, nil
}

// FillBuiltInAddresses gives each built-in entry (an app icon, a background preset) the address the running
// HOPS serves its picture at, so the browser can draw it (design §4.2 step 6). A set icon has none: it is drawn
// from its set by key. A built-in this HOPS doesn't have keeps no address (the plain icon, or what's behind,
// shows; Check database names it). err only when HOPS can't read its own lists.
func FillBuiltInAddresses(icons, backgrounds []PictureEntry) error {
	for i := range icons {
		e := &icons[i]
		if e.Address != "" || strings.HasPrefix(e.Ref, yoursPrefix) {
			continue
		}
		b, ok, err := BuiltInIcon(e.Ref)
		if err != nil {
			return err
		}
		if ok {
			e.Address = b.Address
		}
	}
	for i := range backgrounds {
		e := &backgrounds[i]
		if e.Address != "" || strings.HasPrefix(e.Ref, yoursPrefix) {
			continue
		}
		if b, ok := BuiltInBackground(e.Ref); ok {
			e.Address = b.Address
		}
	}
	return nil
}

// RedactForSignedOut makes d (the caller's own copy, as Assemble gives it) what a signed-out viewer may see
// (R17; today's redactInPlace): a signed-in-only remote script tile without its computer, script and time limit, and a
// status check without the tile's own rules (how long it waits, the text a page must contain, the answers that count as
// up).
func (d *Dashboard) RedactForSignedOut() {
	d.Walk(func(_ *Tab, _ []*Item, it *Item) {
		if s := it.Script; s != nil && s.SignedInOnly {
			s.Computer, s.Action, s.StopAfterMinutes = "", "", nil
		}
		if l := it.Link; l != nil {
			l.TimeoutSeconds, l.MustContain, l.UpCodes = nil, "", nil
		}
	})
}

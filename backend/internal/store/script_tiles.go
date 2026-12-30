package store

import (
	"context"
	"database/sql"
	"errors"
)

// The remote script tiles as a script run needs them (phase 3.8 a3): one tile by its dashboard and id, and a
// dashboard's remote script tiles, each a small read of the tables (never the whole dashboard).

// ScriptTileAt is what ScriptTileOn found. DashboardFound false: no dashboard has that id. Kind empty:
// the dashboard has no tile or folder with that id (at any depth). Script is set exactly for a remote script tile.
type ScriptTileAt struct {
	DashboardFound bool
	AdminOnly      bool // the dashboard is Admin only
	Kind           string
	Script         *Script
}

// OnDashboard is one remote script tile of a dashboard, by id.
type OnDashboard struct {
	ID     string
	Script Script
}

// DashboardScripts is what ScriptTilesOf found. Found false: no dashboard has that id.
type DashboardScripts struct {
	Found     bool
	AdminOnly bool
	Tiles     []OnDashboard // in no particular order
}

const scriptCols = `s.helper_id, s.script_name, s.show_output, s.when_clicked, s.stop_after_minutes, s.signed_in_only`

type scriptScan struct {
	helper, name, when sql.NullString
	show, signed       sql.NullInt64
	stop               sql.NullInt64
}

func (s *scriptScan) targets() []any {
	return []any{&s.helper, &s.name, &s.show, &s.when, &s.stop, &s.signed}
}

func (s *scriptScan) script() Script {
	return Script{Computer: s.helper.String, Action: s.name.String, ShowOutput: s.show.Int64 == 1,
		WhenClicked: s.when.String, StopAfterMinutes: optInt(s.stop), SignedInOnly: s.signed.Int64 == 1}
}

// readDashboardRow reads whether dashboard id is stored, and whether it is Admin only.
func readDashboardRow(ctx context.Context, q querier, id string) (found, adminOnly bool, err error) {
	var admin int64
	err = q.QueryRowContext(ctx, `SELECT admin_only FROM dashboards WHERE id = ?`, id).Scan(&admin)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, failure(readFailed, "reading the dashboard row", err)
	}
	return true, admin == 1, nil
}

// ScriptTileOn reads tile tileID of dashboard dashboardID, in one read-only transaction. A failure is a
// *Failure, never "not found".
func ScriptTileOn(ctx context.Context, db *sql.DB, dashboardID, tileID string) (ScriptTileAt, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ScriptTileAt{}, failure(readFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	var at ScriptTileAt
	if at.DashboardFound, at.AdminOnly, err = readDashboardRow(ctx, tx, dashboardID); err != nil || !at.DashboardFound {
		return at, err
	}
	var s scriptScan
	var hasScript bool
	err = tx.QueryRowContext(ctx, treeCTE+`SELECT i.kind, s.item_id IS NOT NULL, `+scriptCols+`
FROM tree JOIN items i ON i.id = tree.id LEFT JOIN script_tiles s ON s.item_id = i.id WHERE i.id = ?2`,
		dashboardID, tileID).Scan(append([]any{&at.Kind, &hasScript}, s.targets()...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return at, nil
	}
	if err != nil {
		return ScriptTileAt{}, failure(readFailed, "reading a remote script tile", err)
	}
	if at.Kind == KindScript {
		if !hasScript {
			return ScriptTileAt{}, &Failure{What: readFailed, Technical: "items row " + tileID + " of kind script has no script_tiles row"}
		}
		sc := s.script()
		at.Script = &sc
	}
	return at, nil
}

// ScriptTilesOf reads every remote script tile of dashboard dashboardID (at any depth), in one read-only
// transaction. A failure is a *Failure, never an empty list.
func ScriptTilesOf(ctx context.Context, db *sql.DB, dashboardID string) (DashboardScripts, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return DashboardScripts{}, failure(readFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep
	var out DashboardScripts
	if out.Found, out.AdminOnly, err = readDashboardRow(ctx, tx, dashboardID); err != nil || !out.Found {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, treeCTE+`SELECT s.item_id, `+scriptCols+`
FROM tree JOIN script_tiles s ON s.item_id = tree.id`, dashboardID)
	if err != nil {
		return DashboardScripts{}, failure(readFailed, "reading the remote script tiles", err)
	}
	defer rows.Close()
	out.Tiles = []OnDashboard{}
	for rows.Next() {
		var id string
		var s scriptScan
		if err := rows.Scan(append([]any{&id}, s.targets()...)...); err != nil {
			return DashboardScripts{}, failure(readFailed, "reading a remote script tile", err)
		}
		out.Tiles = append(out.Tiles, OnDashboard{ID: id, Script: s.script()})
	}
	if err := rows.Err(); err != nil {
		return DashboardScripts{}, failure(readFailed, "reading the remote script tiles", err)
	}
	return out, nil
}

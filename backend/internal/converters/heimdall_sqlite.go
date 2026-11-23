package converters

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	_ "modernc.org/sqlite"
)

// Heimdall's database, app.sqlite (Task 144): the one way to bring in a Heimdall older than 2.5.4,
// which has no export, and the only file that names each app's icon.
//
// The upload (already within the import size limit) is copied to a private temporary file, which is
// removed on every path, and opened read-only (mode=ro, immutable=1, query_only; this driver loads no
// extensions). Only fixed SELECTs run, and only over items and item_tag: never users, settings or any
// other table. An app's enhanced settings (items.description: JSON that can hold an API key) are never
// selected: SQLite itself answers only whether one is there.

// sqliteHeader starts every SQLite database file.
var sqliteHeader = []byte("SQLite format 3\x00")

// IsSQLite reports whether data is a SQLite database file (by its header).
func IsSQLite(data []byte) bool { return bytes.HasPrefix(data, sqliteHeader) }

// Why a SQLite file can't be imported as Heimdall's database.
var (
	// ErrHOPSDatabase: it is HOPS's own database (a backup), which is restored, not imported.
	ErrHOPSDatabase = errors.New("this file is a HOPS backup (the whole app), not a dashboard export")
	// ErrNotHeimdallDatabase: it is a database, but not Heimdall's.
	ErrNotHeimdallDatabase = errors.New("this file is a database, but not Heimdall's app.sqlite")
	// ErrDamagedDatabase: SQLite couldn't read it.
	ErrDamagedDatabase = errors.New("this database file is damaged or incomplete")
)

// MaxHeimdallRows is the most rows read from either table (far beyond any real Heimdall).
const MaxHeimdallRows = 20000

// heimdallSQLiteTimeout bounds the whole read.
const heimdallSQLiteTimeout = 20 * time.Second

// heimdallTempDir is where the private copy is made ("" is the system's temporary folder); tests
// point it at their own folder to see the copy removed.
var heimdallTempDir = ""

// ConvertFromHeimdallSQLite converts Heimdall's app.sqlite to HOPS format.
func ConvertFromHeimdallSQLite(data []byte) ([]byte, []string, error) {
	apps, err := readHeimdallSQLite(data)
	if err != nil {
		return nil, nil, err
	}
	return buildHeimdall(apps, heimdallSource{})
}

func readHeimdallSQLite(data []byte) (apps []heimdallApp, err error) {
	if !IsSQLite(data) {
		return nil, ErrNotHeimdallDatabase
	}
	f, err := os.CreateTemp(heimdallTempDir, "hops-heimdall-import-*.sqlite") // 0600
	if err != nil {
		return nil, fmt.Errorf("couldn't make a private copy of the file to read: %w", err)
	}
	path := f.Name()
	defer func() {
		if rerr := os.Remove(path); rerr != nil && !os.IsNotExist(rerr) {
			slog.Error("import: couldn't remove the private copy of a Heimdall database", "component", "import", "path", path, "error", rerr)
			if err == nil {
				err = fmt.Errorf("couldn't remove the private copy of the file: %w", rerr)
				apps = nil
			}
		}
	}()
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return nil, fmt.Errorf("couldn't make a private copy of the file to read: %w", werr)
	}
	uri, err := database.SQLiteFileURI(path, "mode=ro&immutable=1&_pragma=query_only(1)")
	if err != nil {
		return nil, fmt.Errorf("couldn't open the copy: %w", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDamagedDatabase, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), heimdallSQLiteTimeout)
	defer cancel()
	return queryHeimdall(ctx, db)
}

func queryHeimdall(ctx context.Context, db *sql.DB) ([]heimdallApp, error) {
	damaged := func(err error) error { return fmt.Errorf("%w: %v", ErrDamagedDatabase, err) }
	tables := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' LIMIT 1000`)
	if err != nil {
		return nil, damaged(err)
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, damaged(err)
		}
		tables[n] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, damaged(err)
	}
	rows.Close()
	if tables["config"] && tables["icon_categories"] {
		return nil, ErrHOPSDatabase
	}
	if !tables["items"] || !tables["item_tag"] {
		return nil, ErrNotHeimdallDatabase
	}
	cols := map[string]bool{}
	crows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info('items')`)
	if err != nil {
		return nil, damaged(err)
	}
	for crows.Next() {
		var n string
		if err := crows.Scan(&n); err != nil {
			crows.Close()
			return nil, damaged(err)
		}
		cols[n] = true
	}
	crows.Close()
	for _, c := range []string{"id", "title", "colour", "icon", "url", "description", "pinned", "order", "deleted_at", "type", "appid", "appdescription"} {
		if !cols[c] {
			return nil, ErrNotHeimdallDatabase
		}
	}

	// Every live item: apps (type 0) and tags (type 1; id 0 is the home dashboard, app.dashboard).
	irows, err := db.QueryContext(ctx, `SELECT id, title, colour, icon, url, pinned, "order", type, appid, appdescription,
		CASE WHEN description LIKE '{%' THEN 1 ELSE 0 END
		FROM items WHERE deleted_at IS NULL ORDER BY "order", id LIMIT ?`, MaxHeimdallRows+1)
	if err != nil {
		return nil, damaged(err)
	}
	type item struct {
		id   int64
		typ  int64
		app  heimdallApp
		tags []int64
	}
	var items []*item
	byID := map[int64]*item{}
	for irows.Next() {
		var (
			id, pinned, order, typ, enhanced sql.NullInt64
			title, colour, icon, url, appID  sql.NullString
			appDescription                   sql.NullString
		)
		if err := irows.Scan(&id, &title, &colour, &icon, &url, &pinned, &order, &typ, &appID, &appDescription, &enhanced); err != nil {
			irows.Close()
			return nil, damaged(err)
		}
		it := &item{id: id.Int64, typ: typ.Int64, app: heimdallApp{
			title: strings.TrimSpace(title.String), colour: strings.TrimSpace(colour.String), url: strings.TrimSpace(url.String),
			appID: appID.String, appDescription: strings.TrimSpace(appDescription.String), icon: strings.TrimSpace(icon.String),
			pinned: pinned.Int64 != 0, order: int(order.Int64), enhanced: enhanced.Int64 == 1,
		}}
		items = append(items, it)
		byID[it.id] = it
	}
	if err := irows.Err(); err != nil {
		irows.Close()
		return nil, damaged(err)
	}
	irows.Close()
	if len(items) > MaxHeimdallRows {
		return nil, fmt.Errorf("%w: it has more than %d apps and tags", ErrImportTooLarge, MaxHeimdallRows)
	}

	trows, err := db.QueryContext(ctx, `SELECT item_id, tag_id FROM item_tag ORDER BY rowid LIMIT ?`, MaxHeimdallRows*4+1)
	if err != nil {
		return nil, damaged(err)
	}
	n := 0
	for trows.Next() {
		var itemID, tagID sql.NullInt64
		if err := trows.Scan(&itemID, &tagID); err != nil {
			trows.Close()
			return nil, damaged(err)
		}
		n++
		if it, ok := byID[itemID.Int64]; ok && itemID.Valid && tagID.Valid {
			it.tags = append(it.tags, tagID.Int64)
		}
	}
	if err := trows.Err(); err != nil {
		trows.Close()
		return nil, damaged(err)
	}
	trows.Close()
	if n > MaxHeimdallRows*4 {
		return nil, fmt.Errorf("%w: it has more than %d tag entries", ErrImportTooLarge, MaxHeimdallRows*4)
	}

	var apps []heimdallApp
	for _, it := range items {
		if it.typ != 0 {
			continue
		}
		a := it.app
		for _, tid := range it.tags {
			// Tag 0 is the home dashboard; a tag that was deleted (or never was) is no folder.
			if t, ok := byID[tid]; ok && tid != 0 && t.typ == 1 && t.app.title != "" {
				a.tags = append(a.tags, t.app.title)
			}
		}
		apps = append(apps, a)
	}
	return apps, nil
}

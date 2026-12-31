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

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	_ "modernc.org/sqlite"
)

// Heimdall's database, app.sqlite (Task 144): the one way to bring in a Heimdall older than 2.5.4,
// which has no export, and the only file that names each app's icon.
//
// The file is treated as hostile. The upload (already within the import size limit) is copied to a
// private temporary file, which is removed on every path, and opened read-only (mode=ro, immutable=1,
// query_only, trusted_schema off; a 2 MB page cache and no memory mapping for this one connection;
// this driver loads no extensions). Before any row is read, the schema is checked against Heimdall's
// exact columns (checkHeimdallSchema): a computed column, a view, a trigger or a virtual table is
// refused, so every value read is one stored in the file itself, never one SQLite works out. Only
// fixed SELECTs run, over items and item_tag, with row LIMITs, each text cut to a fixed length, and a
// 10 s time limit (the context interrupts SQLite). Never users, settings or any other table. An app's
// enhanced settings (items.description when it is JSON, which can hold an API key) are never selected: SQLite
// answers only whether they are there. A description in plain words is read, as the export's is.
//
// SQLite's heap limits (hard_heap_limit, soft_heap_limit) are not used: they are for the whole
// process, so they would cap HOPS's own database too. The checks above bound the memory instead: no
// value can be bigger than the file.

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
	// ErrUnsafeDatabase: it has Heimdall's tables, but shaped as no Heimdall makes them (a column
	// HOPS doesn't know, one SQLite computes, a view or a trigger): HOPS reads none of it.
	ErrUnsafeDatabase = errors.New("this database has Heimdall's tables, but not as Heimdall makes them")
)

// UnknownColumnError is a Heimdall database whose items or item_tag table has a column HOPS doesn't know: refused as
// ErrUnsafeDatabase is (nothing is read from a file shaped as HOPS doesn't know), but a newer Heimdall than HOPS knows
// may have added the column, so its words say so (Task 5.A6). errors.Is(err, ErrUnsafeDatabase) holds for it.
type UnknownColumnError struct{ Table, Column string }

func (e *UnknownColumnError) Error() string {
	return fmt.Sprintf("%s: its %s table has a column HOPS doesn't know (%s)", ErrUnsafeDatabase, e.Table, plainerr.Quoted(e.Column))
}
func (e *UnknownColumnError) Is(target error) bool { return target == ErrUnsafeDatabase }

// heimdallColumns is every column Heimdall's items and item_tag tables have (2.4.x and 2.8.x), and
// the ones the import needs. The schema is checked against these before any row is read: a file is
// treated as hostile until it matches.
var heimdallColumns = map[string]struct{ allowed, needed []string }{
	"items": {
		allowed: []string{"id", "title", "colour", "icon", "url", "description", "pinned", "order", "deleted_at",
			"created_at", "updated_at", "type", "user_id", "class", "appid", "appdescription", "role"},
		needed: []string{"id", "title", "colour", "icon", "url", "description", "pinned", "order", "deleted_at",
			"type", "appid", "appdescription"},
	},
	"item_tag": {
		allowed: []string{"item_id", "tag_id", "created_at", "updated_at"},
		needed:  []string{"item_id", "tag_id"},
	},
}

// checkHeimdallSchema reads only the schema (sqlite_master and each table's column list) and refuses
// the file unless items and item_tag are plain tables with exactly Heimdall's columns: no column
// SQLite computes (a generated column runs its expression on every read), no view or trigger on
// them (and no view at all: Heimdall makes none), no virtual table. A HOPS backup and another database are named as such.
func checkHeimdallSchema(ctx context.Context, db *sql.DB) error {
	damaged := func(err error) error { return fmt.Errorf("%w: %v", ErrDamagedDatabase, err) }
	unsafe := func(why string) error { return fmt.Errorf("%w: %s", ErrUnsafeDatabase, why) }
	rows, err := db.QueryContext(ctx, `SELECT type, name, tbl_name, substr(COALESCE(sql, ''), 1, 40) FROM sqlite_master LIMIT 2000`)
	if err != nil {
		return damaged(err)
	}
	tables := map[string]bool{}
	var problem string
	n := 0
	for rows.Next() {
		var typ, name, tbl, sqlText string
		if err := rows.Scan(&typ, &name, &tbl, &sqlText); err != nil {
			rows.Close()
			return damaged(err)
		}
		n++
		_, ours := heimdallColumns[tbl]
		_, oursByName := heimdallColumns[name]
		switch {
		case typ == "table":
			tables[name] = true
			if oursByName && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(sqlText)), "CREATE VIRTUAL") {
				problem = fmt.Sprintf("its %s table is a virtual table", name)
			}
		case typ == "view":
			// Heimdall makes no views, and one may read from its tables: refused outright.
			problem = "it has a view (Heimdall's database has none)"
		case typ == "trigger" && (ours || oursByName):
			problem = fmt.Sprintf("it has a trigger on its %s table", tbl)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return damaged(err)
	}
	rows.Close()
	if n >= 2000 {
		return unsafe("it has far more tables than a Heimdall database")
	}
	if tables["icon_categories"] && (tables["config"] || tables["dashboards"]) { // HOPS 2.x to 3.1.0, or this one
		return ErrHOPSDatabase
	}
	if !tables["items"] || !tables["item_tag"] {
		return ErrNotHeimdallDatabase
	}
	if problem != "" {
		return unsafe(problem)
	}
	for _, table := range []string{"items", "item_tag"} {
		// Heimdall's tables are ordinary rowid tables; WITHOUT ROWID is not one it makes (review N2).
		var wr int64
		if err := db.QueryRowContext(ctx, `SELECT wr FROM pragma_table_list WHERE schema = 'main' AND name = ?`, table).Scan(&wr); err != nil {
			return damaged(err)
		}
		if wr != 0 {
			return unsafe(fmt.Sprintf("its %s table is made WITHOUT ROWID", table))
		}
		spec := heimdallColumns[table]
		allowed := map[string]bool{}
		for _, c := range spec.allowed {
			allowed[c] = true
		}
		have := map[string]bool{}
		var unknown *UnknownColumnError
		crows, err := db.QueryContext(ctx, `SELECT name, hidden FROM pragma_table_xinfo(?) LIMIT 200`, table)
		if err != nil {
			return damaged(err)
		}
		for crows.Next() {
			var name string
			var hidden int64
			if err := crows.Scan(&name, &hidden); err != nil {
				crows.Close()
				return damaged(err)
			}
			switch {
			case hidden != 0:
				problem = fmt.Sprintf("its %s table has a column SQLite computes (%s)", table, plainerr.Quoted(snippet(name)))
			case !allowed[name] && problem == "":
				unknown = &UnknownColumnError{Table: table, Column: snippet(name)}
			}
			have[name] = true
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return damaged(err)
		}
		crows.Close()
		if problem != "" {
			return unsafe(problem)
		}
		if unknown != nil {
			return unknown
		}
		for _, c := range spec.needed {
			if !have[c] {
				return ErrNotHeimdallDatabase
			}
		}
	}
	return nil
}

// MaxHeimdallRows is the most rows read from either table (far beyond any real Heimdall).
const MaxHeimdallRows = 20000

// heimdallSQLiteTimeout bounds the whole read.
const heimdallSQLiteTimeout = 10 * time.Second

// heimdallTempDir is where the private copy is made ("" is the system's temporary folder); tests
// point it at their own folder to see the copy removed.
var heimdallTempDir = ""

// ConvertFromHeimdallSQLite converts Heimdall's app.sqlite to HOPS format.
func ConvertFromHeimdallSQLite(data []byte) ([]byte, []Note, error) {
	apps, tags, err := readHeimdallSQLite(data)
	if err != nil {
		return nil, nil, err
	}
	return buildHeimdall(apps, heimdallSource{tagOrder: tags.order, tagColour: tags.colour, hiddenTags: tags.hidden})
}

// heimdallTags is what the database says about its tags: each one's place in the tag bar and colour,
// and the tags Heimdall didn't show on its home dashboard or tag list.
type heimdallTags struct {
	order  map[string]int
	colour map[string]string
	hidden []string
}

func readHeimdallSQLite(data []byte) (apps []heimdallApp, tags heimdallTags, err error) {
	if !IsSQLite(data) {
		return nil, tags, ErrNotHeimdallDatabase
	}
	f, err := os.CreateTemp(heimdallTempDir, "hops-heimdall-import-*.sqlite") // 0600
	if err != nil {
		return nil, tags, fmt.Errorf("couldn't make a private copy of the file to read: %w", err)
	}
	path := f.Name()
	defer func() {
		if rerr := os.Remove(path); rerr != nil && !os.IsNotExist(rerr) {
			slog.Error("import: couldn't remove the private copy of a Heimdall database", "component", "import", "path", path, "error", rerr)
			if err == nil {
				err = fmt.Errorf("couldn't remove the private copy of the file: %w", rerr)
				apps, tags = nil, heimdallTags{}
			}
		}
	}()
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return nil, tags, fmt.Errorf("couldn't make a private copy of the file to read: %w", werr)
	}
	uri, err := sqlitefile.URI(path, "mode=ro&immutable=1&_pragma=query_only(1)&_pragma=trusted_schema(0)&_pragma=cache_size(-2048)&_pragma=mmap_size(0)")
	if err != nil {
		return nil, tags, fmt.Errorf("couldn't open the copy: %w", err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, tags, fmt.Errorf("%w: %v", ErrDamagedDatabase, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), heimdallSQLiteTimeout)
	defer cancel()
	return queryHeimdall(ctx, db)
}

func queryHeimdall(ctx context.Context, db *sql.DB) ([]heimdallApp, heimdallTags, error) {
	var none heimdallTags
	damaged := func(err error) error { return fmt.Errorf("%w: %v", ErrDamagedDatabase, err) }
	if err := checkHeimdallSchema(ctx, db); err != nil {
		return nil, none, err
	}

	// Every live item: apps (type 0) and tags (type 1; id 0 is the home dashboard, app.dashboard).
	// Each text is cut to a length no real one comes near, so a hostile file can't hand HOPS huge values.
	irows, err := db.QueryContext(ctx, `SELECT CAST(id AS INTEGER), substr(title, 1, 500), substr(colour, 1, 50),
		substr(icon, 1, 500), substr(url, 1, 2100), CAST(pinned AS INTEGER), CAST("order" AS INTEGER),
		CAST(type AS INTEGER), substr(appid, 1, 100), substr(appdescription, 1, 4000),
		CASE WHEN ltrim(description, char(9, 10, 13, 32)) LIKE '{%' THEN 1 ELSE 0 END,
		CASE WHEN ltrim(description, char(9, 10, 13, 32)) LIKE '{%' THEN '' ELSE substr(description, 1, 4000) END
		FROM items WHERE deleted_at IS NULL ORDER BY "order", id LIMIT ?`, MaxHeimdallRows+1)
	if err != nil {
		return nil, none, damaged(err)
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
			appDescription, plainDescription sql.NullString
		)
		if err := irows.Scan(&id, &title, &colour, &icon, &url, &pinned, &order, &typ, &appID, &appDescription, &enhanced, &plainDescription); err != nil {
			irows.Close()
			return nil, none, damaged(err)
		}
		it := &item{id: id.Int64, typ: typ.Int64, app: heimdallApp{
			title: strings.TrimSpace(title.String), colour: strings.TrimSpace(colour.String), url: strings.TrimSpace(url.String),
			appID: appID.String, appDescription: strings.TrimSpace(appDescription.String), icon: strings.TrimSpace(icon.String),
			pinned: pinned.Int64 != 0, order: int(order.Int64), enhanced: enhanced.Int64 == 1, plainDescription: strings.TrimSpace(plainDescription.String),
		}}
		items = append(items, it)
		byID[it.id] = it
	}
	if err := irows.Err(); err != nil {
		irows.Close()
		return nil, none, damaged(err)
	}
	irows.Close()
	if len(items) > MaxHeimdallRows {
		return nil, none, tooBig(TooBigHeimdall, "it has more than %s apps and tags", counted.Text(MaxHeimdallRows))
	}

	trows, err := db.QueryContext(ctx, `SELECT CAST(item_id AS INTEGER), CAST(tag_id AS INTEGER) FROM item_tag ORDER BY rowid LIMIT ?`, MaxHeimdallRows*4+1)
	if err != nil {
		return nil, none, damaged(err)
	}
	n := 0
	for trows.Next() {
		var itemID, tagID sql.NullInt64
		if err := trows.Scan(&itemID, &tagID); err != nil {
			trows.Close()
			return nil, none, damaged(err)
		}
		n++
		if it, ok := byID[itemID.Int64]; ok && itemID.Valid && tagID.Valid {
			it.tags = append(it.tags, tagID.Int64)
		}
	}
	if err := trows.Err(); err != nil {
		trows.Close()
		return nil, none, damaged(err)
	}
	trows.Close()
	if n > MaxHeimdallRows*4 {
		return nil, none, tooBig(TooBigHeimdall, "its apps are in tags more than %s times", counted.Text(MaxHeimdallRows*4))
	}

	var apps []heimdallApp
	tagUsed := map[int64]bool{}
	for _, it := range items {
		if it.typ != 0 {
			continue
		}
		for _, tid := range it.tags {
			tagUsed[tid] = true
		}
		a := it.app
		for _, tid := range it.tags {
			// Tag 0 is the home dashboard; a tag that was deleted (or never was) is no folder.
			if tid == 0 {
				a.onHome = true
				continue
			}
			if t, ok := byID[tid]; ok && t.typ == 1 && t.app.title != "" {
				a.tags = append(a.tags, t.app.title)
			}
		}
		apps = append(apps, a)
	}
	tags := heimdallTags{order: map[string]int{}, colour: map[string]string{}}
	for _, it := range items {
		if it.typ == 1 && it.id != 0 && it.app.title != "" {
			if _, seen := tags.order[it.app.title]; !seen {
				tags.order[it.app.title] = it.app.order
				tags.colour[it.app.title] = it.app.colour
				// A tag with apps in it that Heimdall didn't show is listed (a tag with none is
				// no folder, so nothing about it is lost).
				if !it.app.pinned && tagUsed[it.id] {
					tags.hidden = append(tags.hidden, it.app.title)
				}
			}
		}
	}
	return apps, tags, nil
}

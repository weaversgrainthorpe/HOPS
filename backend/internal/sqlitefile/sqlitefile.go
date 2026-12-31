// Package sqlitefile opens HOPS's SQLite files: the escaped file: address every open uses (URI), and the open of the
// database HOPS runs on (Open), with the settings every connection to it needs. It is a leaf: the store, safe mode,
// the importers and the start all use it, and it uses none of them.
package sqlitefile

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// uri is a SQLite "file:" URI for an absolute path (slashes as filepath.ToSlash gives them), with query. The path
// is escaped, so a ? or # in a folder name is part of the path, not the start of a query or fragment. A Windows path
// needs the leading slash (file:///C:/…): without it "C:" was read as a host, SQLite couldn't open the file, and
// every backup failed on Windows. A network share (\\server\share\…, //server/share/… here) keeps its host in the
// path: file:////server/share/…, an empty authority and the path //server/share/…. SQLite refuses a host as the
// authority (file://server/…), and on Windows GetFullPathName turns the // back into \\server\share.
func uri(slashPath, query string) string {
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	u := url.URL{Scheme: "file", Path: slashPath, RawQuery: query}
	return u.String()
}

// URI is the escaped file: address of the file at path (made absolute), with query (such as "mode=ro").
func URI(path, query string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return uri(filepath.ToSlash(abs), query), nil
}

// connectionSettings are what every connection to HOPS's database needs, set by the driver on each connection the
// pool opens (not once on whichever connection runs a statement): foreign keys enforced, a 5-second busy wait,
// deleted rows overwritten (secure_delete: Task 113, addresses from a file that turned out public never stay readable
// in free pages) and synchronous NORMAL. WAL is the file's own mode, set once (OpenNoting).
const connectionSettings = "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=secure_delete(1)&_pragma=synchronous(1)"

// Open opens the database at dbPath as HOPS runs on it: every connection with connectionSettings, WAL, and one
// connection (SQLite works best with one writer). A path is opened as an escaped file: address (URI); ":memory:" and a
// "file:" address are used as given, with the settings added.
func Open(dbPath string) (*sql.DB, error) {
	db, _, err := OpenNoting(dbPath)
	return db, err
}

// OpenNoting is Open, and says whether SQLite took WAL for a file at a path (wal false: it stayed on a slower way of
// saving, as on a network share without shared memory), for the start, which tells the admin. Never fatal.
// ":memory:" and a "file:" address have nothing to tell (wal true).
func OpenNoting(dbPath string) (db *sql.DB, wal bool, err error) {
	var dsn string
	switch {
	case dbPath == ":memory:":
		dsn = "file::memory:?" + connectionSettings
	case strings.HasPrefix(dbPath, "file:"):
		sep := "?"
		if strings.Contains(dbPath, "?") {
			sep = "&"
		}
		dsn = dbPath + sep + connectionSettings
	default:
		u, err := URI(dbPath, connectionSettings)
		if err != nil {
			return nil, false, fmt.Errorf("failed to open database: %w", err)
		}
		dsn = u
	}
	db, err = sql.Open("sqlite", dsn)
	if err != nil {
		return nil, false, fmt.Errorf("failed to open database: %w", err)
	}
	// SQLite works best with one writer: one connection. Each one the pool ever opens has connectionSettings.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	// Test connection with a timeout to fail fast if database is unreachable
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written
		return nil, false, fmt.Errorf("failed to ping database: %w", err)
	}
	// The settings are the driver's to set: one it didn't is said, never run without (R2).
	var fk int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		db.Close() // #nosec G104 -- Close on an error path; the primary error is surfaced
		return nil, false, fmt.Errorf("failed to enable foreign keys (foreign_keys %d): %v", fk, err)
	}

	// Enable WAL mode for better concurrency (allows concurrent reads during writes)
	// The pragma answers with the mode SQLite really uses: it can stay on
	// another one (a network share without shared memory), which is slower and
	// can lock readers out. Never fatal: logged, and said to the admin (OpenNoting's wal; the start's notice).
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		db.Close() // #nosec G104 -- Close on an error path; the primary error is surfaced
		return nil, false, fmt.Errorf("failed to set WAL mode: %w", err)
	}
	wal = true
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if w := journalModeWarning(mode, dbPath); w != "" {
			slog.Warn(w, "component", "database", "journal_mode", mode)
			wal = false
		}
	}
	return db, wal, nil
}

// journalModeWarning says what is wrong when SQLite did not switch to WAL, or "" when it did. mode is what PRAGMA
// journal_mode=WAL answered.
func journalModeWarning(mode, dbPath string) string {
	if strings.EqualFold(mode, "wal") {
		return ""
	}
	if mode == "" {
		mode = "unknown"
	}
	return fmt.Sprintf("the database is using journal mode %s instead of WAL (data folder %s). This can happen when the data folder is on a network share. "+
		"HOPS still works, but it is slower and readers can be blocked while it saves; keep the data folder on a local disk", plainerr.Quoted(mode), filepath.Dir(dbPath))
}

// The reader's size (Pi Zero, tenet 4): readerConns connections at most, each with a page cache of at most
// readerCacheKiB (SQLite's own default is 2,000 KiB a connection). Reads of the whole setup use all but one of them
// (api.UseReader), so the small read that draws a dashboard never waits behind them.
const (
	readerConns    = 3
	readerCacheKiB = 1024
)

// OpenReader opens the second, read-only way into HOPS's database at dbPath, for the reads viewers' pages make (Task
// 5.A7b, owner 2026-12-21): they no longer queue behind, or in front of, everything else on the one connection HOPS
// saves through (Open). Read-only (mode=ro): a write through it fails. With the database in WAL (Open), a read on it sees
// every save finished before the read began, never a save still under way, and neither blocks the other; each read is
// its own (database/sql keeps no read open between queries), so no read sees older data than the last save. A
// database that isn't there is never made: opening it fails. Each connection the pool opens has the busy wait and the
// small cache (connections are opened as reads need them, so a failed open is a failed read, said as such).
func OpenReader(dbPath string) (*sql.DB, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return nil, fmt.Errorf("failed to open the database for reading: %w", err)
	}
	u, err := URI(dbPath, fmt.Sprintf("mode=ro&_pragma=busy_timeout(5000)&_pragma=cache_size(-%d)", readerCacheKiB))
	if err != nil {
		return nil, fmt.Errorf("failed to open the database for reading: %w", err)
	}
	db, err := sql.Open("sqlite", u)
	if err != nil {
		return nil, fmt.Errorf("failed to open the database for reading: %w", err)
	}
	db.SetMaxOpenConns(readerConns)
	db.SetMaxIdleConns(readerConns)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close() // #nosec G104 -- Close on an error path of a read-only handle; the primary error is surfaced
		return nil, fmt.Errorf("failed to open the database for reading: %w", err)
	}
	return db, nil
}

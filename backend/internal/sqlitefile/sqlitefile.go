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
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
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

// Open opens the database at dbPath as HOPS runs on it: foreign keys enforced, WAL, a 5-second busy wait, deleted
// rows overwritten (secure_delete), synchronous NORMAL, and one connection (SQLite works best with one writer).
// A path is opened as an escaped file: address (URI); ":memory:" and a "file:" address are used as given.
func Open(dbPath string) (*sql.DB, error) {
	db, _, err := OpenNoting(dbPath)
	return db, err
}

// OpenNoting is Open, and says whether SQLite took WAL for a file at a path (wal false: it stayed on a slower way of
// saving, as on a network share without shared memory), for the start, which tells the admin. Never fatal.
// ":memory:" and a "file:" address have nothing to tell (wal true).
func OpenNoting(dbPath string) (db *sql.DB, wal bool, err error) {
	dsn := dbPath
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		u, err := URI(dbPath, "")
		if err != nil {
			return nil, false, fmt.Errorf("failed to open database: %w", err)
		}
		dsn = u
	}
	db, err = sql.Open("sqlite", dsn)
	if err != nil {
		return nil, false, fmt.Errorf("failed to open database: %w", err)
	}

	// Test connection with a timeout to fail fast if database is unreachable
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written
		return nil, false, fmt.Errorf("failed to ping database: %w", err)
	}

	// Enable foreign key enforcement (SQLite disables this by default)
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		return nil, false, fmt.Errorf("failed to enable foreign keys: %w", err)
	}

	// Enable WAL mode for better concurrency (allows concurrent reads during writes)
	// The pragma answers with the mode SQLite really uses: it can stay on
	// another one (a network share without shared memory), which is slower and
	// can lock readers out. Never fatal: logged, and said to the admin (OpenNoting's wal; the start's notice).
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return nil, false, fmt.Errorf("failed to set WAL mode: %w", err)
	}
	wal = true
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if w := journalModeWarning(mode, dbPath); w != "" {
			slog.Warn(w, "component", "database", "journal_mode", mode)
			wal = false
		}
	}

	// Set busy timeout to wait up to 5 seconds if database is locked
	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		return nil, false, fmt.Errorf("failed to set busy timeout: %w", err)
	}

	// Deleted rows are overwritten with zeros, never left readable in free
	// pages (Task 113: addresses from a file that turned out public). On from
	// the start, so no write made earlier leaves a copy behind when a row
	// moves. The pool has one connection (below), so this holds for every write.
	if _, err := db.Exec("PRAGMA secure_delete=ON"); err != nil {
		return nil, false, fmt.Errorf("failed to turn on secure delete: %w", err)
	}

	// Set synchronous mode to NORMAL for better performance with WAL
	if _, err := db.Exec("PRAGMA synchronous=NORMAL"); err != nil {
		return nil, false, fmt.Errorf("failed to set synchronous mode: %w", err)
	}

	// Set connection pool settings - SQLite works best with single writer
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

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
	return fmt.Sprintf("the database is using journal mode %q instead of WAL (data folder %s). This can happen when the data folder is on a network share. "+
		"HOPS still works, but it is slower and readers can be blocked while it saves; keep the data folder on a local disk", mode, filepath.Dir(dbPath))
}

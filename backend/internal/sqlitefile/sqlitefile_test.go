package sqlitefile

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Found on Windows: every backup failed with "out of memory",
// because C:\… became file://C:%5C… and SQLite couldn't open it.
func TestSqliteURI(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/home/x/data/hops.db", "file:///home/x/data/hops.db?mode=ro"},
		{"C:/Temp/data/backups/hops-backup.db", "file:///C:/Temp/data/backups/hops-backup.db?mode=ro"},
		{"C:/My Data/a#b.db", "file:///C:/My%20Data/a%23b.db?mode=ro"},
		{"/home/x/a?b/hops.db", "file:///home/x/a%3Fb/hops.db?mode=ro"},
		{"/home/x/100%/hops.db", "file:///home/x/100%25/hops.db?mode=ro"},
		// A network share. \\server\share\… reaches uri through filepath.ToSlash as //server/share/….
		{"//server/share/data/hops.db", "file:////server/share/data/hops.db?mode=ro"},
		{"//nas.local/my share/a#b/hops.db", "file:////nas.local/my%20share/a%23b/hops.db?mode=ro"},
	}
	for _, c := range cases {
		if got := uri(c.in, "mode=ro"); got != c.want {
			t.Errorf("uri(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// SQLite reads what follows "file://" up to the next slash as an authority and
// refuses any but "" and "localhost". So a share must keep its host in the
// path: file:////server/share/x.db (empty authority, path //server/share/x.db),
// never file://server/share/x.db. This runs SQLite's own URI parser; Linux
// treats the leading // as /, so the file is really opened and created.
func TestSqliteURI_ShareFormPassesSQLitesParser(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my share#1")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "hops.db")
	db, err := sql.Open("sqlite", uri("/"+filepath.ToSlash(path), "mode=rwc"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE t (id INTEGER)"); err != nil {
		t.Fatalf("the share form did not open: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("not created where the path says: %v", err)
	}

	bad, err := sql.Open("sqlite", "file://server/share/hops.db?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer bad.Close()
	if err := bad.Ping(); err == nil {
		t.Fatal("the form that keeps the host as an authority should be refused")
	}
}

func TestJournalModeWarning(t *testing.T) {
	if got := journalModeWarning("wal", "/data/hops.db"); got != "" {
		t.Errorf("wal: got %q, want no warning", got)
	}
	if got := journalModeWarning("WAL", "/data/hops.db"); got != "" {
		t.Errorf("WAL (any case): got %q, want no warning", got)
	}
	got := journalModeWarning("delete", "/data/hops.db")
	if got == "" {
		t.Fatal("delete: want a warning")
	}
	if !strings.Contains(got, "delete") || !strings.Contains(got, "/data") {
		t.Errorf("warning must name the mode and the data folder: %q", got)
	}
	if got := journalModeWarning("", "/data/hops.db"); got == "" {
		t.Error("an unreadable (empty) mode must warn too")
	}
}

// Open turns on what every connection to HOPS's database needs.
func TestOpen_Settings(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for pragma, want := range map[string]string{"foreign_keys": "1", "journal_mode": "wal", "busy_timeout": "5000",
		"secure_delete": "1", "synchronous": "1"} {
		var got string
		if err := db.QueryRow("PRAGMA " + pragma).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if !strings.EqualFold(got, want) {
			t.Errorf("PRAGMA %s = %q, want %q", pragma, got, want)
		}
	}
	if n := db.Stats().MaxOpenConnections; n != 1 {
		t.Errorf("MaxOpenConnections = %d, want 1", n)
	}
}

// Every connection the pool opens has the safety settings, not only the first (review A6): a connection opened later
// (after the driver drops a bad one) runs with foreign keys, the busy wait and secure delete too. Two connections are
// held at once here, so the second is a new one.
func TestOpen_EveryConnectionHasTheSettings(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(2)
	ctx := context.Background()
	var conns []*sql.Conn
	for range 2 {
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		conns = append(conns, c)
	}
	for i, c := range conns {
		for pragma, want := range map[string]string{"foreign_keys": "1", "busy_timeout": "5000", "secure_delete": "1",
			"synchronous": "1", "journal_mode": "wal"} {
			var got string
			if err := c.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if !strings.EqualFold(got, want) {
				t.Errorf("connection %d: PRAGMA %s = %q, want %q", i+1, pragma, got, want)
			}
		}
	}
}

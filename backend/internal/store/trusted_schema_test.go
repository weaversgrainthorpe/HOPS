package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// Task 5.A5b item 1 (pen test F1): every connection HOPS opens, to its own database or to an uploaded or staged
// copy, has SQLite's trusted_schema off, so nothing in a database's own schema can call a function that isn't
// harmless. HOPS's own rules (its CHECKs, defaults and indexes) use only harmless built-in functions, so they still
// hold with it off.
func TestEveryConnectionHasTrustedSchemaOffAndHOPSsRulesStillHold(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hops.db")
	live, err := sqlitefile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = live.Close() })
	if err := Create(ctx, live); err != nil {
		t.Fatalf("Create with trusted_schema off: %v", err)
	}
	plain, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = plain.Close() })
	ro, err := openCopyReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	for name, db := range map[string]*sql.DB{"the live database": live, "a plain open": plain, "an uploaded copy": ro} {
		var on int
		if err := db.QueryRowContext(ctx, `PRAGMA trusted_schema`).Scan(&on); err != nil || on != 0 {
			t.Errorf("%s: trusted_schema = %d (%v), want 0", name, on, err)
		}
	}
	// HOPS's rules still refuse what they refuse, and take what they take.
	if _, err := live.ExecContext(ctx, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, '', 'x', 0)`); err == nil ||
		!strings.Contains(err.Error(), "CHECK constraint failed") {
		t.Errorf("an empty admin name: %v, want the CHECK rule to refuse it", err)
	}
	if _, err := live.ExecContext(ctx, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'boss', '$2a$10$x', 0)`); err != nil {
		t.Errorf("a sound admin row: %v", err)
	}
	if _, err := live.ExecContext(ctx, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', 'javascript:x', 0, 1)`); err == nil {
		t.Error("a dashboard path that isn't a path was taken")
	}
	if _, err := live.ExecContext(ctx, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 1)`); err != nil {
		t.Errorf("a sound dashboard: %v", err)
	}
	if err := checkOwnShape(ctx, live, FormNew); err != nil {
		t.Errorf("a fresh database isn't HOPS's own shape: %v", err)
	}
}

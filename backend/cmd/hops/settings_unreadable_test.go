package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// The can't-start page for settings HOPS couldn't read: its steps are the by-hand restore HOPS documents
// for a database that can't be used (keep a copy, unpack the backup, move it in, reset the password), with
// the real paths. It never tells anyone to copy a compressed backup over hops.db.
func TestSettingsUnreadableAtStart_TheStepsAreTheSafeRestore(t *testing.T) {
	dir := filepath.Join("srv", "hops-data")
	db := filepath.Join(dir, "hops.db")
	backups := filepath.Join(dir, "backups")
	u := settingsUnreadableAtStart(dir, filepath.Join("opt", "hops", "hops"))
	hops := filepath.Join("opt", "hops", "hops")
	want := []string{
		"1. Restart HOPS the way you installed it (for a service on Linux: sudo systemctl restart hops). A database that was busy for a moment reads fine at the next start.",
		"2. If this page comes back, put back a backup by hand. First stop HOPS, and copy " + db + " somewhere safe: your dashboards and pictures are still in it.",
		"3. On the computer that runs HOPS, open a terminal (on Windows: PowerShell) and unpack the newest backup, the newest file ending in .db.gz in " + backups + ": run " + hops + " unpack-backup followed by that file's full name. It writes a file beside it with the same name, starting unpacked- and ending in .db, and changes nothing else.",
		"4. In " + dir + ", move hops.db somewhere else, with hops.db-wal and hops.db-shm if they are there. Then move the unpacked file into " + dir + " and rename it hops.db.",
		"5. A backup holds no admin password. In the same terminal, run " + hops + " reset-password and note the user name and the temporary password it prints.",
		"6. Start HOPS and sign in with them. HOPS asks you to choose a new password.",
	}
	if len(u.Steps) != len(want) {
		t.Fatalf("steps: %q", u.Steps)
	}
	for i := range want {
		if u.Steps[i] != want[i] {
			t.Errorf("step %d:\n got %s\nwant %s", i+1, u.Steps[i], want[i])
		}
	}
	all := strings.Join(u.Steps, " ")
	for _, never := range []string{"over hops.db", "copy the newest file"} {
		if strings.Contains(all, never) {
			t.Errorf("the steps still say %q", never)
		}
	}
	if len(u.Files) != 1 || u.Files[0] != db {
		t.Errorf("files: %q", u.Files)
	}
	if !strings.HasPrefix(u.Lead, "HOPS couldn't read its settings from its database, so it has not started") {
		t.Errorf("lead: %s", u.Lead)
	}
	// With no known program path the steps name the program plainly.
	if s := settingsUnreadableAtStart(dir, "").Steps[4]; !strings.Contains(s, "run hops reset-password") {
		t.Errorf("no program path: %s", s)
	}
}

// Phase 3.6e (R3.5): the start itself takes that page when the settings row can't be read, never "every default".
// The row is gone here (a database changed outside HOPS); the answer is the page, with no settings to run on.
func TestAStartWhoseSettingsRowCantBeReadGetsTheCantStartPage(t *testing.T) {
	dir := t.TempDir()
	path := newFormDB(t, func(db *sql.DB) {
		if _, err := db.Exec(`DELETE FROM settings`); err != nil {
			t.Fatal(err)
		}
	})
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc, page := openSettingsAtStart(dir, db)
	if svc != nil || page == nil {
		t.Fatalf("the start would run: %v %+v", svc, page)
	}
	if page.Msg != settingsUnreadableAtStart(dir, "").Msg || !strings.HasPrefix(page.Lead, "HOPS couldn't read its settings from its database, so it has not started") {
		t.Fatalf("not the settings page: %+v", page)
	}
	if len(page.Files) != 1 || page.Files[0] != filepath.Join(dir, "hops.db") {
		t.Fatalf("files: %q", page.Files)
	}
	// A readable row starts as usual.
	good, err := sql.Open("sqlite", newFormDB(t, func(*sql.DB) {}))
	if err != nil {
		t.Fatal(err)
	}
	defer good.Close()
	if svc, page := openSettingsAtStart(dir, good); svc == nil || page != nil {
		t.Fatalf("a readable row: %v %+v", svc, page)
	}
}

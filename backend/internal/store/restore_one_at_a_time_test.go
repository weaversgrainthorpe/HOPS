package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// Task 5.A5b item 5 (pen test B3): two restores asked for at once shared one staging file, so backup B could be
// staged with the password typed for A, or a good backup marked damaged. One restore is got ready at a time: a
// second, asked for while the first is being got ready, is refused (ErrRestoreBeingStaged) and changes nothing; the
// first is staged whole, its own backup with its own password.
func TestOnlyOneRestoreIsGotReadyAtATime(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	mustExec(t, f.db, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'boss', '$2a$10$today', 0)`)
	mustExec(t, f.db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('a', 'Backup A', '/a', 0, 1)`)
	a := f.make(t, backupByYou)
	mustExec(t, f.db, `UPDATE dashboards SET name = 'Backup B' WHERE id = 'a'`)
	b := f.make(t, BackupStartup)

	entered, release := make(chan struct{}), make(chan struct{})
	held := false
	f.s.SetHooks(BackupHooks{Create: func(reason string) error {
		if reason == backupBeforeRestore && !held {
			held = true
			close(entered)
			<-release // A is half way: its backup unpacked and checked, its safety backup not yet made
		}
		return nil
	}})
	const hashA, hashB = "$2a$10$passwordtypedforrestoreAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "$2a$10$passwordtypedforrestoreBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	done := make(chan error, 1)
	go func() {
		_, err := f.s.StageRestore(ctx, a.FileName, hashA)
		done <- err
	}()
	<-entered
	second := make(chan error, 1)
	go func() {
		_, err := f.s.StageRestore(ctx, b.FileName, hashB)
		second <- err
	}()
	select {
	case err := <-second:
		if !errors.Is(err, ErrRestoreBeingStaged) {
			close(release)
			t.Fatalf("the second restore: %v; want ErrRestoreBeingStaged", err)
		}
	case <-time.After(10 * time.Second):
		close(release)
		t.Fatal("the second restore waited for the first instead of being refused")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("the first restore: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+f.s.PendingRestorePath()+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var name, hash string
	if err := db.QueryRow(`SELECT name FROM dashboards WHERE id = 'a'`).Scan(&name); err != nil || name != "Backup A" {
		t.Fatalf("staged dashboard %q (%v), want backup A's", name, err)
	}
	if err := db.QueryRow(`SELECT password_hash FROM admin`).Scan(&hash); err != nil || hash != hashA {
		t.Fatalf("staged password %q (%v), want the one typed for A", hash, err)
	}
	if n := count(t, f.db, `SELECT count(*) FROM backups WHERE damaged_at IS NOT NULL`); n != 0 {
		t.Fatalf("%d backups marked damaged", n)
	}
	// Once the first is staged, a restore can be got ready again (it takes the waiting one's place, as before).
	f.s.SetHooks(BackupHooks{})
	if _, err := f.s.StageRestore(ctx, b.FileName, hashB); err != nil {
		t.Fatalf("a restore after the first was staged: %v", err)
	}
}

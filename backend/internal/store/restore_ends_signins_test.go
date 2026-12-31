package store

import (
	"context"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// Task 5.A4b §2: a restore with a new admin password ends every earlier sign-in. A sign-in made before the backup
// (so its row was in the live database the backup copied) and one made after it both stop working once the restore
// is applied, and so does the old password; only the new password signs in. (The upgrade proof shows the old
// password fails in the real program; this shows the old sign-ins fail too.)
func TestARestoreEndsEveryEarlierSignIn(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	oldHash, _ := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.MinCost)
	if err := SetAdmin(ctx, f.db, Admin{Username: "admin", PasswordHash: string(oldHash)}); err != nil {
		t.Fatal(err)
	}
	today := NewSignIns(f.db)
	before, err := today.Login("old-password", 24)
	if err != nil {
		t.Fatal(err)
	}
	target := f.make(t, BackupByYou)
	after, err := today.Login("old-password", 24)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{before.SessionID, after.SessionID} {
		if _, err := today.ValidateSession(s); err != nil {
			t.Fatalf("a sign-in doesn't work before the restore: %v", err)
		}
	}
	newHash, _ := bcrypt.GenerateFromPassword([]byte("new-password"), bcrypt.MinCost)
	if _, err := f.s.StageRestore(ctx, target.FileName, string(newHash)); err != nil {
		t.Fatalf("StageRestore: %v", err)
	}
	// Staged, not yet applied: today's sign-ins still work (the restore happens at the next start).
	if _, err := today.ValidateSession(after.SessionID); err != nil {
		t.Fatalf("staging alone ended a sign-in: %v", err)
	}
	if applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached); err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	restored := NewSignIns(openLiveDB(t, f.dir))
	for name, s := range map[string]string{"made before the backup": before.SessionID, "made after the backup": after.SessionID} {
		if _, err := restored.ValidateSession(s); err == nil {
			t.Errorf("the sign-in %s still works after the restore", name)
		}
	}
	if _, err := restored.Login("old-password", 24); err == nil {
		t.Error("the old password still signs in after the restore")
	}
	if _, err := restored.Login("new-password", 24); err != nil {
		t.Errorf("the new password doesn't sign in after the restore: %v", err)
	}
}

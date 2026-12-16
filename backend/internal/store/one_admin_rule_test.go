package store

import (
	"context"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
)

// Old data with two user names, the first of them not named "admin": a password set on the admin of old data by the
// one rule (auth.TheAdmin, the first user: what a restore's new password on an older release's backup sets, and what
// safe mode's sign-in checks) is the password of the admin the upgrade keeps, so it still signs in afterwards (tenet 12).
func TestPasswordSetOnTheOldAdminLandsOnTheAdminTheUpgradeKeeps(t *testing.T) {
	db := oldDB(t, "v3.1.0", `INSERT INTO users (id, username, password_hash) VALUES (1, 'keeper', 'h1'), (2, 'admin', 'h2')`)
	temp := "a-new-password"
	hash, err := auth.HashNewPassword(temp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE users SET password_hash = ?, must_change_password = 1 WHERE id = (SELECT id `+auth.TheAdmin+`)`, hash); err != nil {
		t.Fatal(err)
	}
	mustUpgradeOld(t, db, OldHOPS3)
	a, err := ReadAdmin(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if a.Username != "keeper" {
		t.Fatalf("the upgrade kept %q, want the first user %q", a.Username, "keeper")
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(temp)) != nil {
		t.Fatal("the password doesn't sign in after the upgrade: it was set on a user the upgrade dropped")
	}
	if !a.MustChangePassword {
		t.Error("the must-change mark was lost by the upgrade")
	}
}

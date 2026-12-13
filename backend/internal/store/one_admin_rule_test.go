package store

import (
	"context"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
)

// Old data with two user names, the first of them not named "admin": `hops reset-password` (run on it before the
// upgrade, say from safe mode) gives its temporary password to the admin the upgrade keeps, so that password
// still signs in afterwards. One rule picks the admin of old data (auth.TheAdmin): the first user (tenet 12).
func TestResetBeforeTheUpgradeLandsOnTheAdminItKeeps(t *testing.T) {
	db := oldDB(t, "v3.1.0", `INSERT INTO users (id, username, password_hash) VALUES (1, 'keeper', 'h1'), (2, 'admin', 'h2')`)
	temp, err := auth.ResetPassword(db)
	if err != nil {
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
		t.Fatal("the temporary password doesn't sign in after the upgrade: the reset changed a user the upgrade dropped")
	}
	if !a.MustChangePassword {
		t.Error("the temporary password no longer asks for a new one at the next sign-in")
	}
}

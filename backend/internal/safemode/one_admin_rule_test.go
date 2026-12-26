package safemode

import (
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// Old data with two user names, the first not named "admin": the page's sign-in checks the password of the
// admin the upgrade keeps (the first user, auth.TheAdmin), not of the one it drops (tenet 12).
func TestSafeModeSignInChecksTheAdminTheUpgradeKeeps(t *testing.T) {
	path := oldFormDB(t) // id 1, named "admin"
	db, err := sqlitefile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := bcrypt.GenerateFromPassword([]byte("the-dropped-password"), bcrypt.MinCost)
	if _, err := db.Exec(`UPDATE users SET username = 'keeper'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (username, password_hash) VALUES ('admin', ?)`, string(other)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	signIn := newSavedSignIn(path) // what the page's sign-in checks with
	if ok, err := signIn.check("the-admin-password"); err != nil || !ok {
		t.Fatalf("the first user's password: ok=%v err=%v, want it to sign in", ok, err)
	}
	if ok, err := signIn.check("the-dropped-password"); err != nil || ok {
		t.Fatalf("the second user's password: ok=%v err=%v, want it refused (the upgrade drops that user)", ok, err)
	}
}

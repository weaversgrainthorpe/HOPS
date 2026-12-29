package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
)

// Task 3.12 f5, owner 2026-12-17 ("3.2 sets the password"): `hops reset-password` on data a released older HOPS left
// (2.2.1, 3.0.1, 3.1.0, each the store's test install of that release) sets a temporary password the admin must change
// at the first sign-in, ends every sign-in, and changes nothing else, as that release's own command did (v3.1.0
// internal/auth ResetPassword): the users row, as that release's sign-in reads it, takes the password; the sessions go;
// every other table, and the schema, is as it was.

// oldDocOf is a dashboards document in the form release keeps it in.
func oldDocOf(release string) string {
	if strings.HasPrefix(release, "v2.") {
		return `{"schemaVersion":2,"dashboards":[]}`
	}
	return `{"schemaVersion":3,"layoutVersion":2,"dashboards":[]}`
}

// withoutSignIns is dumpDB without the rows of the users and sessions tables (their definitions stay in).
func withoutSignIns(dump string) string {
	var out []string
	for _, l := range strings.Split(dump, "\n") {
		if strings.HasPrefix(l, "users [") || strings.HasPrefix(l, "sessions [") {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func TestResetOnEachReleasedOlderFormSetsATemporaryPasswordAndNothingElse(t *testing.T) {
	ctx := context.Background()
	for _, rel := range releases {
		t.Run(rel.file, func(t *testing.T) {
			db := oldDB(t, rel.file,
				`INSERT INTO users (id, username, password_hash, must_change_password) VALUES (1, 'keeper', 'old-hash', 0)`,
				`INSERT INTO sessions (id, user_id, expires_at) VALUES ('signed-in', 1, '2099-01-01 00:00:00')`,
				`INSERT INTO config (id, data) VALUES (1, '`+oldDocOf(rel.file)+`')`)
			before := dumpDB(t, db)
			var createdBefore string
			if err := db.QueryRow(`SELECT coalesce(created_at, '') FROM users WHERE id = 1`).Scan(&createdBefore); err != nil {
				t.Fatal(err)
			}

			got, err := ResetAdminPassword(ctx, db)
			if err != nil {
				t.Fatalf("the reset on %s data: %v", rel.file, err)
			}
			if got.OldForm != rel.form {
				t.Errorf("OldForm = %q, want %q", got.OldForm, rel.form)
			}
			if got.Username != "keeper" {
				t.Errorf("Username = %q, want the user name the older HOPS signs in with, %q", got.Username, "keeper")
			}
			if len(got.Temp) != auth.TempPasswordLength {
				t.Fatalf("temporary password %q", got.Temp)
			}

			// The users row as that release's sign-in reads it (v2.2.1, v3.0.1, v3.1.0 internal/auth Login).
			var id, must int
			var hash string
			if err := db.QueryRow(`SELECT id, password_hash, must_change_password FROM users WHERE username = ?`, "keeper").
				Scan(&id, &hash, &must); err != nil {
				t.Fatal(err)
			}
			if bcrypt.CompareHashAndPassword([]byte(hash), []byte(got.Temp)) != nil {
				t.Error("that release's sign-in doesn't take the temporary password")
			}
			if cost, _ := bcrypt.Cost([]byte(hash)); cost != bcrypt.DefaultCost {
				t.Errorf("bcrypt cost %d, want that release's %d", cost, bcrypt.DefaultCost)
			}
			if must != 1 {
				t.Error("that release won't ask for a new password at the first sign-in")
			}
			var createdAfter string
			if err := db.QueryRow(`SELECT coalesce(created_at, '') FROM users WHERE id = 1`).Scan(&createdAfter); err != nil {
				t.Fatal(err)
			}
			if createdAfter != createdBefore {
				t.Errorf("the user's other columns changed: %q, was %q", createdAfter, createdBefore)
			}
			if n := count(t, db, `SELECT count(*) FROM sessions`); n != 0 {
				t.Errorf("%d sign-ins left", n)
			}
			if n := count(t, db, `SELECT count(*) FROM users`); n != 1 {
				t.Errorf("%d users, want the one there was", n)
			}
			if after := dumpDB(t, db); withoutSignIns(after) != withoutSignIns(before) {
				t.Errorf("something besides the password and the sign-ins changed:\nbefore:\n%s\nafter:\n%s",
					withoutSignIns(before), withoutSignIns(after))
			}
			if f, err := FindForm(ctx, db); err != nil || f != string(rel.form) {
				t.Errorf("the data is now %q (%v), want still %q", f, err, rel.form)
			}
		})
	}
}

// The copy 3.2 makes of older data before upgrading it has the password emptied (scrubOldForm): the reset gives it
// one, so the older HOPS can be put back on it (DEPLOY-DETAILS.md › Go back with HOPS's own backup).
func TestResetGivesAPasswordToTheCopyMadeBeforeTheUpgrade(t *testing.T) {
	ctx := context.Background()
	for _, rel := range releases {
		t.Run(rel.file, func(t *testing.T) {
			db := oldDB(t, rel.file,
				`INSERT INTO users (id, username, password_hash, must_change_password) VALUES (1, 'admin', '', 0)`,
				`INSERT INTO config (id, data) VALUES (1, '`+oldDocOf(rel.file)+`')`)
			got, err := ResetAdminPassword(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			var hash string
			if err := db.QueryRow(`SELECT password_hash FROM users WHERE username = 'admin'`).Scan(&hash); err != nil {
				t.Fatal(err)
			}
			if bcrypt.CompareHashAndPassword([]byte(hash), []byte(got.Temp)) != nil {
				t.Fatal("the temporary password doesn't sign in")
			}
		})
	}
}

// Old data with two users: the password goes to the first (auth.TheAdmin), the one rule for every reader of old
// data, so it is also the admin the upgrade keeps later (TestPasswordSetOnTheOldAdminLandsOnTheAdminTheUpgradeKeeps).
func TestResetOnOlderDataSetsTheFirstUsersPassword(t *testing.T) {
	db := oldDB(t, "v3.1.0",
		`INSERT INTO users (id, username, password_hash) VALUES (1, 'keeper', 'h1'), (2, 'admin', 'h2')`,
		`INSERT INTO config (id, data) VALUES (1, '`+oldDocOf("v3.1.0")+`')`)
	got, err := ResetAdminPassword(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if got.Username != "keeper" {
		t.Fatalf("Username %q, want keeper", got.Username)
	}
	var other string
	if err := db.QueryRow(`SELECT password_hash FROM users WHERE id = 2`).Scan(&other); err != nil || other != "h2" {
		t.Fatalf("the second user's password changed: %q %v", other, err)
	}
}

// Older data with no user (no release leaves that: each seeds its admin): nothing to reset, and nothing changes.
func TestResetOnOlderDataWithNoUserChangesNothing(t *testing.T) {
	db := oldDB(t, "v2.2.1", `INSERT INTO config (id, data) VALUES (1, '`+oldDocOf("v2.2.1")+`')`)
	before := dumpDB(t, db)
	if _, err := ResetAdminPassword(context.Background(), db); !errors.Is(err, auth.ErrNoUser) {
		t.Fatalf("err = %v, want ErrNoUser", err)
	}
	if dumpDB(t, db) != before {
		t.Fatal("the data changed")
	}
}

// A form no release made (a 3.2 development build's document, R22) is still refused, with nothing changed.
func TestResetRefusesAFormNoReleaseMade(t *testing.T) {
	db := oldDB(t, "v3.1.0",
		`INSERT INTO users (id, username, password_hash) VALUES (1, 'admin', 'h1')`,
		`INSERT INTO config (id, data) VALUES (1, '{"schemaVersion":3,"layoutVersion":3,"dashboards":[]}')`)
	before := dumpDB(t, db)
	_, err := ResetAdminPassword(context.Background(), db)
	var uf *UpgradeFailure
	if !errors.As(err, &uf) || uf.Kind != UpgradeFailNewer {
		t.Fatalf("err = %v, want the newer-data refusal", err)
	}
	if dumpDB(t, db) != before {
		t.Fatal("the data changed")
	}
}

package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 3.12 f5 (owner, 2026-12-17: "3.2 sets the password"): `hops reset-password` on a data folder a released older
// HOPS left (2.2.1, 3.0.1, 3.1.0) sets a temporary password, which that release's sign-in takes and asks to change; it
// ends every sign-in and changes nothing else, so that release can still use the folder. Its words say what was done,
// the user name and the password that release asks for, and which HOPS can open the folder now.

// olderReleases are the released older forms, each with a dashboards document as that release keeps it.
var olderReleases = []struct{ release, doc string }{
	{"v2.2.1", "v2_basic.json"}, {"v3.0.1", "v2_basic.v31.json"}, {"v3.1.0", "v2_basic.v31.json"},
}

// tablesBesidesSignIns is every definition in db and every table's rows but the users and sessions rows.
func tablesBesidesSignIns(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`SELECT type, name, coalesce(sql, '') FROM sqlite_master ORDER BY type, name`)
	if err != nil {
		t.Fatal(err)
	}
	var out, tables []string
	for rows.Next() {
		var kind, name, def string
		if err := rows.Scan(&kind, &name, &def); err != nil {
			t.Fatal(err)
		}
		out = append(out, kind+" "+name+": "+def)
		if kind == "table" && name != "users" && name != "sessions" {
			tables = append(tables, name)
		}
	}
	_ = rows.Close()
	for _, name := range tables {
		r, err := db.Query(`SELECT * FROM "` + name + `" ORDER BY rowid`)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := r.Columns()
		for r.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := r.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%s %v", name, vals))
		}
		_ = r.Close()
	}
	return strings.Join(out, "\n")
}

func TestResetPasswordOnEachReleasedOlderFormSignsInWithThatRelease(t *testing.T) {
	for _, r := range olderReleases {
		t.Run(r.release, func(t *testing.T) {
			dir := releasedData(t, r.release, fixtureDoc(t, r.doc))
			db, err := sqlitefile.Open(store.LiveDBPath(dir))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			old, _ := bcrypt.GenerateFromPassword([]byte("old-pass"), bcrypt.MinCost)
			if _, err := db.Exec(`INSERT INTO users (username, password_hash, must_change_password) VALUES ('admin', ?, 0)`, string(old)); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO sessions (id, user_id, expires_at) VALUES ('signed-in', 1, '2099-01-01 00:00:00')`); err != nil {
				t.Fatal(err)
			}
			before := tablesBesidesSignIns(t, db)

			var out, errb bytes.Buffer
			if code := runResetPassword(dir, nil, &out, &errb); code != 0 {
				t.Fatalf("exit %d: %s", code, errb.String())
			}
			temp := temporaryPassword(t, out.String())
			if !regexp.MustCompile(`(?m)^User name: admin$`).MatchString(out.String()) {
				t.Errorf("the user name that release asks for isn't said: %q", out.String())
			}

			// That release's sign-in (its internal/auth Login): the users row by user name.
			var hash string
			var must int
			if err := db.QueryRow(`SELECT password_hash, must_change_password FROM users WHERE username = 'admin'`).Scan(&hash, &must); err != nil {
				t.Fatal(err)
			}
			if bcrypt.CompareHashAndPassword([]byte(hash), []byte(temp)) != nil {
				t.Error("that release's sign-in doesn't take the temporary password")
			}
			if bcrypt.CompareHashAndPassword([]byte(hash), []byte("old-pass")) == nil {
				t.Error("the old password still signs in")
			}
			if must != 1 {
				t.Error("that release won't ask for a new password")
			}
			var sessions int
			if err := db.QueryRow(`SELECT count(*) FROM sessions`).Scan(&sessions); err != nil || sessions != 0 {
				t.Errorf("%d sign-ins left (%v)", sessions, err)
			}
			if after := tablesBesidesSignIns(t, db); after != before {
				t.Errorf("something besides the password and the sign-ins changed:\nbefore:\n%s\nafter:\n%s", before, after)
			}

			want := "Data folder: " + dir + " (the folder you gave with --data)\nUser name: admin\nTemporary password: " + temp + "\n\n" +
				"Sign in with this temporary password (" + olderName(r.release) + " also asks for the user name), then choose a " +
				"new password when HOPS asks.\n" +
				"Every browser has been signed out.\n" +
				"Nothing else in this data folder was changed: it is still as " + olderName(r.release) + " left it. " +
				"You can start that HOPS on it, or this HOPS, which upgrades it as it starts.\n"
			if out.String() != want {
				t.Errorf("words:\n%s\nwant:\n%s", out.String(), want)
			}
			if errb.Len() != 0 {
				t.Errorf("stderr %q", errb.String())
			}
		})
	}
}

// olderName is how the command names the HOPS that left release's data.
func olderName(release string) string {
	if strings.HasPrefix(release, "v2.") {
		return "HOPS 2"
	}
	return "HOPS 3.0.0, 3.0.1 or 3.1.0"
}

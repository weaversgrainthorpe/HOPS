package safemode

import (
	"html"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"golang.org/x/crypto/bcrypt"
)

// Task 5.A5b item 4 (pen test B4, C2): each sign-in try on the can't-start page used to copy the whole database
// (and its WAL) to the temporary folder; 20 tries at once wrote 13 MB. The page reads what the sign-in needs once,
// when it starts, and again only when the database has changed since; a try copies nothing. The temporary folder is
// made read-only after the page starts: any copy would fail, and say "couldn't read its saved sign-in".
func TestSafeModeSignInTriesCopyNothing(t *testing.T) {
	for name, makeDB := range map[string]func(*testing.T) string{"the new form": newFormDB, "an old form": oldFormDB} {
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			path := makeDB(t)
			h := Handler(&UnsafeStartError{Msg: "x", Lead: "y", DB: path}, Options{})
			if err := os.Chmod(tmp, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(tmp, 0o700) })

			var wg sync.WaitGroup
			pages := make([]string, 20)
			for i := range pages {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					pages[i] = postSignIn(h, "a-wrong-password").Body.String()
				}(i)
			}
			wg.Wait()
			for i, p := range pages {
				if !strings.Contains(p, html.EscapeString(wrongSignInText)) || strings.Contains(p, html.EscapeString(unreadableText)) {
					t.Fatalf("wrong try %d: want refused as a wrong password, got:\n%s", i, p)
				}
			}
			if c := signIn(t, h, "the-admin-password"); c == nil {
				t.Fatal("the right password didn't sign in")
			}
			entries, err := os.ReadDir(tmp)
			if err != nil || len(entries) != 0 {
				t.Fatalf("the temporary folder holds %d entries (%v), want none", len(entries), err)
			}
		})
	}
}

// The database changed while the page is up (the admin set a new password with the command line, say): the next try
// reads it again, once, and the new password works while the old one is refused.
func TestSafeModeSignInReadsAChangedDatabaseAgain(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	path := newFormDB(t)
	h := Handler(&UnsafeStartError{Msg: "x", Lead: "y", DB: path}, Options{})
	signIn(t, h, "the-admin-password")
	db, err := sqlitefile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("a-new-password"), bcrypt.MinCost)
	if _, err := db.Exec(`UPDATE admin SET password_hash = ? WHERE id = 1`, string(hash)); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if rec := postSignIn(h, "the-admin-password"); rec.Code == http.StatusSeeOther || !strings.Contains(rec.Body.String(), html.EscapeString(wrongSignInText)) {
		t.Fatalf("the old password after the change: %d\n%s", rec.Code, rec.Body.String())
	}
	signIn(t, h, "a-new-password")
}

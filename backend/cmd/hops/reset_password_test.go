package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// makeResetDB makes dir's hops.db: a fresh install in this HOPS's form with its admin (password "oldpass") when
// withUser, else an empty database (no admin to reset).
func makeResetDB(t *testing.T, dir string, withUser bool) {
	t.Helper()
	ctx := context.Background()
	db := openResetDB(t, dir, "_pragma=foreign_keys(1)")
	defer db.Close()
	if !withUser {
		if _, err := db.Exec(`VACUUM`); err != nil { // the file, with nothing in it
			t.Fatal(err)
		}
		return
	}
	if err := store.FreshInstall(ctx, db, dir, "3.2.0", 1_800_000_000_000); err != nil {
		t.Fatal(err)
	}
	h, _ := bcrypt.GenerateFromPassword([]byte("oldpass"), bcrypt.MinCost)
	if err := store.SetAdmin(ctx, db, store.Admin{Username: "admin", PasswordHash: string(h)}); err != nil {
		t.Fatal(err)
	}
}

// openResetDB opens dir's hops.db with query (a #, ? or % in the folder name stays a name).
func openResetDB(t *testing.T, dir, query string) *sql.DB {
	t.Helper()
	uri, err := sqlitefile.URI(filepath.Join(dir, "hops.db"), query)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// adminRow is dir's admin row: its password hash and whether a new password is required, and its sign-ins.
func adminRow(t *testing.T, dir string) (hash string, must bool, sessions int) {
	t.Helper()
	db := openResetDB(t, dir, "mode=ro")
	defer db.Close()
	a, err := store.ReadAdmin(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM sessions`).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	return a.PasswordHash, a.MustChangePassword, sessions
}

// temporaryPassword is the password `hops reset-password` printed.
func temporaryPassword(t *testing.T, out string) string {
	t.Helper()
	m := regexp.MustCompile(`Temporary password: (\S+)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no temporary password in %q", out)
	}
	return m[1]
}

// On data in this HOPS's form, the temporary password signs in (on the admin row HOPS signs in with), a new one is
// then required, the old password no longer works, and every browser was signed out.
func TestResetPasswordThenSignInWithTheTemporaryPassword(t *testing.T) {
	dir := t.TempDir()
	makeResetDB(t, dir, true)
	db := openResetDB(t, dir, "")
	defer db.Close()
	signIns := newSignIns(db)
	before, err := signIns.LoginReplacing("oldpass", 24, "")
	if err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := runResetPassword(dir, nil, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	temp := temporaryPassword(t, out.String())
	if _, err := signIns.ValidateSession(before.SessionID); err == nil {
		t.Fatal("a browser signed in before the reset is still signed in")
	}
	if _, err := signIns.LoginReplacing("oldpass", 24, ""); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("the old password: %v", err)
	}
	res, err := signIns.LoginReplacing(temp, 24, "")
	if err != nil {
		t.Fatalf("the temporary password doesn't sign in: %v", err)
	}
	if !res.MustChangePassword {
		t.Fatal("signing in with the temporary password doesn't ask for a new one")
	}
	if must, err := signIns.MustChangePassword(store.AdminID); err != nil || !must {
		t.Fatalf("must change: %v %v", must, err)
	}
}

// Data in a form no release made (a 3.2 development build's document, R22) is refused, and nothing in the database
// changes. (Data a released older HOPS left is reset in its own form: reset_password_older_test.go.)
func TestResetPasswordOnAFormNoReleaseMadeRefusesAndChangesNothing(t *testing.T) {
	dbPath := olderData(t, `{"schemaVersion":3,"layoutVersion":3,"dashboards":[]}`)
	dir := filepath.Dir(dbPath)
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := runResetPassword(dir, nil, &out, &errb); code != 1 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.Contains(errb.String(), "Nothing was changed.") {
		t.Fatalf("stderr %q", errb.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout %q", out.String())
	}
	after, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("the data changed")
	}
}

// Task 9.18 (A18-6): each failure is said as the command says its others ("Couldn't …"), with why in plain words and what to do
// for somebody who is locked out: never Settings, which they can't open, and never SQLite's words for a cause HOPS knows.
func TestResetPasswordSaysWhatToDoWhenItCouldnt(t *testing.T) {
	refused := func(t *testing.T, dir, want string) {
		t.Helper()
		var out, errb bytes.Buffer
		if code := runResetPassword(dir, nil, &out, &errb); code != 1 || out.Len() != 0 || errb.String() != want {
			t.Errorf("exit %d, %q\n got %s\nwant %s", code, out.String(), errb.String(), want)
		}
	}
	t.Run("HOPS is writing in it all the time", func(t *testing.T) {
		dir := t.TempDir()
		makeResetDB(t, dir, true)
		db := openResetDB(t, dir, "")
		defer db.Close()
		db.SetMaxOpenConns(1)
		if _, err := db.Exec("BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		refused(t, dir, "Couldn't reset the password in "+filepath.Join(dir, "hops.db")+": HOPS's database was busy. Nothing was changed.\n"+
			"Type the same line again. If it says that again, r"+strings.TrimPrefix(restartHOPS, "R")+", then type the line once more.\n")
	})
	t.Run("its database is damaged", func(t *testing.T) {
		dir := t.TempDir()
		makeResetDB(t, dir, true)
		overwriteTable(t, filepath.Join(dir, "hops.db"), "admin")
		refused(t, dir, "Couldn't reset the password in "+filepath.Join(dir, "hops.db")+": HOPS's database is damaged. Nothing was changed.\n"+
			store.DamagedToDoThisHOPS+".\n")
	})
	t.Run("a HOPS that this one doesn't know used it", func(t *testing.T) {
		dbPath := olderData(t, `{"schemaVersion":3,"layoutVersion":3,"dashboards":[]}`)
		refused(t, filepath.Dir(dbPath), "Couldn't reset the password in "+dbPath+". Nothing was changed.\n"+
			"This data was last used by a HOPS this one doesn't know (perhaps a newer one), so HOPS didn't change it. "+
			"Start the HOPS that last used this data again.\n")
	})
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"a full disk": {fmt.Errorf("commit: %w", syscall.ENOSPC), "the disk is full. Nothing was changed.\n" +
			"Check the disk HOPS keeps its data on has room, then type the same line again.\n"},
		// With no log to look in, a cause that HOPS has no plain words for is said as it came, without the store's advice.
		"anything else": {&store.Failure{What: "couldn't write. Restart HOPS from Settings › Global settings", Err: errors.New("disk I/O error")},
			"disk I/O error. Nothing was changed.\nCheck that HOPS is allowed to use its data folder and that the disk it is on is working, then type the same line again.\n"},
	} {
		var errb bytes.Buffer
		sayCouldnt(&errb, "open", "/srv/hops.db", c.err)
		if want := "Couldn't open /srv/hops.db: " + c.want; errb.String() != want {
			t.Errorf("%s:\n got %s\nwant %s", name, errb.String(), want)
		}
	}
}

func TestResetPasswordNoDatabaseCreatesNothing(t *testing.T) {
	dir := t.TempDir()
	var out, errb bytes.Buffer
	if code := runResetPassword(dir, nil, &out, &errb); code == 0 {
		t.Fatal("expected a non-zero exit")
	}
	if !strings.Contains(errb.String(), dir) || !strings.Contains(errb.String(), "--data") {
		t.Errorf("message should name the folder and suggest --data: %q", errb.String())
	}
	if out.Len() != 0 {
		t.Errorf("unexpected stdout %q", out.String())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("folder was modified: %v", entries)
	}
}

func TestResetPasswordNoUser(t *testing.T) {
	dir := t.TempDir()
	makeResetDB(t, dir, false)
	var out, errb bytes.Buffer
	if code := runResetPassword(dir, nil, &out, &errb); code == 0 || errb.String() != noAdminWords(dir) ||
		!strings.Contains(errb.String(), "The data in "+dir+" has no admin password to reset (HOPS hasn't been started on it, "+
			"or its admin was removed), so nothing was changed. Start HOPS on that data folder:") {
		t.Fatalf("code/err: %q", errb.String())
	}
}

func TestResetPasswordFlagBeforeAndAfter(t *testing.T) {
	for name, tc := range map[string]struct {
		dataBefore string
		args       func(dir string) []string
	}{
		"before": {"DIR", func(string) []string { return nil }},
		"after":  {"", func(dir string) []string { return []string{"--data", dir} }},
		"after=": {"", func(dir string) []string { return []string{"--data=" + dir} }},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			makeResetDB(t, dir, true)
			before := ""
			if tc.dataBefore != "" {
				before = dir
			}
			var out, errb bytes.Buffer
			if code := runResetPassword(before, tc.args(dir), &out, &errb); code != 0 {
				t.Fatalf("exit %d: %s", code, errb.String())
			}
			if strings.Contains(strings.ToLower(out.String()), "user") || !strings.Contains(out.String(), "Temporary password: ") ||
				!strings.Contains(out.String(), "Sign in with this password, then choose a new one.") {
				t.Errorf("output: %q", out.String())
			}
			if _, must, _ := adminRow(t, dir); !must {
				t.Error("a new password isn't required")
			}
		})
	}
}

// A #, ? or % in the folder name must not cut the path short: the reset
// changes this folder's database and creates no file anywhere else.
func TestResetPasswordOddFolderName(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "data #1 50%")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	makeResetDB(t, dir, true)
	var out, errb bytes.Buffer
	if code := runResetPassword("", []string{"--data", dir}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	entries, _ := os.ReadDir(parent)
	if len(entries) != 1 || entries[0].Name() != "data #1 50%" {
		t.Errorf("files next to the data folder: %v (want only the folder)", entries)
	}
	if _, must, _ := adminRow(t, dir); !must {
		t.Error("a new password isn't required")
	}
}

func TestResetPasswordRejectsExtraArgs(t *testing.T) {
	var out, errb bytes.Buffer
	if code := runResetPassword("", []string{"bogus"}, &out, &errb); code != 2 {
		t.Errorf("code = %d", code)
	}
}

// A folder with no HOPS database in it: the answer has the whole line to type for another folder, the one that every other
// message here has (Task 8.35), and not half of it.
func TestResetPassword_AFolderWithNoDatabase(t *testing.T) {
	l := selfinstall.Layout{On: selfinstall.Linux}
	acct := accountOps{on: l.On, euid: func() int { return 0 }, sudo: func() bool { return true }}
	dir := t.TempDir()
	var out, errb bytes.Buffer
	code := resetPassword("", []string{"--data", dir}, &out, &errb, hopsfind.Search{Exe: l.Program()}, acct)
	want := "Found no HOPS database (hops.db) in " + dir + ", so nothing was changed.\n" +
		"If your data is in another folder, type this with that folder in place of <folder>, and keep the quotes:\n" +
		"  sudo /opt/hops/hops reset-password --data '<folder>'\n"
	if code != 1 || out.Len() != 0 || errb.String() != want {
		t.Errorf("exit %d, %q\n got %q\nwant %q", code, out.String(), errb.String(), want)
	}
}

// After a mistake in the line (a folder with a space that wasn't in quotes, an option there isn't), and with --help, it gives
// the 2 lines that work as typed: only the one with a folder when one was given, as the other could find another HOPS. They are DEPLOY-DETAILS.md's, Forgotten password, and `hops` alone is a command nowhere.
func TestResetPassword_SaysTheLinesAfterAMistake(t *testing.T) {
	theGuideHas(t, "DEPLOY-DETAILS.md", "## Forgotten password", "sudo /opt/hops/hops reset-password", `& 'C:\Program Files\HOPS\hops.exe' reset-password`,
		`sudo "/Library/Application Support/HOPS/hops" reset-password`, " --data '<data_folder>'")
	for on, line := range map[selfinstall.System]string{
		selfinstall.Linux:   "sudo /opt/hops/hops reset-password",
		selfinstall.Windows: `& 'C:\Program Files\HOPS\hops.exe' reset-password`,
		selfinstall.Mac:     "sudo '/Library/Application Support/HOPS/hops' reset-password",
	} {
		acct := accountOps{on: on, euid: func() int { return 0 }, sudo: func() bool { return true }}
		search := hopsfind.Search{Exe: selfinstall.Layout{On: on}.Program()}
		withFolder := "To choose the data folder yourself, type this with that folder in place of <folder>, and keep the quotes:\n  " + line + " --data '<folder>'\n"
		lines := "To get a temporary password, type:\n  " + line + "\n" + withFolder
		for _, c := range []struct {
			args []string
			code int
			want string
		}{
			{[]string{"--data", "/Users/sam/my", "hops"}, 2, "\"hops\" isn't an option. Nothing was changed.\n" + withFolder},
			{[]string{"--folder", "/srv"}, 2, "flag provided but not defined: -folder. Nothing was changed.\n" + lines},
			{[]string{"--help"}, 0, lines},
		} {
			var out, errOut bytes.Buffer
			if code := resetPassword("", c.args, &out, &errOut, search, acct); code != c.code || out.Len() != 0 || errOut.String() != c.want {
				t.Errorf("%v, %q: exit %d\n got %s\nwant %s", on, c.args, code, errOut.String(), c.want)
			}
		}
	}
}

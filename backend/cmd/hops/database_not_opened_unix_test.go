//go:build !windows

package main

import (
	"context"
	"database/sql"
	"errors"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 8.26: a hops.db that HOPS can't open ends the start on the "can't start" page, which stays up, as every other start
// that HOPS refuses. It used to end the program, which the service manager started again every few seconds, with nothing on
// screen and no word of what to do.

// installed320 is a data folder as HOPS 3.2.0 leaves it, with port saved in its settings.
func installed320(t *testing.T, port int) string {
	t.Helper()
	dir := t.TempDir()
	st, err := startIn(context.Background(), dir, "3.2.0", startNow, noFetch)
	if err != nil || st.Unsafe != nil {
		t.Fatal(err, st.Unsafe)
	}
	if err := store.SetSetting(context.Background(), st.Store, settings.KeyServerPort, strconv.Itoa(port)); err != nil {
		t.Fatal(err)
	}
	if err := st.Store.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// everything is every file and folder below dir with its bytes and rights, read with the rights given back for the moment.
func everything(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	var look func(path string)
	look = func(path string) {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		mode := info.Mode().Perm()
		if err := os.Chmod(path, 0o700); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(path, mode) }()
		out[path] = mode.String()
		if !info.IsDir() {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			out[path] += string(b)
			return
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			look(filepath.Join(path, e.Name()))
		}
	}
	look(dir)
	return out
}

// refusedStartServed runs the whole start (startData) on dir until HOPS answers at port, gives it to look, and stops HOPS. It
// returns what HOPS wrote to its log. The start has to go on until then, and to end with nothing to run on.
func refusedStartServed(t *testing.T, dir string, port int, look func(address string)) string {
	t.Helper()
	log, err := os.Create(filepath.Join(t.TempDir(), "hops.log"))
	if err != nil {
		t.Fatal(err)
	}
	wasErr, wasLog := os.Stderr, slog.Default()
	os.Stderr = log
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	defer func() {
		os.Stderr = wasErr
		slog.SetDefault(wasLog)
		_ = log.Close()
	}()

	link := asService(t)
	ended := make(chan bool, 1)
	go func() {
		db, _, _, ok := startData(&config.Config{DataDir: dir, BindHost: "127.0.0.1"})
		ended <- !ok && db == nil
	}()
	select {
	case <-link.listens:
	case <-ended:
		t.Fatal("the start ended by itself")
	case <-time.After(20 * time.Second):
		t.Fatal("HOPS never answered")
	}
	look("http://127.0.0.1:" + strconv.Itoa(port))
	select {
	case <-ended:
		t.Fatal("HOPS didn't stay up")
	default:
	}
	link.askToStop()
	select {
	case refused := <-ended:
		if !refused {
			t.Fatal("the start went on with a database it can't open")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("HOPS didn't stop")
	}
	b, err := os.ReadFile(log.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// refusalLine is the one line of the log that says why the start was refused.
func refusalLine(t *testing.T, log string) string {
	t.Helper()
	lines := regexp.MustCompile(`(?m)^.*msg="refusing to start".*$`).FindAllString(log, -1)
	if len(lines) != 1 {
		t.Fatalf("%d lines say that HOPS refuses to start, want 1:\n%s", len(lines), log)
	}
	return lines[0]
}

const (
	saysDamaged    = "HOPS can't start: its database is damaged"
	saysNotAllowed = "HOPS can't start: it isn't allowed to open its database"
	saysCouldnt    = "HOPS can't start: it couldn't open its database"
	logSaysWhy     = "If you run this HOPS, its log says why."
)

func TestADatabaseHOPSCantOpen(t *testing.T) {
	const letters = "jhgfdsaq"
	write := func(t *testing.T, path, what string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(what), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rights := func(t *testing.T, path string, mode fs.FileMode) {
		t.Helper()
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o700) }) // so that the test's folder can be removed
	}
	account := func(dir string) string {
		return "Check that the account HOPS runs as is allowed to read and change the folder " + dir + " and every file in it, then start HOPS again."
	}
	disk := func(string) string {
		return "Start HOPS again to try once more. If it happens again, check that HOPS is allowed to use its data folder and that the disk it is on is working."
	}
	for _, c := range []struct {
		name string
		old  bool // the data of 3.1.0, not of 3.2.0
		harm func(t *testing.T, dir, db string)
		says string
		todo func(dir string) string // nil: put a backup back
		// signIn: the password can still be read, so the admin can be told on the page.
		signIn bool
		// byRights: the case is made with a file's or a folder's rights, which don't hold root back.
		byRights bool
		// technical is what the log has of the error itself.
		technical string
	}{
		{name: "a few letters in its place", harm: func(t *testing.T, _, db string) { write(t, db, letters) }, says: saysDamaged, technical: "file is not a database"},
		{name: "many letters in its place", harm: func(t *testing.T, _, db string) { write(t, db, strings.Repeat(letters, 12800)) }, says: saysDamaged, technical: "file is not a database"},
		{name: "cut short", harm: func(t *testing.T, _, db string) {
			if err := os.Truncate(db, 5000); err != nil {
				t.Fatal(err)
			}
		}, says: saysDamaged, technical: "malformed"},
		{name: "3.1.0's, cut short", old: true, harm: func(t *testing.T, _, db string) {
			if err := os.Truncate(db, 5000); err != nil {
				t.Fatal(err)
			}
		}, says: saysDamaged, technical: "malformed"},
		{name: "a file HOPS may not read", harm: func(t *testing.T, _, db string) { rights(t, db, 0) }, says: saysNotAllowed, todo: account, byRights: true, technical: "unable to open database file"},
		{name: "a folder HOPS may not write in", harm: func(t *testing.T, dir, _ string) { rights(t, dir, 0o500) }, says: saysNotAllowed, todo: account, signIn: true, byRights: true, technical: "readonly database"},
		{name: "none yet, in a folder HOPS may not write in", harm: func(t *testing.T, dir, db string) {
			if err := os.Remove(db); err != nil {
				t.Fatal(err)
			}
			rights(t, dir, 0o500)
		}, says: saysCouldnt, todo: disk, byRights: true, technical: "unable to open database file"},
		{name: "a folder in its place", harm: func(t *testing.T, _, db string) {
			if err := os.Remove(db); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(db, 0o700); err != nil {
				t.Fatal(err)
			}
		}, says: saysCouldnt, todo: disk, technical: "unable to open database file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.byRights && os.Geteuid() == 0 {
				t.Log("running as root: rights can't be tested")
				return
			}
			port := freePort(t)
			dir := ""
			if c.old {
				dir = filepath.Dir(olderData(t, ""))
			} else {
				dir = installed320(t, port)
			}
			if err := safemode.RememberAddr(dir, port, settings.ListenLocal); err != nil {
				t.Fatal(err)
			}
			db := store.LiveDBPath(dir)
			if c.todo == nil { // the steps to put a backup back are for a folder that has one (Task 8.74)
				putBackupsFolder(t, dir, "hops-backup-2026-12-20_09-00-00Z_startup.db.gz")
			}
			c.harm(t, dir, db)
			before := everything(t, dir)
			log := refusedStartServed(t, dir, port, func(address string) {
				for _, path := range []string{"/", "/home", "/settings/backups"} {
					page, err := answer(address + path)
					page = html.UnescapeString(page)
					if err != nil || !strings.Contains(page, "HOPS isn't available right now.") {
						t.Fatalf("%s: %v %s", path, err, page)
					}
					// A visitor is told nothing of why (R2), and nobody is asked for a password that can't be checked.
					for _, never := range []string{"damaged", "allowed", "couldn't open", dir} {
						if strings.Contains(page, never) {
							t.Errorf("%s tells a visitor %q", path, never)
						}
					}
					if strings.Contains(page, `type="password"`) != c.signIn || strings.Contains(page, logSaysWhy) == c.signIn {
						t.Errorf("%s: sign-in possible %v, and the page is\n%s", path, c.signIn, page)
					}
				}
				// What the install command asks: an answer that it takes for "can't start" (selfinstall waitFor), so an upgrade
				// puts the old HOPS back.
				if health, err := answer(address + "/api/health"); err != nil || strings.TrimSpace(health) != `{"status":"unavailable"}` {
					t.Errorf("/api/health: %v %s", err, health)
				}
				if c.signIn {
					page := signedInPage(t, address)
					for _, want := range []string{c.says, "Nothing was deleted.", db, c.todo(dir)} {
						if !strings.Contains(page, want) {
							t.Errorf("the admin isn't told %q:\n%s", want, page)
						}
					}
					if strings.Contains(page, c.technical) {
						t.Errorf("the page has technical words:\n%s", page)
					}
				}
			})
			after := everything(t, dir)
			if len(after) != len(before) {
				t.Errorf("the data folder had %d things and has %d", len(before), len(after))
			}
			for path, was := range before {
				if after[path] != was {
					t.Errorf("%s was changed", path)
				}
			}

			line := refusalLine(t, log)
			for _, want := range []string{c.says, "Nothing was deleted", db, c.technical} {
				if !strings.Contains(line, want) {
					t.Errorf("the log line lacks %q:\n%s", want, line)
				}
			}
			for _, other := range []string{saysDamaged, saysNotAllowed, saysCouldnt} {
				if other != c.says && strings.Contains(log, other) {
					t.Errorf("the log says %q too:\n%s", other, log)
				}
			}
			if c.todo != nil {
				if !strings.Contains(line, c.todo(dir)) {
					t.Errorf("the log line lacks %q:\n%s", c.todo(dir), line)
				}
				if strings.Contains(log, unpackBackupCommand) {
					t.Errorf("the log says to put a backup back:\n%s", log)
				}
				return
			}
			// Damaged: the steps are HOPS's own for putting a backup back, each on a line of its own just below, as they are
			// typed (a log line puts a \ before each " in it).
			if !strings.Contains(line, "Put a backup back to see your dashboards again: the steps are on the lines below.") {
				t.Errorf("the log line doesn't say what to do:\n%s", line)
			}
			program, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			steps := settingsSteps(runtime.GOOS, dir, program)
			if _, below, _ := strings.Cut(log, line+"\n"); !strings.HasPrefix(below, strings.Join(steps, "\n")+"\n") {
				t.Errorf("the steps aren't below the line:\n%s", log)
			}
		})
	}
}

// Task 8.74: the steps to put a backup back unpack a file ending in .db.gz, which no HOPS before 3.2.0 made. When the backups
// folder has none, the page doesn't ask for one: it says what is there, and what can be done with that. A folder HOPS can't look
// in is never taken for one with no backups: the steps stay, and HOPS's log has why.
func TestADamagedDatabasesStepsFitTheBackupsThereAre(t *testing.T) {
	const (
		compressed = "hops-backup-2026-12-20_09-00-00Z_startup.db.gz"
		plain      = "hops-backup-2026-10-01_09-00-00_startup.db"
	)
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	byHand := func(dir string) []string { return settingsUnreadableAtStart(dir, program).Steps }
	older := func(dir string) []string {
		return []string{"1. " + stopHOPS + ". The backups in " + filepath.Join(dir, "backups") + " are all from an older HOPS. Start the HOPS you had " +
			"before again, and restore a recent backup in it (in HOPS 2, click Backups in its Admin Panel to do that). If that HOPS doesn't start or " +
			"can't restore one, put a backup back by hand. The steps are in its guide: for HOPS 3, under Database problems " +
			"(\"https://github.com/weaversgrainthorpe/HOPS/blob/v3.1.0/DEPLOY.md#database-problems\"); for HOPS 2, under Database issues " +
			"(\"https://github.com/weaversgrainthorpe/HOPS/blob/v2.2.1/DEPLOY.md#database-issues\"). Then upgrade again."}
	}
	none := func(dir string) []string {
		return []string{"1. " + stopHOPS + ". There is no backup in " + filepath.Join(dir, "backups") + " to put your dashboards back with. You can start " +
			"a new HOPS: take the first 3 steps under Put a backup back by hand, in Installation & Deployment: the details, at " +
			"\"https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md#put-a-backup-back-by-hand\". They keep the damaged database. If you " +
			"have a backup somewhere else, such as one you downloaded, add it to the new HOPS and restore it there."}
	}
	inDocker := inContainer
	t.Cleanup(func() { inContainer = inDocker })
	for _, c := range []struct {
		name     string
		backups  func(t *testing.T, dir string)
		want     func(dir string) []string
		couldnt  bool // HOPS couldn't look, and its log says so
		byRights bool
	}{
		{name: "one of 3.2.0's", backups: func(t *testing.T, dir string) { putBackupsFolder(t, dir, compressed) }, want: byHand},
		{name: "one of 3.2.0's among older ones", backups: func(t *testing.T, dir string) { putBackupsFolder(t, dir, plain, compressed) }, want: byHand},
		{name: "only an older HOPS's", backups: func(t *testing.T, dir string) { putBackupsFolder(t, dir, plain, plain+".images.json", ".notices.json") }, want: older},
		{name: "none", backups: func(t *testing.T, dir string) { putBackupsFolder(t, dir) }, want: none},
		{name: "only files that aren't backups", backups: func(t *testing.T, dir string) {
			putBackupsFolder(t, dir, "readme.txt", "."+compressed+".tmp")
			if err := os.Mkdir(filepath.Join(dir, "backups", compressed), 0o700); err != nil {
				t.Fatal(err)
			}
		}, want: none},
		{name: "no backups folder", backups: func(*testing.T, string) {}, want: none},
		{name: "a backups folder HOPS may not look in", backups: func(t *testing.T, dir string) {
			putBackupsFolder(t, dir, plain)
			if err := os.Chmod(filepath.Join(dir, "backups"), 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "backups"), 0o700) })
		}, want: byHand, couldnt: true, byRights: true},
	} {
		for _, docker := range []bool{false, true} {
			t.Run(c.name+", in Docker "+strconv.FormatBool(docker), func(t *testing.T) {
				if c.byRights && os.Geteuid() == 0 {
					t.Log("running as root: rights can't be tested")
					return
				}
				inContainer = func() bool { return docker }
				dir := filepath.Dir(olderData(t, ""))
				c.backups(t, dir)
				if err := os.Truncate(store.LiveDBPath(dir), 5000); err != nil {
					t.Fatal(err)
				}
				_, err := startIn(context.Background(), dir, "3.2.0", startNow, noFetch)
				if err == nil {
					t.Fatal("the database was opened")
				}
				logs := captureStartLogs(t)
				u := databaseNotOpened(dir, err)
				want := c.want(dir)
				if !slices.Equal(u.Steps, want) {
					t.Errorf("the steps:\n got %q\nwant %q", u.Steps, want)
				}
				if u.Lead != saysDamaged+"." {
					t.Errorf("the lead: %q", u.Lead)
				}
				// HOPS's log is all the admin has when nobody can sign in: what to do is on its line, or on the lines below it.
				if first := strings.TrimPrefix(want[0], "1. "); len(want) == 1 && !strings.HasSuffix(u.Msg, " "+first) {
					t.Errorf("the log line lacks %q:\n%s", first, u.Msg)
				}
				if said := strings.Contains(logs.String(), "couldn't look in the backups folder"); said != c.couldnt {
					t.Errorf("the log says that HOPS couldn't look: %v, want %v:\n%s", said, c.couldnt, logs.String())
				}
			})
		}
	}
	// What the page counts on: the guide's first 3 steps end with a new HOPS that runs.
	guide, err := os.ReadFile(filepath.Join("..", "..", "..", "DEPLOY-DETAILS.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, steps, _ := strings.Cut(string(guide), "\n### Put a backup back by hand\n")
	if steps, _, _ = strings.Cut(steps, "\n4. "); !strings.Contains(steps, "\n3. **Start HOPS,**") {
		t.Errorf("the third step of the guide isn't the one that starts HOPS:\n%s", steps)
	}
}

// A folder HOPS may not even look in: the port it last used can't be read there either, so the page itself is on HOPS's usual
// port, and only what is said is checked here.
func TestADataFolderHOPSMayNotOpen(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Log("running as root: rights can't be tested")
		return
	}
	dir := installed320(t, freePort(t))
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	_, err := startIn(context.Background(), dir, "3.2.0", startNow, noFetch)
	if err == nil {
		t.Fatal("the database was opened")
	}
	if u := databaseNotOpened(dir, err); !strings.HasPrefix(u.Msg, saysNotAllowed+".") {
		t.Errorf("%s", u.Msg)
	}
}

// A database another program has locked is neither damaged nor one that HOPS isn't allowed to open.
func TestALockedDatabaseIsNeverCalledDamaged(t *testing.T) {
	dir := installed320(t, freePort(t))
	db, err := sql.Open("sqlite", store.LiveDBPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=DELETE; BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	_, err = startIn(context.Background(), dir, "3.2.0", startNow, noFetch)
	if err == nil {
		t.Fatal("the database was opened")
	}
	if u := databaseNotOpened(dir, err); !strings.HasPrefix(u.Msg, saysCouldnt+".") {
		t.Errorf("%s", u.Msg)
	}
}

// Task 9.59: the log's sentence has the folder whole, as the steps below it do, however it was typed after --data.
func TestTheSentenceAboveTheStepsHasTheWholeFolder(t *testing.T) {
	aContainer(t, false)
	top := t.TempDir()
	t.Chdir(top)
	if err := os.Mkdir("my data", 0o700); err != nil {
		t.Fatal(err)
	}
	u := databaseNotOpened("my data", errors.New("file is not a database"))
	if want := "HOPS keeps its database in " + filepath.Join(top, "my data", "hops.db") + "."; !strings.Contains(u.Msg, want) {
		t.Errorf("got %s\nwant %s", u.Msg, want)
	}
}

// signedInPage is the page as the admin sees it, signed in with a new install's password.
func signedInPage(t *testing.T, address string) string {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Jar: jar, Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	res, err := c.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	at, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	cookies := jar.Cookies(at)
	i := slices.IndexFunc(cookies, func(c *http.Cookie) bool { return c.Name == "hops_csrf" })
	if i < 0 {
		t.Fatal("the page gave no form token")
	}
	res, err = c.PostForm(address+"/safe-mode/sign-in", url.Values{"password": {"admin"}, "csrf": {cookies[i].Value}})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return html.UnescapeString(string(b))
}

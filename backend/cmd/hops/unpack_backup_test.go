package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 187: `hops unpack-backup` puts a compressed backup's database beside it,
// never over a file, and says when the file is damaged.
func TestUnpackBackupCommand(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	makeResetDB(t, dir, true)
	db := openResetDB(t, dir, "")
	defer db.Close()
	s := store.NewBackupService(db, dir, store.NewPictures(filepath.Join(dir, "pictures")), nil)
	m, err := s.Make(ctx, store.BackupByYou, "")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(s.Dir(), m.Backup.FileName)
	if !strings.HasSuffix(p, ".db.gz") {
		t.Fatalf("test set-up: %s isn't a compressed backup", p)
	}
	var out, errOut bytes.Buffer
	if code := runUnpackBackup("", []string{p}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	// Task 199 (B2): written under a name the backups list ignores, so it is
	// never shown as a second backup dated today (R3).
	plain := filepath.Join(filepath.Dir(p), "unpacked-"+strings.TrimSuffix(filepath.Base(p), ".gz"))
	if err := store.CheckBackupFile(ctx, plain); err != nil {
		t.Fatalf("the unpacked file isn't a HOPS database: %v", err)
	}
	if _, err := os.Lstat(strings.TrimSuffix(p, ".gz")); !os.IsNotExist(err) {
		t.Fatalf("it wrote a file the backups list shows: %v", err)
	}
	if list, err := s.List(ctx); err != nil || len(list.Backups) != 1 || len(list.FilesWithNoRow) != 0 {
		t.Fatalf("the backups list after unpacking: %+v (%v), want the one backup", list, err)
	}
	if !strings.Contains(out.String(), "reset-password") || !strings.Contains(out.String(), plain) {
		t.Errorf("it doesn't say where it is and to run reset-password: %s", out.String())
	}
	// Never over an existing file: refused in plain words, nothing changed.
	before, _ := os.ReadFile(plain)
	errOut.Reset()
	if code := runUnpackBackup("", []string{p}, &out, &errOut); code == 0 {
		t.Fatal("it unpacked over the file already there")
	}
	if want := "Couldn't unpack " + p + ": " + plain + " is already there, so nothing was changed. Use that file as it is, or delete it and type the same line again.\n"; errOut.String() != want {
		t.Errorf("the refusal:\n got %s\nwant %s", errOut.String(), want)
	}
	if after, _ := os.ReadFile(plain); string(after) != string(before) {
		t.Fatal("the file already there was changed")
	}
	// A damaged one is said, and leaves nothing.
	bad := filepath.Join(dir, "hops-backup-2026-01-01_00-00-00Z_startup.db.gz")
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(bytes.Repeat([]byte("x"), 4096))
	zw.Close()
	if err := os.WriteFile(bad, buf.Bytes()[:buf.Len()/2], 0o600); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if code := runUnpackBackup("", []string{bad}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "damaged") {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	left, _ := filepath.Glob(filepath.Join(dir, "hops-backup-2026-01-01*"))
	if len(left) != 1 {
		t.Fatalf("left behind: %v", left)
	}
}

// Task 9.18 (A18-6): what couldn't be unpacked is said in plain words, with what to do.
func TestUnpackBackup_SaysWhatToDoWhenItCouldnt(t *testing.T) {
	dir := t.TempDir()
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	zw.Write([]byte("no database at all"))
	zw.Close()
	other := filepath.Join(dir, "hops-backup-of-something-else.db.gz")
	if err := os.WriteFile(other, packed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	missing, notPacked := filepath.Join(dir, "mistyped.db.gz"), filepath.Join(dir, "hops.db")
	_, gone := os.Stat(missing)
	acct := accountOps{on: selfinstall.Linux, euid: func() int { return 1000 }}
	for file, want := range map[string]string{
		other: ": this file is not a HOPS backup, or it is damaged. Nothing was changed; try another backup.\n",
		missing: ": " + hopsfind.ErrReason(gone) + ". Nothing was changed. Type this with that file, its folder included, in place of <backup_file>, " +
			"and keep the quotes (its name ends in .db.gz):\n  /srv/hops unpack-backup '<backup_file>'\n",
		notPacked: ": this isn't a compressed backup (its name doesn't end in .db.gz); a .db backup can be copied as it is. Nothing was changed.\n",
	} {
		var out, errOut bytes.Buffer
		if code := unpackBackup("", []string{file}, &out, &errOut, "/srv/hops", acct); code != 1 || out.Len() != 0 || errOut.String() != "Couldn't unpack "+file+want {
			t.Errorf("exit %d\n got %s\nwant Couldn't unpack %s%s", code, errOut.String(), file, want)
		}
	}
}

// The line for the password is one that works where it is typed: `hops` isn't a command after an install, so it has the whole
// path of the program, for the same person in the same window. The lines are DEPLOY-DETAILS.md's, Forgotten password; HOPS writes a
// Mac's with the other quotes.
func TestUnpackBackup_SaysTheLineForThePassword(t *testing.T) {
	aContainer(t, false)
	yes, no := func() bool { return true }, func() bool { return false }
	root, sam, none := func() int { return 0 }, func() int { return 1000 }, func() int { return -1 }
	for what, c := range map[string]struct {
		acct  accountOps
		line  string
		guide string
	}{
		"Linux":                    {accountOps{on: selfinstall.Linux, euid: root, sudo: yes}, "sudo /opt/hops/hops reset-password --data /var/lib/hops", "sudo /opt/hops/hops reset-password"},
		"a container without sudo": {accountOps{on: selfinstall.Linux, euid: root, sudo: no}, "/opt/hops/hops reset-password --data /var/lib/hops", ""},
		"Linux, without sudo":      {accountOps{on: selfinstall.Linux, euid: sam, sudo: yes}, "/opt/hops/hops reset-password --data /var/lib/hops", ""},
		"Windows":                  {accountOps{on: selfinstall.Windows, euid: none}, `& 'C:\Program Files\HOPS\hops.exe' reset-password --data C:\ProgramData\HOPS`, `& 'C:\Program Files\HOPS\hops.exe' reset-password`},
		"a Mac": {accountOps{on: selfinstall.Mac, euid: root, sudo: yes}, "sudo '/Library/Application Support/HOPS/hops' reset-password --data '/Library/Application Support/HOPS/data'",
			`sudo "/Library/Application Support/HOPS/hops" reset-password`},
	} {
		p := filepath.Join(t.TempDir(), "hops-backup-2026-01-01_00-00-00Z_startup.db.gz")
		db := t.TempDir()
		makeResetDB(t, db, true)
		raw, err := os.ReadFile(filepath.Join(db, "hops.db"))
		if err != nil {
			t.Fatal(err)
		}
		var packed bytes.Buffer
		zw := gzip.NewWriter(&packed)
		zw.Write(raw)
		zw.Close()
		if err := os.WriteFile(p, packed.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		var out, errOut bytes.Buffer
		if code := unpackBackup("", []string{p}, &out, &errOut, selfinstall.Layout{On: c.acct.on}.Program(), c.acct); code != 0 {
			t.Fatalf("%s: exit %d: %s", what, code, errOut.String())
		}
		want := "Unpacked it to " + filepath.Join(filepath.Dir(p), "unpacked-hops-backup-2026-01-01_00-00-00Z_startup.db") + ".\n" +
			"To use it, stop HOPS. In its data folder, move hops.db somewhere else, with hops.db-wal and hops.db-shm if they are there. Then move the unpacked file into that folder and rename it hops.db. " +
			"It holds no admin password. Once it is there, type this line to get a temporary one:\n  " + c.line + "\n"
		if out.String() != want {
			t.Errorf("%s:\n got %s\nwant %s", what, out.String(), want)
		}
		if c.guide != "" {
			theGuideHas(t, "DEPLOY-DETAILS.md", "## Forgotten password", c.guide)
		}
	}
}

// Task 9.59 (1): the line names the data folder that the password is for, so that it never goes to another HOPS on the computer:
// the one whose backup it is. Where that can't be told, the reader puts the folder in.
func TestUnpackBackup_ThePasswordIsForTheRightHOPS(t *testing.T) {
	const own = "/home/sam/hops/hops-linux-amd64"
	aContainer(t, false)
	acct := accountOps{on: selfinstall.Linux, euid: func() int { return 1000 }}
	data := filepath.Join(t.TempDir(), "my data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	makeResetDB(t, data, true)
	raw, err := os.ReadFile(filepath.Join(data, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	const name = "hops-backup-2026-01-01_00-00-00Z_startup.db.gz"
	const (
		known = "type this line to get a temporary one:\n  "
		putIn = "type this line to get a temporary one. Put HOPS's data folder where it says <folder>, and keep the quotes:\n  "
	)
	elsewhere := t.TempDir()
	// A HOPS that somebody starts themselves, with data of its own beside it, and the same by a second name.
	newer := filepath.Join(t.TempDir(), "hops-linux-amd64")
	if err := os.Mkdir(filepath.Join(filepath.Dir(newer), "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	makeResetDB(t, filepath.Join(filepath.Dir(newer), "data"), true)
	same := filepath.Join(t.TempDir(), "hops-linux-amd64")
	if err := os.Symlink(data, filepath.Join(filepath.Dir(same), "data")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{newer, same} {
		if err := os.WriteFile(p, nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for what, c := range map[string]struct{ folder, program, want string }{
		"in its own data folder":                    {filepath.Join(data, "backups"), own, known + own + " reset-password --data '" + data + "'\n"},
		"in some other folder":                      {elsewhere, own, putIn + own + " reset-password --data '<folder>'\n"},
		"a folder of backups with no HOPS":          {filepath.Join(elsewhere, "backups"), own, putIn + own + " reset-password --data '<folder>'\n"},
		"another HOPS's, with one that has its own": {filepath.Join(data, "backups"), newer, putIn + newer + " reset-password --data '<folder>'\n"},
		"its own, by another name":                  {filepath.Join(data, "backups"), same, known + same + " reset-password --data '" + data + "'\n"},
		"another HOPS's, with the installed":        {filepath.Join(data, "backups"), "/opt/hops/hops", putIn + "/opt/hops/hops reset-password --data '<folder>'\n"},
	} {
		if err := os.MkdirAll(c.folder, 0o700); err != nil {
			t.Fatal(err)
		}
		var packed bytes.Buffer
		zw := gzip.NewWriter(&packed)
		zw.Write(raw)
		zw.Close()
		p := filepath.Join(c.folder, name)
		if err := os.WriteFile(p, packed.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(c.folder, "unpacked-"+strings.TrimSuffix(name, ".gz")))
		var out, errOut bytes.Buffer
		if code := unpackBackup("", []string{p}, &out, &errOut, c.program, acct); code != 0 || !strings.HasSuffix(out.String(), "Once it is there, "+c.want) {
			t.Errorf("%s: exit %d %s\n got %s\nwant %s", what, code, errOut.String(), out.String(), c.want)
		}
	}
}

// The reader who gives the folder after --data is told that one, whole.
func TestUnpackBackup_TheFolderGivenIsTheOneForThePassword(t *testing.T) {
	aContainer(t, false)
	top := t.TempDir()
	t.Chdir(top)
	acct := accountOps{on: selfinstall.Linux, euid: func() int { return 1000 }}
	for program, file := range map[string]string{"/home/sam/hops/hops-linux-amd64": "/home/sam/old/backup.db.gz", "/opt/hops/hops": "/var/lib/hops/backups/backup.db.gz"} {
		want := typeForPassword + program + " reset-password --data '" + filepath.Join(top, "my data") + "'"
		if got := acct.passwordFor(program, file, "my data"); got != want {
			t.Errorf("got %s\nwant %s", got, want)
		}
	}
	aContainer(t, true)
	want := typeForPassword + "docker compose run --rm hops reset-password --data '" + filepath.Join(top, "my data") + "'"
	if got := acct.passwordFor("/app/hops", "/app/data/backups/backup.db.gz", "my data"); got != want {
		t.Errorf("in Docker: got %s\nwant %s", got, want)
	}
}

// In Docker the line is typed outside HOPS's container, where its program isn't: it is the line of DEPLOY-DETAILS.md's steps. The data
// is the container's, also when hops.db was moved away first.
func TestUnpackBackup_TheLineForThePasswordInDocker(t *testing.T) {
	aContainer(t, true)
	app := t.TempDir()
	program, data := filepath.Join(app, "hops"), filepath.Join(app, "data")
	if err := os.MkdirAll(filepath.Join(data, "backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	makeResetDB(t, data, true)
	acct := accountOps{on: selfinstall.Linux, euid: func() int { return 1000 }}
	want := "type this line to get a temporary one:\n  docker compose run --rm hops reset-password --data " + hopsfind.ShellQuote(data)
	for _, moved := range []bool{false, true} {
		if moved {
			if err := os.Remove(filepath.Join(data, "hops.db")); err != nil {
				t.Fatal(err)
			}
		}
		if got := acct.passwordFor(program, filepath.Join(data, "backups", "hops-backup-2026-01-01_00-00-00Z_startup.db.gz"), ""); got != want {
			t.Errorf("hops.db moved away: %v\n got %s\nwant %s", moved, got, want)
		}
	}
	theGuideHas(t, "DEPLOY-DETAILS.md", "### Go back with HOPS's own backup", "docker compose run --rm hops reset-password --data /app/data")
}

// With no file, or a name with a space that wasn't in quotes, it gives the line that works as typed. For an installed HOPS that
// is the line with the whole path of the program; run as root, the command itself gives the file it makes to HOPS's account.
func TestUnpackBackup_SaysTheLineAfterAMistake(t *testing.T) {
	yes, no := func() bool { return true }, func() bool { return false }
	root, sam, none := func() int { return 0 }, func() int { return 1000 }, func() int { return -1 }
	const own = "/home/sam/hops/hops-linux-amd64"
	for what, c := range map[string]struct {
		acct          accountOps
		program, line string // program "" is the installed one
	}{
		"Linux":                           {accountOps{on: selfinstall.Linux, euid: root, sudo: yes}, "", "sudo /opt/hops/hops unpack-backup '<backup_file>'"},
		"a container without sudo":        {accountOps{on: selfinstall.Linux, euid: root, sudo: no}, "", "/opt/hops/hops unpack-backup '<backup_file>'"},
		"Linux, somebody's own HOPS":      {accountOps{on: selfinstall.Linux, euid: sam, sudo: yes}, own, own + " unpack-backup '<backup_file>'"},
		"Linux, a program with sudo":      {accountOps{on: selfinstall.Linux, euid: root, sudo: yes}, own, "sudo " + own + " unpack-backup '<backup_file>'"},
		"Windows":                         {accountOps{on: selfinstall.Windows, euid: none}, "", `& 'C:\Program Files\HOPS\hops.exe' unpack-backup '<backup_file>'`},
		"a Mac, where sudo was forgotten": {accountOps{on: selfinstall.Mac, euid: sam, sudo: yes}, "", "sudo '/Library/Application Support/HOPS/hops' unpack-backup '<backup_file>'"},
		"a Mac, somebody's own HOPS":      {accountOps{on: selfinstall.Mac, euid: sam, sudo: yes}, "/Users/sam/my hops/hops", "'/Users/sam/my hops/hops' unpack-backup '<backup_file>'"},
	} {
		if c.program == "" {
			c.program = selfinstall.Layout{On: c.acct.on}.Program()
		}
		for _, args := range [][]string{nil, {"/Users/sam/my", "backups/hops-backup.db.gz"}} {
			var out, errOut bytes.Buffer
			code := unpackBackup("", args, &out, &errOut, c.program, c.acct)
			want := "This unpacks 1 backup, and needs its file. Nothing was changed. Type this with that file, its folder included, in place of <backup_file>, and keep the quotes (its name ends in .db.gz):\n  " + c.line + "\n"
			if code != 2 || out.Len() != 0 || errOut.String() != want {
				t.Errorf("%s, %q: exit %d\n got %s\nwant %s", what, args, code, errOut.String(), want)
			}
		}
	}
}

// Task 187: a backup holds no admin (store.Scrub), so the hand-restore steps (unpack it, put it in place as hops.db;
// settingsSteps) end with `hops reset-password`, which must give a temporary password that signs in
// on that file and asks for a new one.
func TestResetPasswordWorksOnAnUnpackedBackup(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	makeResetDB(t, src, true)
	db := openResetDB(t, src, "")
	s := store.NewBackupService(db, src, store.NewPictures(filepath.Join(src, "pictures")), nil)
	m, err := s.Make(ctx, store.BackupByYou, "")
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(s.Dir(), m.Backup.FileName)
	var out, errOut bytes.Buffer
	if code := runUnpackBackup("", []string{p}, &out, &errOut); code != 0 {
		t.Fatalf("unpack: exit %d: %s", code, errOut.String())
	}
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(p), "unpacked-"+strings.TrimSuffix(filepath.Base(p), ".gz")))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hops.db"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	check := openResetDB(t, dir, "")
	defer check.Close()
	if _, err := store.ReadAdmin(ctx, check); !errors.Is(err, store.ErrNoAdmin) {
		t.Fatalf("the backup holds an admin (%v)", err)
	}
	out.Reset()
	errOut.Reset()
	if code := runResetPassword(dir, nil, &out, &errOut); code != 0 {
		t.Fatalf("reset-password: exit %d: %s", code, errOut.String())
	}
	res, err := newSignIns(check).LoginReplacing(temporaryPassword(t, out.String()), 24, "")
	if err != nil || !res.MustChangePassword {
		t.Fatalf("the temporary password: %+v %v", res, err)
	}
}

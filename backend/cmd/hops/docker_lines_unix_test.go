//go:build !windows

package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// Task 9.59: in Docker every line that reset-password and unpack-backup print is typed outside HOPS's container, where its program and
// sudo aren't: it is Docker's own, as in DEPLOY-DETAILS.md, with folders as the container has them. More rights are another user of
// the container.
const inDocker = "docker compose run --rm "

// typedThere ends every message with such a line, once, after its last one: Docker finds HOPS only from that folder.
const typedThere = "Type it in a terminal on the computer Docker runs on, in the folder with HOPS's docker-compose.yml.\n"

// dockersHOPS is the program in a container's folder, with its data folder beside it (no hops.db in it).
func dockersHOPS(t *testing.T) (program, data string) {
	t.Helper()
	aContainer(t, true)
	program = fakeProgram(t)
	data = filepath.Join(filepath.Dir(program), "data")
	if err := os.Mkdir(data, 0o755); err != nil {
		t.Fatal(err)
	}
	return program, data
}

// saysInDocker runs reset-password with args and checks all that it says.
func saysInDocker(t *testing.T, args []string, search hopsfind.Search, acct accountOps, code int, want string) {
	t.Helper()
	acct.on = selfinstall.Linux
	var out, errb bytes.Buffer
	if got := resetPassword("", args, &out, &errb, search, acct); got != code || out.Len() != 0 || errb.String() != want {
		t.Errorf("%q: exit %d, %q\n got %s\nwant %s", args, got, out.String(), errb.String(), want)
	}
}

func TestInDocker_ResetPasswordsLinesAfterAMistake(t *testing.T) {
	theGuideHas(t, "DEPLOY-DETAILS.md", "### Go back with HOPS's own backup", inDocker+"hops reset-password --data /app/data")
	program, data := dockersHOPS(t)
	search := hopsfind.Search{Exe: program}
	const withFolder = "in place of <folder>, and keep the quotes:\n  " + inDocker + "hops reset-password --data '<folder>'\n" + typedThere
	const choose = "To choose the data folder yourself, type this with that folder " + withFolder
	for _, root := range []bool{false, true} {
		acct := accountOps{euid: func() int { return map[bool]int{true: 0, false: 1000}[root] }}
		saysInDocker(t, []string{"--help"}, search, acct, 0, "To get a temporary password, type:\n  "+inDocker+"hops reset-password\n"+choose)
		saysInDocker(t, []string{"--data", "/app/my", "data"}, search, acct, 2, "\"data\" isn't an option. Nothing was changed.\n"+choose)
		saysInDocker(t, []string{"--data", data}, search, acct, 1, "Found no HOPS database (hops.db) in "+data+", so nothing was changed.\n"+
			"If your data is in another folder, type this with that folder "+withFolder)
	}
}

func TestInDocker_ResetPasswordWithoutTheRights(t *testing.T) {
	program, data := dockersHOPS(t)
	makeResetDB(t, data, true)
	search := hopsfind.Search{Exe: program}
	stat := func(file, folder int) func(string, bool) (fileInfo, error) {
		return func(p string, _ bool) (fileInfo, error) {
			if filepath.Base(p) == "hops.db" {
				return fileInfo{uid: file, gid: 999, regular: true}, nil
			}
			return fileInfo{uid: folder, gid: 999}, nil
		}
	}
	db := filepath.Join(data, "hops.db")
	// The file is another account's, which the container may have no name for.
	other := notRoot
	other.stat = stat(1234, 1234)
	other.lookupUser = func(int) (string, int, error) { return "", 0, errors.New("unknown user") }
	other.writable = func(string) bool { return false }
	its := inDocker + "--user 1234:999 hops reset-password --data " + data + "\n" + typedThere
	saysInDocker(t, []string{"--data", data}, search, other, 1, db+" belongs to user id 1234, and this user cannot change it, so nothing was changed.\nRun this instead:\n  "+its)
	root := other
	root.euid = func() int { return 0 }
	saysInDocker(t, []string{"--data", data}, search, root, 1, db+" belongs to user id 1234, and that account could not be looked up (unknown user), so nothing was changed.\nRun this instead:\n  "+its)
	root.lookupUser = func(int) (string, int, error) { return "hops", 999, nil }
	root.switchTo = func(int, int) error { return fs.ErrPermission }
	saysInDocker(t, []string{"--data", data}, search, root, 1, db+" belongs to hops, and could not switch to that user (permission denied), so nothing was changed.\nRun this instead:\n  "+its)
	root.stat = stat(0, 1234)
	saysInDocker(t, []string{"--data", data}, search, root, 1, db+" belongs to root, but its folder "+data+" belongs to hops, so nothing was changed.\n"+
		"HOPS normally runs as the folder's owner; give hops.db back to that user (for example "+inDocker+"--user root --entrypoint chown hops hops "+db+") and run it again.\n"+typedThere)

	// The folder can't be looked inside.
	unreadable(t, data)
	const full = "Type this, which runs it with full rights in the container:\n  " + inDocker + "--user root hops reset-password"
	saysInDocker(t, nil, search, notRoot, 1, "This user isn't allowed to look inside the folder HOPS keeps its data in:\n  "+data+" (the default, next to this program)\nNothing was changed. "+full+"\n"+typedThere)
	saysInDocker(t, []string{"--data", data}, search, notRoot, 1, "Couldn't look inside "+data+" (permission denied), so nothing was changed.\n"+full+" --data "+data+"\n"+typedThere)
	// With full rights already, the same line with them would change nothing.
	root.euid = func() int { return 0 }
	saysInDocker(t, []string{"--data", data}, search, root, 1, "Couldn't look inside "+data+" (permission denied), so nothing was changed.\n"+
		"Check that HOPS is allowed to use its data folder and that the disk it is on is working, then type the same line again.\n")
	if got, want := withAdvice("/srv: cannot look inside (permission denied)", notRoot), "/srv: cannot look inside (permission denied) — type it with --user root after --rm"; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestInDocker_ABusyDatabase(t *testing.T) {
	aContainer(t, true)
	var errb bytes.Buffer
	sayCouldnt(&errb, "open", "/app/data/hops.db", errors.New("database is locked"))
	want := "Couldn't open /app/data/hops.db: HOPS's database was busy. Nothing was changed.\nType the same line again. If it says that again, restart HOPS: " +
		"in a terminal on the computer Docker runs on, in the folder with HOPS's docker-compose.yml, type docker compose restart, then type the line once more.\n"
	if errb.String() != want {
		t.Errorf("got %s\nwant %s", errb.String(), want)
	}
}

func TestInDocker_UnpackBackupsLines(t *testing.T) {
	theGuideHas(t, "DEPLOY-DETAILS.md", "### Go back with HOPS's own backup", inDocker+"hops unpack-backup /app/data/backups/<backup_name>.db.gz")
	program, data := dockersHOPS(t)
	acct := accountOps{on: selfinstall.Linux, euid: func() int { return 1000 }}
	typeIt := "Nothing was changed. Type this with that file's name in place of <backup_file>, and keep the quotes (its name ends in .db.gz):\n  " +
		inDocker + "hops unpack-backup '" + data + "/backups/<backup_file>'\n" + typedThere
	var out, said bytes.Buffer
	if code := unpackBackup("", nil, &out, &said, program, acct); code != 2 || said.String() != "This unpacks 1 backup, and needs its file. "+typeIt {
		t.Errorf("no file: exit %d: %s\nwant %s", code, said.String(), typeIt)
	}
	said.Reset()
	if code := unpackBackup("", []string{"/nowhere/a.db.gz"}, &out, &said, program, acct); code != 1 || !strings.HasSuffix(said.String(), ". "+typeIt) {
		t.Errorf("a file that isn't there: exit %d: %s\nwant %s", code, said.String(), typeIt)
	}
	said.Reset()
	file := filepath.Join(data, "backups", "a.db.gz")
	sayNotUnpacked(&said, file, &fs.PathError{Op: "open", Path: file, Err: fs.ErrPermission}, program, acct)
	if want := "Couldn't unpack " + file + " (permission denied), so nothing was changed.\nType this, which runs it with full rights in the container:\n  " +
		inDocker + "--user root hops unpack-backup " + file + "\n" + typedThere; said.String() != want {
		t.Errorf("not allowed:\n got %s\nwant %s", said.String(), want)
	}
	p := packedBackup(t)
	out.Reset()
	said.Reset()
	if code := unpackBackup("", []string{p}, &out, &said, program, acct); code != 0 || !strings.HasSuffix(out.String(), "Once it is there, type this line to get a temporary one:\n  "+
		inDocker+"hops reset-password --data "+data+"\n"+typedThere) {
		t.Errorf("done: exit %d: %s%s", code, out.String(), said.String())
	}
	// Root's own backup in HOPS's folder: no folder is named, as /root goes with the container that the line starts.
	p = packedBackup(t)
	var to []int
	want := "Couldn't unpack " + p + ": it belongs to root, and another account can change the folder it is in. Nothing was changed. " +
		"Move it into a folder that only root can change, then type the line again with its new place.\n"
	if end := <-startUnpack(p, ownedByRoot(t, &to, p)); end.code != 1 || end.said != want {
		t.Errorf("root's own: exit %d\n got %s\nwant %s", end.code, end.said, want)
	}
}

//go:build !windows

package install

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

// The folder step runs as the account: its ids and groups, its HOME, from
// /, with the installed program.
func TestAccountCommandDropsToTheAccount(t *testing.T) {
	a := Account{Name: "jo", UID: 1000, GID: 1000, Home: "/home/jo"}
	cmd := accountCommand("/usr/local/bin/hops-helper", a, []uint32{1000, 27}, "/home/jo/HOPS actions", true)
	c := cmd.SysProcAttr.Credential
	if c == nil || c.Uid != 1000 || c.Gid != 1000 || !reflect.DeepEqual(c.Groups, []uint32{1000, 27}) || c.NoSetGroups {
		t.Errorf("credential %+v", c)
	}
	if cmd.Path != "/usr/local/bin/hops-helper" || cmd.Dir != "/" ||
		!reflect.DeepEqual(cmd.Args[1:], []string{"account-folder", "--folder", "/home/jo/HOPS actions", "--example=true"}) {
		t.Errorf("command %s %q in %s", cmd.Path, cmd.Args, cmd.Dir)
	}
	if !reflect.DeepEqual(cmd.Env, []string{"HOME=/home/jo", "USER=jo", "LOGNAME=jo", "PATH=/usr/bin:/bin"}) {
		t.Errorf("env %q", cmd.Env)
	}
}

// N4: the child has a session of its own and no controlling terminal.
func TestAccountCommandHasNoTerminal(t *testing.T) {
	cmd := accountCommand("/usr/local/bin/hops-helper", Account{Name: "jo", UID: 1000, GID: 1000, Home: "/home/jo"}, nil, "/x", false)
	if !cmd.SysProcAttr.Setsid || cmd.SysProcAttr.Setctty || cmd.Stdin != nil {
		t.Errorf("setsid %v setctty %v stdin %v", cmd.SysProcAttr.Setsid, cmd.SysProcAttr.Setctty, cmd.Stdin)
	}
}

// L3: the folder step keeps the account's own group first; on macOS only
// 16 groups (setgroups refuses more), and the rest are named.
func TestGroupsFor(t *testing.T) {
	ids := []string{"20"}
	for i := 0; i < 20; i++ {
		ids = append(ids, strconv.Itoa(100+i))
	}
	g, dropped := groupsFor("darwin", 20, ids)
	if len(g) != 16 || g[0] != 20 || g[15] != 114 || len(dropped) != 5 || dropped[0] != 115 {
		t.Errorf("darwin: %v dropped %v", g, dropped)
	}
	g, dropped = groupsFor("linux", 20, ids)
	if len(g) != 21 || len(dropped) != 0 {
		t.Errorf("linux: %v dropped %v", g, dropped)
	}
}

// L2: the Mac's log folder is made for the account, 0700; a link in its
// place is refused and nothing is done through it; the account's own
// files are kept; a parent that isn't root's alone is refused.
func TestPrepareAccountDir(t *testing.T) {
	old := trustedParent
	defer func() { trustedParent = old }()
	trustedParent = func(string) (bool, error) { return true, nil }
	me := Account{Name: "me", UID: os.Getuid(), GID: os.Getgid()}

	dir := filepath.Join(t.TempDir(), "HOPS helper")
	created, err := prepareAccountDir(dir, me)
	if err != nil || !created {
		t.Fatalf("created %v err %v", created, err)
	}
	if st, _ := os.Lstat(dir); !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Errorf("mode %v", st.Mode())
	}
	os.WriteFile(filepath.Join(dir, "helper.log"), []byte("log"), 0o600)
	os.Chmod(dir, 0o755)
	if created, err := prepareAccountDir(dir, me); err != nil || created {
		t.Fatalf("again: %v %v", created, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "helper.log")); string(b) != "log" {
		t.Error("the account's own log was removed")
	}
	if st, _ := os.Lstat(dir); st.Mode().Perm() != 0o700 {
		t.Errorf("mode not reset: %v", st.Mode())
	}

	// A link in its place: refused, the target untouched.
	target := t.TempDir()
	os.Chmod(target, 0o755)
	link := filepath.Join(t.TempDir(), "HOPS helper")
	os.Symlink(target, link)
	if _, err := prepareAccountDir(link, me); !errors.Is(err, ErrUntrusted) {
		t.Errorf("link: %v", err)
	}
	if st, _ := os.Stat(target); st.Mode().Perm() != 0o755 {
		t.Errorf("the link's target was changed: %v", st.Mode())
	}

	trustedParent = func(string) (bool, error) { return true, ErrUntrusted }
	if _, err := prepareAccountDir(filepath.Join(t.TempDir(), "x"), me); !errors.Is(err, ErrUntrusted) {
		t.Errorf("untrusted parent: %v", err)
	}
}

// As root: a file another account owns in the folder is removed, never
// given to the account (it may be a hard link to one of root's).
func TestPrepareAccountDirRemovesOthersFiles(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to make a file another account owns")
	}
	old := trustedParent
	defer func() { trustedParent = old }()
	trustedParent = func(string) (bool, error) { return true, nil }
	dir := filepath.Join(t.TempDir(), "HOPS helper")
	os.Mkdir(dir, 0o700)
	other := filepath.Join(dir, "helper.log")
	os.WriteFile(other, []byte("x"), 0o600) // root's
	if _, err := prepareAccountDir(dir, Account{Name: "nobody", UID: 65534, GID: 65534}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(other); !os.IsNotExist(err) {
		t.Error("another account's file was kept")
	}
}

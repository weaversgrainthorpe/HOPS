//go:build !windows

package install

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// The folder step runs as the account: its ids and groups, its HOME, from
// /, with the installed program.
func TestAccountCommandDropsToTheAccount(t *testing.T) {
	a := Account{Name: "jo", UID: 1000, GID: 1000, Home: "/home/jo"}
	cmd := accountCommand("/usr/local/bin/hops-helper", a, []uint32{1000, 27}, "/home/jo/HOPS actions")
	c := cmd.SysProcAttr.Credential
	if c == nil || c.Uid != 1000 || c.Gid != 1000 || !reflect.DeepEqual(c.Groups, []uint32{1000, 27}) || c.NoSetGroups {
		t.Errorf("credential %+v", c)
	}
	if cmd.Path != "/usr/local/bin/hops-helper" || cmd.Dir != "/" ||
		!reflect.DeepEqual(cmd.Args[1:], []string{"account-folder", "--folder", "/home/jo/HOPS actions"}) {
		t.Errorf("command %s %q in %s", cmd.Path, cmd.Args, cmd.Dir)
	}
	if !reflect.DeepEqual(cmd.Env, []string{"HOME=/home/jo", "USER=jo", "LOGNAME=jo", "PATH=/usr/bin:/bin"}) {
		t.Errorf("env %q", cmd.Env)
	}
}

// N4: the child has a session of its own and no controlling terminal.
func TestAccountCommandHasNoTerminal(t *testing.T) {
	cmd := accountCommand("/usr/local/bin/hops-helper", Account{Name: "jo", UID: 1000, GID: 1000, Home: "/home/jo"}, nil, "/x")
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

// The groups macOS left out are named only where a permission was refused: they can't be why a file is in the way.
func TestGroupsNoteOnlyForARefusedPermission(t *testing.T) {
	names := []string{"media", "backup"}
	for _, reason := range []string{"mkdir /Users/sam/x: permission denied", "open /Volumes/nas/x: operation not permitted"} {
		want := reason + " (macOS let this step have only sam's first 16 groups, not media, backup)"
		if got := withGroupsNote(errors.New(reason), "sam", names).Error(); got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
	other := errors.New("it isn't a folder")
	if got := withGroupsNote(other, "sam", names); got != other {
		t.Errorf("a reason that isn't a permission: %q", got)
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

// R3: the Mac's log folder is root's (only root may change what is in
// it); it keeps the state folder and the account's stderr.log, made fresh
// unless it is already a plain single-linked file of the account's; links
// and an earlier layout's leftovers are removed, and nothing is done
// through a link.
func TestPrepareLogRoot(t *testing.T) {
	oldT, oldC, oldA := trustedParent, chownRoot, clearACL
	defer func() { trustedParent, chownRoot, clearACL = oldT, oldC, oldA }()
	trustedParent = func(string) (bool, error) { return true, nil }
	var chowned, cleared []string
	chownRoot = func(p string) error { chowned = append(chowned, p); return nil }
	clearACL = func(p string) error {
		if len(chowned) == 0 {
			t.Error("ACL cleared before the folder was root's")
		}
		cleared = append(cleared, p)
		return nil
	}
	me := Account{Name: "me", UID: os.Getuid(), GID: os.Getgid()}

	dir := filepath.Join(t.TempDir(), "HOPS helper")
	created, err := prepareLogRoot(dir, "state", me)
	if err != nil || !created || len(chowned) != 1 || len(cleared) != 1 || cleared[0] != dir {
		t.Fatalf("created %v err %v chowned %v ACL cleared %v", created, err, chowned, cleared)
	}
	if st, _ := os.Lstat(dir); st.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", st.Mode())
	}
	stderr := filepath.Join(dir, "stderr.log")
	if st, err := os.Lstat(stderr); err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0o600 {
		t.Fatalf("stderr.log %v %v", st, err)
	}

	// The account's own stderr.log and state folder are kept; leftovers go.
	os.WriteFile(stderr, []byte("panic: x"), 0o600)
	os.Mkdir(filepath.Join(dir, "state"), 0o700)
	os.WriteFile(filepath.Join(dir, "helper.log"), []byte("old layout"), 0o600)
	if created, err := prepareLogRoot(dir, "state", me); err != nil || created {
		t.Fatalf("again: %v %v", created, err)
	}
	if b, _ := os.ReadFile(stderr); string(b) != "panic: x" {
		t.Errorf("stderr.log replaced: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "state")); err != nil {
		t.Error("state folder removed")
	}
	if _, err := os.Lstat(filepath.Join(dir, "helper.log")); !os.IsNotExist(err) {
		t.Error("leftover kept")
	}

	// Links in place of stderr.log and state, and a hard-linked stderr.log:
	// removed (never written through), and stderr.log made fresh.
	victim := filepath.Join(t.TempDir(), "root-only")
	os.WriteFile(victim, []byte("keep"), 0o600)
	for _, swap := range []func(){
		func() { os.Remove(stderr); os.Symlink(victim, stderr) },
		func() { os.Remove(stderr); os.Link(victim, stderr) },
		func() {
			os.RemoveAll(filepath.Join(dir, "state"))
			os.Symlink(t.TempDir(), filepath.Join(dir, "state"))
		},
	} {
		swap()
		if _, err := prepareLogRoot(dir, "state", me); err != nil {
			t.Fatal(err)
		}
		if st, err := os.Lstat(stderr); err != nil || !st.Mode().IsRegular() || st.Sys().(*syscall.Stat_t).Nlink != 1 {
			t.Errorf("stderr.log after a swap: %v %v", st, err)
		}
		if st, err := os.Lstat(filepath.Join(dir, "state")); err == nil && !st.IsDir() {
			t.Error("a link named state was kept")
		}
		if b, _ := os.ReadFile(victim); string(b) != "keep" {
			t.Errorf("written through a link: %q", b)
		}
	}

	// A link in place of the log folder itself: refused.
	link := filepath.Join(t.TempDir(), "HOPS helper")
	os.Symlink(t.TempDir(), link)
	if _, err := prepareLogRoot(link, "state", me); !errors.Is(err, ErrUntrusted) {
		t.Errorf("link: %v", err)
	}
}

// R5: a folder taken over whose ACL can't be cleared is refused, saying
// what to do; nothing in it is touched.
func TestPrepareLogRootACLNotCleared(t *testing.T) {
	oldT, oldC, oldA := trustedParent, chownRoot, clearACL
	defer func() { trustedParent, chownRoot, clearACL = oldT, oldC, oldA }()
	trustedParent = func(string) (bool, error) { return true, nil }
	chownRoot = func(string) error { return nil }
	clearACL = func(string) error { return errors.New("chmod -N: exit status 1 (Operation not permitted)") }
	dir := filepath.Join(t.TempDir(), "HOPS helper")
	os.Mkdir(dir, 0o755)
	old := filepath.Join(dir, "helper.log")
	os.WriteFile(old, []byte("x"), 0o600)
	_, err := prepareLogRoot(dir, "state", Account{Name: "me", UID: os.Getuid(), GID: os.Getgid()})
	if err == nil || !strings.Contains(err.Error(), "access list (ACL)") || !strings.Contains(err.Error(), "sudo rm -r") {
		t.Errorf("err %v", err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Error("something in the folder was touched")
	}
	if _, err := os.Stat(filepath.Join(dir, "stderr.log")); err == nil {
		t.Error("stderr.log made in a folder that isn't root's alone")
	}
}

// L13: the tools root runs are found only in the system's own folders,
// never through PATH (which sudo may keep from the account).
func TestSystemToolNeverUsesPATH(t *testing.T) {
	planted := t.TempDir()
	if err := os.WriteFile(filepath.Join(planted, "getent"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", planted)
	if p, err := systemTool("getent"); err == nil && filepath.Dir(p) == planted {
		t.Errorf("found the planted getent: %s", p)
	} else if err == nil && !strings.HasPrefix(p, "/") {
		t.Errorf("not a full path: %s", p)
	}

	empty := t.TempDir()
	old := toolDirs
	t.Cleanup(func() { toolDirs = old })
	toolDirs = []string{empty}
	_, err := systemTool("getent")
	var nt *noToolError
	if err == nil || !errors.As(err, &nt) || err.Error() != "Couldn't find getent in "+empty+"." {
		t.Errorf("err %v", err)
	}
	toolDirs = []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"}
	if err := (&noToolError{name: "groupadd", dirs: toolDirs}).Error(); err != "Couldn't find groupadd in /usr/sbin, /usr/bin, /sbin or /bin." {
		t.Errorf("text %q", err)
	}
	if !reflect.DeepEqual(old, toolDirs) {
		t.Errorf("default dirs %q", old)
	}
}

// Task 7.25: what the refusal says to type works on the line HOPS gave,
// which ends in "| sh", or in "| sh -s -- --folder '…'" with a folder chosen:
// --as-root reaches the script sh reads, after what was there. A stand-in
// script that only prints its options takes the install script's place.
func TestAsRootAdviceWorksOnTheLineHOPSGives(t *testing.T) {
	for _, box := range []func(*testing.T) *fakeSys{linuxBox, macBox} {
		for _, c := range []struct{ tail, folder, want string }{
			{"sh", "", "--as-root\n"},
			{"sh -s -- --folder '/srv/my scripts'", "/srv/my scripts", "--folder\n/srv/my scripts\n--as-root\n"},
		} {
			f := box(t)
			f.sudo = ""
			o := firstLine()
			o.Folder = c.folder
			_, err := Install(o, f)
			if err == nil {
				t.Fatal("root without a sudo user wasn't refused")
			}
			add := regexp.MustCompile(`(-s -- )?--as-root`).FindString(err.Error())
			line := `printf '%s\n' 'for a; do printf "%s\n" "$a"; done' | ` + c.tail + " " + add
			out, rerr := exec.Command("sh", "-c", line).CombinedOutput()
			if rerr != nil || string(out) != c.want {
				t.Errorf("%s | %s %s: the script got %q (%v), want %q", f.GOOS(), c.tail, add, out, rerr, c.want)
			}
			if !strings.Contains(err.Error(), "with a space and "+add+" at its end") {
				t.Errorf("| %s: it doesn't say where to type it: %q", c.tail, err)
			}
		}
	}
}

//go:build !windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// R16-7: step 4's line, typed a second time as it stands, stops at the folder that is there already. The database kept the first
// time stays, and so does the one in the data folder; with another name, that one is kept too.
func TestTheLineThatKeepsTheOldDatabaseNeverReplacesOne(t *testing.T) {
	line := func(step string) string {
		_, after, ok := strings.Cut(step, " Type ")
		l, _, ok2 := strings.Cut(after, ". Then put ")
		if !ok || !ok2 {
			t.Fatalf("no line in %q", step)
		}
		return strings.ReplaceAll(l, "sudo ", "")
	}
	for name, c := range map[string]struct{ line, data, before, inPlace string }{
		"Linux": {line(installedLinuxSteps()[3]), "hops", "hops-before", "/var/lib/"},
		"a Mac": {line(installedMacSteps(howByHand("darwin"))[3]), "data", "data.before", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(text string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Join(dir, c.data), 0o700); err != nil {
					t.Fatal(err)
				}
				for _, f := range []string{"hops.db", "hops.db-wal"} {
					if err := os.WriteFile(filepath.Join(dir, c.data, f), []byte(text), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			has := func(folder, want string) {
				t.Helper()
				for _, f := range []string{"hops.db", "hops.db-wal"} {
					if b, err := os.ReadFile(filepath.Join(dir, folder, f)); err != nil || string(b) != want {
						t.Errorf("%s/%s holds %q (%v), want %q", folder, f, b, err, want)
					}
				}
			}
			typed := func(l string) error {
				if c.inPlace != "" {
					l = strings.ReplaceAll(l, c.inPlace, dir+"/")
				}
				cmd := exec.Command("sh", "-c", l) // #nosec G204 -- the page's own line, in a folder of the test's
				cmd.Dir = dir
				return cmd.Run()
			}
			write("the first")
			if err := typed(c.line); err != nil {
				t.Fatal(err)
			}
			has(c.before, "the first")
			write("the second")
			if err := typed(c.line); err == nil {
				t.Error("the line didn't fail, though the folder was there already")
			}
			has(c.before, "the first")
			has(c.data, "the second")
			if err := typed(strings.ReplaceAll(c.line, c.before, c.before+"-2")); err != nil {
				t.Fatal(err)
			}
			has(c.before, "the first")
			has(c.before+"-2", "the second")
		})
	}
}

// A link that somebody puts at the unpacked file's name, or at its working file's, is never followed: as root, that would write
// or give away a file of somebody else's.
func TestUnpackBackup_NeverThroughALink(t *testing.T) {
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(victim)
	for name, c := range map[string]struct {
		at, to string
		done   bool
	}{
		"at its name":                     {"", victim, false},
		"at its name, to nothing":         {"", victim + "-new", false},
		"at its working file":             {".unpack-tmp", victim, true},
		"at its working file, to nothing": {".unpack-tmp", victim + "-new", true},
	} {
		p := packedBackup(t)
		unpacked := filepath.Join(filepath.Dir(p), "unpacked-"+strings.TrimSuffix(filepath.Base(p), ".gz"))
		if err := os.Symlink(c.to, unpacked+c.at); err != nil {
			t.Fatal(err)
		}
		acct := accountOps{on: selfinstall.Linux, euid: func() int { return 0 }, stat: func(string, bool) (fileInfo, error) { return fileInfo{uid: 1001}, nil },
			give: func(f *os.File, _, _ int) error {
				if got, err := f.Stat(); err != nil || os.SameFile(got, before) {
					t.Errorf("%s: gave away the file the link leads to (%v)", name, err)
				}
				return nil
			}}
		var out, said bytes.Buffer
		code := unpackBackup([]string{p}, &out, &said, "/srv/hops", acct)
		if (code == 0) != c.done || !c.done && !strings.Contains(said.String(), "is already there, so nothing was changed") {
			t.Errorf("%s: exit %d: %s", name, code, said.String())
		}
		if raw, _ := os.ReadFile(victim); string(raw) != "theirs" {
			t.Errorf("%s: it wrote over the file the link leads to", name)
		}
		if _, err := os.Lstat(victim + "-new"); err == nil {
			t.Errorf("%s: it made a file where the link leads", name)
		}
	}
}

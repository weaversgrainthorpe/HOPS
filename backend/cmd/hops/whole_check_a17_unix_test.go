//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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

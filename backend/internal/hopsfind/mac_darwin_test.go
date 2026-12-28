package hopsfind

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// On a real Mac: its own tools' answers can be read. What each one says is only shown (go test -v), as every Mac's is
// different; run with sudo, as "hops install" is, or most programs are other accounts' and can't be looked at.
func TestThisMac(t *testing.T) {
	s := Default()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	list, unread, err := s.Running()
	if err != nil || len(unread) != 0 {
		t.Errorf("running programs: %q, %v", unread, err)
	}
	found := false
	for _, p := range list {
		if p.Err != nil || p.Dir == "" {
			t.Logf("not all is known: %+v", p)
		}
		if p.PID != s.SelfPID {
			continue
		}
		found = true
		if p.Err != nil || !sameFolder(p.Exe, s.Exe) || !filepath.IsAbs(p.Exe) || !sameFolder(p.Dir, dir) || !slices.Equal(p.Args, os.Args[1:]) || p.Parent != os.Getppid() || p.User == "" {
			t.Errorf("this program: %+v", p)
		}
	}
	if !found {
		t.Errorf("this program isn't among the %d that run", len(list))
	}

	jobs, unread, err := s.Jobs()
	if err != nil {
		t.Errorf("jobs: %v", err)
	}
	for _, line := range unread {
		t.Logf("couldn't look: %s", line)
	}
	for _, j := range jobs {
		t.Logf("job: %+v", j)
	}
	r := s.Installs("")
	t.Logf("found: %+v\nblocked: %q\nlooked: %q", r.Installs, r.Blocked, r.Looked)
}

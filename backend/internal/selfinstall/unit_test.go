package selfinstall

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The files in testdata/unit are what write_unit in the install.sh of 3.1.0 and since wrote.
func TestUnitText_SameAsInstallSh(t *testing.T) {
	const start = "ExecStart=/opt/hops/hops --data /var/lib/hops"
	for _, c := range []struct {
		file string
		o    UnitOptions
		with string // after start
	}{
		{"computer", UnitOptions{Native: true}, ""},
		{"not-native", UnitOptions{}, ""},
		{"container", UnitOptions{Container: "lxc", Native: true}, ""},
		{"computer", UnitOptions{Native: true, Group: "hops"}, ""},
		{"computer", UnitOptions{Native: true, Host: "192.0.2.10"}, " --host 192.0.2.10"},
		{"computer", UnitOptions{Native: true, Host: "::"}, " --host ::"},
		{"computer", UnitOptions{Native: true, Host: "[2001:db8::7]"}, " --host 2001:db8::7"}, // HOPS adds the brackets itself
		{"computer", UnitOptions{Native: true, Host: "fe80::1%eth0"}, " --host fe80::1%%eth0"},
		{"computer", UnitOptions{Native: true, Host: "nas-1.example.lan"}, " --host nas-1.example.lan"},
	} {
		b, err := os.ReadFile(filepath.Join("testdata", "unit", c.file+".service"))
		must(t, err)
		first, want, _ := strings.Cut(string(b), "\n")
		if !strings.HasPrefix(first, "# Written by HOPS install.sh") || strings.Count(want, start+"\n") != 1 {
			t.Fatalf("%s isn't a service file of install.sh", c.file)
		}
		want = strings.Replace(want, start, start+c.with, 1)
		c.o.Data = "/var/lib/hops"
		got, err := UnitText(c.o)
		if err != nil {
			t.Errorf("%+v: %v", c.o, err)
			continue
		}
		first, got, _ = strings.Cut(got, "\n")
		// "# Written by HOPS" is how HOPS knows its own ones. The install.sh of 3.1.0 refuses a service file without all of
		// its own mark ("# Written by HOPS install.sh"), so it can't put 3.1.0 over this one.
		if first != `# Written by HOPS ("hops install", service file 3).` {
			t.Errorf("%+v: the first line is %q", c.o, first)
		}
		if got != want {
			t.Errorf("%+v: got\n%s\nwant\n%s", c.o, got, want)
		}
	}
}

func TestUnitText_OtherFolderAndGroup(t *testing.T) {
	got, err := UnitText(UnitOptions{Data: "/srv/50% of $my data", Group: "staff"})
	must(t, err)
	for _, line := range []string{
		"\nGroup=staff\n",
		"\nWorkingDirectory=/srv/50%% of $my data\n",
		"\nExecStart=/opt/hops/hops --data \"/srv/50%% of $$my data\"\n",
		"\nReadWritePaths=\"/srv/50%% of $my data\"\n",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("no line %q in\n%s", line, got)
		}
	}
}

// The address comes from a service file somebody wrote, and nothing else may get onto a line that systemd acts on.
func TestUnitText_Refuses(t *testing.T) {
	data := "/var/lib/hops"
	for _, o := range []UnitOptions{
		{Data: data, Host: "192.0.2.10 --data /srv/other"},
		{Data: data, Host: "a\nExecStartPre=/bin/sh"},
		{Data: data, Host: "--data"},
		{Data: data, Host: "192.0.2.300"},
		{Data: data, Host: "fe80::1%a b"},
		{Data: data, Host: "$HOST"},
		{Data: data, Host: "%H"},
		{Data: data, Host: "nas..lan"},
		{Data: data, Host: "nas:8080"},
		{Data: data, Host: "[nas]"},
		{Data: data, Host: strings.Repeat("a.", 130) + "a"},
		{Data: ""},
		{Data: "data"},
		{Data: "/srv/a\nExecStartPre=/bin/sh"},
		{Data: `/srv/a"b`},
		{Data: `/srv/a'b`},
		{Data: `/srv/a\x20b`},
		{Data: "/srv/data "},
		{Data: data, Group: "a b"},
		{Data: data, Container: "lxc\nUser=root"},
	} {
		if text, err := UnitText(o); err == nil {
			t.Errorf("%+v is accepted:\n%s", o, text)
		}
	}
	_, err := UnitText(UnitOptions{Data: data, Host: "nas:8080"})
	names(t, err, `"nas:8080"`)
}

// oldUnit puts a hand-made service file and its drop-ins at file: one of them a link, one switched off.
func oldUnit(t *testing.T, file string) {
	t.Helper()
	dir := filepath.Dir(file)
	put(t, dir, filepath.Base(file), "[Service]\nExecStart=/home/sam/HOPS/backend/hops\n", 0o644, longAgo)
	put(t, file+".d", "override.conf", "[Service]\nNice=5\n", 0o600, longAgo)
	link(t, "/home/sam/hops.conf", filepath.Join(file+".d", "mine.conf"))
	link(t, "/dev/null", filepath.Join(file+".d", "off.conf"))
	must(t, os.Chtimes(file+".d", longAgo, longAgo))
}

// unitAt is all that is at file and file.d.
func unitAt(t *testing.T, file string) map[string]string {
	t.Helper()
	all := map[string]string{}
	for _, part := range []string{file, file + ".d"} {
		if _, err := os.Lstat(part); err == nil {
			for name, what := range snapshot(t, part) {
				all[strings.TrimPrefix(part, file)+"/"+name] = what
			}
		}
	}
	return all
}

// inTheFolders is every name beside the 2 places.
func inTheFolders(t *testing.T, files ...string) (all []string) {
	t.Helper()
	for _, f := range files {
		entries, err := os.ReadDir(filepath.Dir(f))
		must(t, err)
		for _, e := range entries {
			all = append(all, e.Name())
		}
	}
	return all
}

func unitPlaces(t *testing.T) (from, to string) {
	t.Helper()
	dir := tempDir(t)
	from, to = filepath.Join(dir, "system", "hops.service"), filepath.Join(dir, "kept", "hops.service")
	must(t, os.MkdirAll(filepath.Dir(from), 0o755))
	must(t, os.MkdirAll(filepath.Dir(to), 0o755))
	return from, to
}

func TestMoveUnitFiles(t *testing.T) {
	for name, make := range map[string]func(from string){
		"file and drop-ins": func(from string) { oldUnit(t, from) },
		"file only": func(from string) {
			oldUnit(t, from)
			must(t, os.RemoveAll(from+".d"))
		},
		"drop-ins only": func(from string) { // the file is in /usr/lib/systemd/system
			oldUnit(t, from)
			must(t, os.Remove(from))
		},
		"a link": func(from string) {
			oldUnit(t, from)
			must(t, os.Remove(from))
			link(t, "../../sam/hops.service", from)
		},
	} {
		t.Run(name, func(t *testing.T) {
			from, to := unitPlaces(t)
			make(from)
			must(t, os.WriteFile(from+".old", []byte("the admin's own copy"), 0o600))
			want := unitAt(t, from)
			must(t, moveUnitFiles(from, to))
			sameTree(t, "the moved service", unitAt(t, to), want, true)
			if left := unitAt(t, from); len(left) > 0 {
				t.Errorf("still there: %v", left)
			}
			must(t, moveUnitFiles(to, from))
			sameTree(t, "the service that was put back", unitAt(t, from), want, true)
			if n := inTheFolders(t, from, to); len(n) > 3 || !slices.Contains(n, "hops.service.old") {
				t.Errorf("left behind: %q", n)
			}
		})
	}
}

// Each part gets the owner of its original, and not of something else.
func TestMoveUnitFiles_KeepsOwner(t *testing.T) {
	quick(t)
	from, to := unitPlaces(t)
	oldUnit(t, from)
	own, like := do.Own, map[string]string{}
	do.Own = func(path string, info fs.FileInfo) error {
		like[strings.Replace(path, unitCopying, "", 1)] = info.Name()
		return own(path, info)
	}
	must(t, moveUnitFiles(from, to))
	for _, p := range []string{to, to + ".d", to + ".d/override.conf", to + ".d/mine.conf", to + ".d/off.conf"} {
		if like[p] != filepath.Base(p) {
			t.Errorf("%s has the owner of %q", p, like[p])
		}
	}
}

func TestMoveUnitFiles_Refuses(t *testing.T) {
	from, to := unitPlaces(t)
	if err := moveUnitFiles(from, to); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("nothing to move: %v, want fs.ErrNotExist", err)
	}
	for name, there := range map[string]func(){
		"another file":           func() { put(t, filepath.Dir(to), "hops.service", "another", 0o644, longAgo) },
		"the same, drop-ins too": func() { oldUnit(t, to); put(t, to+".d", "more.conf", "", 0o600, longAgo) },
		"only other drop-ins":    func() { put(t, to+".d", "other.conf", "", 0o600, longAgo) },
	} {
		oldUnit(t, from)
		there()
		wasFrom, wasTo := unitAt(t, from), unitAt(t, to)
		err := moveUnitFiles(from, to)
		if !errors.Is(err, fs.ErrExist) {
			t.Errorf("%s: %v, want fs.ErrExist", name, err)
		}
		sameTree(t, name+": from", unitAt(t, from), wasFrom, true)
		sameTree(t, name+": to", unitAt(t, to), wasTo, true)
		must(t, errors.Join(os.RemoveAll(from), os.RemoveAll(from+".d"), os.RemoveAll(to), os.RemoveAll(to+".d")))
	}
	// Drop-ins without a file, where there is a file: it isn't known whether they belong together.
	put(t, from+".d", "a.conf", "", 0o600, longAgo)
	put(t, filepath.Dir(to), "hops.service", "another", 0o644, longAgo)
	if err := moveUnitFiles(from, to); !errors.Is(err, fs.ErrExist) {
		t.Errorf("drop-ins to another file: %v, want fs.ErrExist", err)
	}
}

var errStep = errors.New("this step fails")

// All or nothing: whichever step fails, the service is as it was.
func TestMoveUnitFiles_FailsBetweenItsSteps(t *testing.T) {
	quick(t)
	was := do
	for fail := 1; ; fail++ {
		do = was
		from, to := unitPlaces(t)
		oldUnit(t, from)
		want := unitAt(t, from)
		failed := false
		everyStep(func(n int) error {
			if n == fail {
				failed = true
				return errStep
			}
			return nil
		})
		err := moveUnitFiles(from, to)
		do = was
		if !failed {
			must(t, err)
			if fail < 10 {
				t.Errorf("only %d steps could fail", fail-1)
			}
			return
		}
		if !errors.Is(err, errStep) {
			t.Fatalf("step %d: %v, want the step's own error", fail, err)
		}
		sameTree(t, "the service after step "+err.Error(), unitAt(t, from), want, false)
		if left := unitAt(t, to); len(left) > 0 {
			t.Errorf("step %d (%v): a part is left at the other place: %v", fail, err, left)
		}
		if n := inTheFolders(t, from, to); len(n) != 2 {
			t.Errorf("step %d (%v): beside each other are %q", fail, err, n)
		}
		must(t, moveUnitFiles(from, to)) // and it can be done again
	}
}

// A disk that stays broken: the files are whole in one of the 2 places, and the error says which.
func TestMoveUnitFiles_CantPutBack(t *testing.T) {
	quick(t)
	was := do
	for fail := 1; ; fail++ {
		do = was
		from, to := unitPlaces(t)
		oldUnit(t, from)
		want := unitAt(t, from)
		failed := false
		everyStep(func(n int) error {
			if n >= fail {
				failed = true
				return errStep
			}
			return nil
		})
		err := moveUnitFiles(from, to)
		do = was
		if !failed {
			must(t, err)
			if fail < 10 {
				t.Errorf("only %d steps could fail", fail-1)
			}
			return
		}
		whole := func(place string) bool { return difference(unitAt(t, place), want, false) == "" }
		says := func(place string) bool { return strings.Contains(err.Error(), "whole in "+named(place)) }
		if !whole(from) && !says(to) || says(from) && !whole(from) || says(to) && !whole(to) {
			t.Errorf("step %d: whole in the old place: %v, in the other: %v, and the error is: %v", fail, whole(from), whole(to), err)
		}
	}
}

func TestMoveUnitFiles_PowerCut(t *testing.T) {
	quick(t)
	was := do
	for at := 1; ; at++ {
		for _, back := range []bool{false, true} {
			do = was
			from, to := unitPlaces(t)
			oldUnit(t, from)
			want := unitAt(t, from)
			finished := cutAt(at, func() { must(t, moveUnitFiles(from, to)) })
			do = was
			if finished {
				return
			}
			// systemd must never find the file without the changes that go with it.
			for _, place := range []string{from, to} {
				if got := unitAt(t, place); got["/."] != "" && difference(got, want, false) != "" {
					t.Errorf("cut at %d: %s is there without its drop-ins", at, place)
				}
			}
			end := to
			if back {
				end = from
				if err := moveUnitFiles(to, from); err != nil && !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("cut at %d: the opposite move: %v", at, err)
				}
			} else if err := moveUnitFiles(from, to); err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("cut at %d: the same move again: %v", at, err)
			}
			sameTree(t, "the service", unitAt(t, end), want, false)
			if other := from; end == to {
				if left := unitAt(t, other); len(left) > 0 {
					t.Errorf("cut at %d: left in the old place: %v", at, left)
				}
			}
		}
	}
}

func TestWriteUnitFile(t *testing.T) {
	quick(t)
	const mark = "# Written by HOPS (a test).\n"
	const first, second = mark + "first\n", mark + "second\n"
	from, _ := unitPlaces(t)
	// The admin's own copies of it aren't touched.
	for _, own := range []string{".new", ".old", ".bak"} {
		must(t, os.WriteFile(from+own, []byte("own"), 0o600))
	}
	must(t, os.WriteFile(from+unitCopying, []byte("cut off"), 0o600))
	must(t, writeUnitFile(from, first))
	must(t, writeUnitFile(from, second))
	b, err := os.ReadFile(from)
	must(t, err)
	info, err := os.Stat(from)
	must(t, err)
	if string(b) != second || info.Mode().Perm()&0o600 != 0o600 {
		t.Errorf("the file has %q, mode %v", b, info.Mode())
	}
	if n := inTheFolders(t, from); len(n) != 4 {
		t.Errorf("left behind: %q", n)
	}
	was := do
	do.Sync = func(*os.File) error { return errStep }
	err = writeUnitFile(from, mark+"third\n")
	do = was
	names(t, err, named(from))
	if b, _ := os.ReadFile(from); string(b) != second || len(inTheFolders(t, from)) != 4 {
		t.Errorf("after a failure the file has %q, beside %q", b, inTheFolders(t, from))
	}
}

// A hops.service that somebody else wrote is never written over, whatever was checked before.
func TestWriteUnitFile_NotOurs(t *testing.T) {
	quick(t)
	good, err := UnitText(UnitOptions{Data: "/var/lib/hops"})
	must(t, err)
	installSh, err := os.ReadFile(filepath.Join("testdata", "unit", "computer.service"))
	must(t, err)
	for _, c := range []struct {
		place func(file string) error
		ours  bool
	}{
		{func(f string) error { return os.WriteFile(f, installSh, 0o600) }, true},
		{func(f string) error { return os.WriteFile(f, []byte(good), 0o600) }, true},
		{func(f string) error {
			return os.WriteFile(f, append([]byte("# My HOPS, don't touch\n\n"), installSh...), 0o600)
		}, true},
		{func(f string) error { return os.WriteFile(f, []byte("[Unit]\n# Not # Written by HOPS\n"), 0o600) }, false},
		{func(f string) error { return os.WriteFile(f, nil, 0o600) }, false},
		{func(f string) error { return os.Symlink("/dev/null", f) }, false}, // systemctl mask
		{func(f string) error { return os.Mkdir(f, 0o700) }, false},
	} {
		file, _ := unitPlaces(t)
		must(t, c.place(file))
		was := unitAt(t, file)
		err := writeUnitFile(file, good)
		if c.ours {
			must(t, err)
			continue
		}
		if !errors.Is(err, fs.ErrExist) {
			t.Fatalf("over %v: %v", was, err)
		}
		names(t, err, named(file))
		sameTree(t, "the service file", unitAt(t, file), was, true)
		if n := inTheFolders(t, file); len(n) != 1 {
			t.Errorf("left behind: %q", n)
		}
	}
}

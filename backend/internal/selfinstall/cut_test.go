//go:build linux

package selfinstall

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// A power cut: nothing was written down for it, so the next run looks at the computer and decides, as on any other.

// search is how `hops install` finds what is on the computer of a test: in a /proc and by a systemctl that are made from what
// it has at each look.
func (c *computer) search(program string) hopsfind.Search {
	was := savedPort
	c.t.Cleanup(func() { savedPort = was })
	savedPort = func(dir string) (int, bool, error) {
		db, err := os.ReadFile(filepath.Join(dir, database))
		return 8080, versionOf(string(db)) == "3.2.0", err
	}
	if c.mac != nil {
		return c.mac.search(program)
	}
	units := filepath.Dir(c.layout.Unit())
	put(c.t, c.path("/proc"), "self/mountinfo", "22 1 8:1 / / rw - ext4 /dev/sda1 rw\n", 0o600, longAgo)
	put(c.t, c.path("/proc"), "self/cgroup", "0::/user.slice/user-1000.slice/session-3.scope\n", 0o600, longAgo)
	if ns := c.path("/proc/self/ns/pid"); !isThere(ns) {
		must(c.t, os.MkdirAll(filepath.Dir(ns), 0o750))
		link(c.t, "pid:[1]", ns)
	}
	return hopsfind.Search{ProcDir: c.path("/proc"), SelfPID: 99, Exe: program, // and no UnitDirs: systemctl is asked for all
		IsHOPS: func(program string) (bool, error) {
			b, err := os.ReadFile(program)
			if errors.Is(err, fs.ErrNotExist) {
				return false, nil
			}
			return strings.HasPrefix(string(b), "HOPS "), err
		},
		Systemctl: func(args ...string) ([]byte, error) {
			name := args[len(args)-1]
			state := func(name string) string {
				if s := c.services[name]; s != nil && s.Boot {
					return "enabled"
				}
				return "disabled"
			}
			text, there, err := readUnit(filepath.Join(units, name))
			switch {
			case args[0] == "list-unit-files":
				c.nowRunning() // the first thing that is asked
				var all string
				files, err := os.ReadDir(units)
				for _, f := range files {
					if strings.HasSuffix(f.Name(), ".service") {
						all += f.Name() + " " + state(f.Name()) + " enabled\n"
					}
				}
				return []byte(all), err
			case args[0] == "cat" && there:
				drops, _ := filepath.Glob(filepath.Join(units, name+".d", "*.conf"))
				for _, d := range drops {
					if more, _, err := readUnit(d); err == nil { // a link to nothing is passed over
						text += "\n# " + d + "\n" + more
					}
				}
				text = strings.ReplaceAll(text, "ExecStart="+(Layout{}).Program(), "ExecStart="+c.layout.Program())
				return []byte("# " + filepath.Join(units, name) + "\n" + text), nil
			case args[0] == "show" && there:
				active := map[bool]string{true: "active", false: "inactive"}[c.runs[name] != nil]
				return []byte("LoadState=loaded\nActiveState=" + active + "\nUnitFileState=" + state(name) + "\nFragmentPath=" + filepath.Join(units, name) + "\n"), err
			case args[0] == "show":
				return []byte("LoadState=not-found\nActiveState=inactive\nUnitFileState=\nFragmentPath=\n"), err
			}
			return nil, errors.Join(err, fmt.Errorf("no answer to systemctl %q", args))
		}}
}

// nowRunning puts the HOPSes that run in /proc.
func (c *computer) nowRunning() {
	old, err := filepath.Glob(c.path("/proc/[0-9]*"))
	must(c.t, err)
	for _, dir := range old {
		must(c.t, os.RemoveAll(dir))
	}
	for i, name := range slices.Sorted(maps.Keys(c.runs)) {
		p := c.runs[name]
		if p.PID == 0 {
			p.PID = 7000 + i
		}
		c.holds[p.PID] = p.port
		dir := c.path("/proc/" + strconv.Itoa(p.PID))
		group := "/system.slice/" + name
		if !strings.HasSuffix(name, ".service") {
			group = "/user.slice/user-1000.slice/session-3.scope"
		}
		put(c.t, dir, "cmdline", strings.Join(append([]string{p.Program}, p.Args...), "\x00")+"\x00", 0o600, longAgo)
		put(c.t, dir, "cgroup", "0::"+group+"\n", 0o600, longAgo)
		uid := "\t54321" // which has no name here
		if p.User == "root" {
			uid = "\t0"
		}
		put(c.t, dir, "status", "PPid:\t1\nUid:"+strings.Repeat(uid, 4)+"\nNSsid:\t"+strconv.Itoa(p.PID)+"\n", 0o600, longAgo)
		must(c.t, os.MkdirAll(filepath.Join(dir, "ns"), 0o750))
		for name, to := range map[string]string{"exe": p.Program, "cwd": cmp.Or(p.Dir, "/"), "ns/pid": "pid:[1]"} {
			link(c.t, to, filepath.Join(dir, name))
		}
	}
}

// stepsOf is the step that each change of an install belongs to.
func stepsOf(t *testing.T, k kind) (steps []string) {
	t.Helper()
	r := newTrial(t, k)
	r.doing(onMount(k.name), func(ctx context.Context) Outcome {
		name := "begin"
		r.onHit = func(string) { steps = append(steps, name) }
		w := &work{sys: r.sys(), l: r.layout, p: r.p, with: r.with, say: r.say, at: r.Now(), data: r.layout.Data()}
		must(t, w.begin())
		for _, s := range jobs() {
			if name = s.name; s.when == nil || s.when(w) {
				must(t, s.do(w, ctx))
			}
		}
		name = "tidy"
		return w.tidy()
	})
	return steps
}

// The power goes at each step: at its first change, in its middle, and at its last change. Either the computer restarts, or only the command
// is gone (kill -9). Then the command is typed again, and answered with yes.
func TestRun_CutThenAgain(t *testing.T) { cutThenAgain(t, slices.Concat(kinds(), mounted())) }

func cutThenAgain(t *testing.T, all []kind) {
	quick(t)
	for _, k := range all {
		t.Run(k.name, func(t *testing.T) {
			steps := stepsOf(t, k)
			ends := map[string][]string{}
			for at, step := range steps {
				first := slices.Index(steps, step)
				all := strings.Count(" "+strings.Join(steps, "  ")+" ", " "+step+" ")
				if at != first && at != first+all/2 && at != first+all-1 {
					continue
				}
				for _, off := range []bool{true, false} {
					what := fmt.Sprintf("%s: cut at %d of %d (%s), the computer off: %v", k.name, at+1, len(steps), step, off)
					r := newTrial(t, k)
					r.at, r.how = at+1, "cut"
					r.run(onMount(k.name))
					if !r.isCut {
						t.Fatalf("%s: it wasn't cut", what)
					}
					r.at, r.how = 0, ""
					if off {
						r.reboot()
						r.look("after the cut")
					}
					r.fails(what)
					how := r.typedAgain(what, onMount(k.name))
					if !slices.Contains(ends[step], how) {
						ends[step] = append(ends[step], how)
					}
					if t.Failed() {
						return
					}
				}
			}
			for _, s := range slices.Compact(steps) {
				t.Logf("%-8s %s", s, strings.Join(ends[s], "; "))
			}
		})
	}
}

// typedAgain is the whole command once more, answered with yes. It gives how that ended.
func (r *trial) typedAgain(what string, mount bool) string {
	r.t.Helper()
	r.clock = r.clock.Add(time.Hour)
	search := r.computer.search(r.with.Program)
	how, none := "", r.p.Action == FreshInstall // there was no data
	byHand := !none && r.p.Old.Kind == hopsfind.ByHand && r.p.Old.PID != 0
	finished := func() string {
		if none && r.p.Action != Move && r.database(r.layout.Data()) == "data of 3.2.0:" {
			r.p.Action = FreshInstall
		}
		return r.finished()
	}
	for range 3 {
		before := r.state()
		facts, err := Gather(r.sys(), search, r.layout, r.with.Options, "3.2.0")
		if err != nil {
			r.t.Errorf("%s: %v", what, err)
			return how
		}
		facts.HasTerminal = true
		r.p = Decide(facts, r.with.Options)
		how += string(r.p.Action)
		// One that was started by hand and has ended can't be found. The question says so, and the old data is where it was.
		if r.p.Action == FreshInstall && !none && !byHand {
			r.t.Errorf("%s: it would begin with nothing", what)
		}
		dir := r.layout.Data()
		if r.p.Old != nil {
			dir = r.p.Old.DataDir
		}
		switch r.p.Action {
		case Refuse, Choose:
			if d := difference(r.state(), before, true); d != "" {
				r.t.Errorf("%s: refused, but %s", what, d)
			}
			first, _, _ := strings.Cut(flat(strings.ReplaceAll(planText(r.p), r.layout.Root, "")), ". ")
			return how + " (" + first + ")"
		case Nothing:
			if wrong := finished(); wrong != "" && !strings.HasPrefix(wrong, "left over") { // the next upgrade sets that aside
				r.t.Errorf("%s: nothing to do, but %s", what, wrong)
			}
			return how
		}
		r.with.FromVersion, r.with.Ports = facts.Versions[dir], facts.portsOf(dir)
		r.run(mount)
		r.fails(what + ", then " + how)
		if r.out.OK {
			if wrong := finished(); wrong != "" {
				r.t.Errorf("%s, then %s: %s\n%s", what, how, wrong, r.out.Text)
			}
			return how
		}
		if !r.out.Again {
			r.t.Errorf("%s, then %s:\n%s", what, how, r.out.Text)
			return how
		}
		how += ", "
	}
	return how + "without end"
}

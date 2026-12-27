//go:build linux

package selfinstall

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

func kindOf(t *testing.T, name string) kind {
	t.Helper()
	for _, k := range slices.Concat(kinds(), mounted()) {
		if k.name == name {
			return k
		}
	}
	t.Fatalf("there is no %q", name)
	return kind{}
}

// flat is a text without its line breaks.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

func (r *trial) says(what string, all ...string) {
	r.t.Helper()
	for _, s := range all {
		if !strings.Contains(flat(r.out.Text), s) {
			r.t.Errorf("%s: %q isn't in:\n%s", what, s, r.out.Text)
		}
	}
}

func (r *trial) database(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, database))
	if err != nil {
		return err.Error()
	}
	return string(b)
}

func (r *trial) newData() string {
	if r.p.Action == Move || r.p.Action == FreshInstall {
		return r.layout.Data()
	}
	return r.p.Old.DataDir
}

const newTab = "dashboards and a new tab"

// used is a computer that lost its power while the new HOPS was being checked, and on which somebody then changed something.
func used(t *testing.T, k kind) *trial {
	t.Helper()
	r := newTrial(t, k)
	r.onHit = func(name string) {
		if name == "Health" {
			panic(cut{})
		}
	}
	r.run(onMount(k.name))
	r.onHit = nil
	if !r.isCut {
		t.Fatalf("%s: it wasn't cut off", k.name)
	}
	r.reboot()
	if r.runs[ourService] == nil {
		t.Fatalf("%s: the new HOPS didn't start with the computer: %q", k.name, r.breaches)
	}
	db := filepath.Join(r.newData(), database)
	must(t, os.WriteFile(db, []byte("data of 3.2.0:"+newTab), 0o600))
	later := time.Date(2026, 12, 28, 9, 6, 0, 0, time.UTC)
	must(t, os.Chtimes(db, later, later))
	r.n = 0
	return r
}

func TestResume_NewHOPSWasUsed(t *testing.T) {
	quick(t)
	inLondon(t)
	yes, no := true, false
	for _, name := range []string{"move", "upgrade", "data", "repair", "fresh", "other data in place", "inside /opt/hops", "own drop-in", "another service hops",
		"upgrade, mounted", "other data in place, mounted"} {
		t.Run(name, func(t *testing.T) {
			k := kindOf(t, name)

			r := used(t, k)
			r.resume(onMount(name), nil)
			r.fails("it works")
			if wrong := r.finished(); !r.out.OK || r.out.Again || wrong != "" || r.database(r.newData()) != "data of 3.2.0:"+newTab {
				t.Errorf("it works: %s, %q\n%s", wrong, r.database(r.newData()), r.out.Text)
			}

			r = used(t, k)
			r.bad["3.2.0"] = "silent"
			was := r.state()
			for _, nobody := range []bool{false, true} {
				rec, err := r.layout.ReadRecord()
				must(t, err)
				asked := ""
				r.doing(onMount(name), func(ctx context.Context) Outcome {
					return Resume(ctx, r, r.layout, *rec, r.with, func(q string) (bool, error) {
						asked = flat(q)
						if nobody {
							return false, errors.New("no terminal")
						}
						return no, nil
					}, r.say)
				})
				r.fails("no")
				if r.out.OK || r.out.Again {
					t.Errorf("not answered with yes: %+v", r.out)
				}
				r.says("no", "Nothing was put back", theLine)
				dates := []string{"HOPS 3.2.0 is in place, but it doesn't work.", "[y/N]"}
				switch k.name {
				case "repair":
				case "fresh":
					dates = append(dates, "28 December 2026 at 09:06")
				default:
					dates = append(dates, "4 March 2026 at 07:06", "28 December 2026 at 09:06")
				}
				for _, d := range dates {
					if !strings.Contains(asked, d) {
						t.Errorf("%q isn't in the question: %s", d, asked)
					}
				}
				now := r.state()
				for _, own := range []string{"/opt/hops/install-record.json", "/opt/hops/failed-start.log"} {
					delete(now, own)
					delete(was, own)
				}
				if d := difference(now, was, true); d != "" {
					t.Errorf("something was changed without a yes: %s", d)
				}
			}

			r.resume(onMount(name), &yes)
			r.fails("yes")
			r.wentBack("yes")
		})
	}
}

// wentBack checks that the old HOPS is back, and that the newer data is kept.
func (r *trial) wentBack(what string) {
	r.t.Helper()
	if r.out.OK || r.out.Again {
		r.t.Errorf("%s: %+v", what, r.out)
	}
	aside, err := filepath.Glob(r.newData() + ".set-aside-*")
	must(r.t, err)
	kept := ""
	for _, dir := range aside {
		if r.database(dir) == "data of 3.2.0:"+newTab {
			kept = dir
		}
	}
	if r.p.Action == Repair {
		if r.database(r.newData()) != "data of 3.2.0:"+newTab {
			r.t.Errorf("%s: a repair changed the data: %s", what, r.database(r.newData()))
		}
		return
	}
	if kept == "" {
		r.t.Errorf("%s: the newer data isn't kept: %q", what, aside)
		return
	}
	info, err := os.Stat(kept)
	must(r.t, err)
	if info.Mode().Perm() != 0o700 || r.ids[inodeOf(info)] != [2]int{0, 0} {
		r.t.Errorf("%s: the newer data is open: %v", what, info.Mode())
	}
	r.says(what, kept)
	must(r.t, os.RemoveAll(kept))
	r.sameButOff(what, false)
}

// The power goes at every change while the old HOPS comes back, after a yes. The next run doesn't ask again.
func TestResume_PowerCutWhileGoingBack(t *testing.T) {
	quick(t)
	yes := true
	for _, name := range []string{"upgrade", "fresh", "other data in place", "other data in place, mounted"} {
		t.Run(name, func(t *testing.T) {
			k := kindOf(t, name)
			broken := func() *trial {
				r := used(t, k)
				r.bad["3.2.0"] = "silent"
				return r
			}
			count := broken()
			count.resume(onMount(name), &yes)
			first := slices.Index(count.points, "Stop") // before it, the new HOPS is only started and asked
			if len(count.points)-first < 40 {
				t.Fatalf("only %d changes: %q", len(count.points)-first, count.points)
			}
			asked := 0
			for at := first + 1; at <= count.n; at++ {
				what := fmt.Sprintf("%s: cut at %d of %d (%s)", name, at, count.n, count.points[at-1])
				r := broken()
				r.at, r.how = at, "cut"
				r.resume(onMount(name), &yes)
				if !r.isCut {
					t.Fatalf("%s: it wasn't cut off", what)
				}
				r.look("after the power cut")
				r.reboot()
				r.how = ""
				r.fails(what)
				rec, err := r.layout.ReadRecord()
				must(t, err)
				if rec == nil { // it was the last thing to do
					r.out = Outcome{Text: strings.Join(slices.Collect(globbed(r.newData()+".set-aside-*")), " ")}
					r.wentBack(what)
					continue
				}
				if !rec.Undoing {
					asked++
				}
				r.resume(onMount(name), map[bool]*bool{false: &yes, true: nil}[rec.Undoing])
				r.fails(what)
				r.wentBack(what)
				if t.Failed() {
					t.Fatalf("%s\n%s", what, r.out.Text)
				}
			}
			if asked > 0 {
				t.Errorf("it asked %d times again", asked)
			}
		})
	}
}

func globbed(pattern string) func(func(string) bool) {
	return func(yield func(string) bool) {
		all, _ := filepath.Glob(pattern)
		for _, one := range all {
			if !yield(one) {
				return
			}
		}
	}
}

// A newer program finishes what works, and takes the place of what doesn't.
func TestResume_NewerProgram(t *testing.T) {
	quick(t)
	for _, name := range []string{"move", "upgrade", "fresh"} {
		for _, c := range []struct {
			what  string
			bad   []string
			again bool
		}{{"works", nil, true}, {"doesn't work", []string{"3.2.0"}, false}} {
			r := used(t, kindOf(t, name))
			for _, v := range c.bad {
				r.bad[v] = "dies"
				r.reboot()
			}
			r.with.Program, r.with.Version = r.program("/home/sam/download/newer", "3.3.0", samID), "3.3.0"
			r.resume(false, nil)
			r.fails(name)
			if !r.out.OK || r.out.Again != c.again {
				t.Errorf("%s, %s: %+v", name, c.what, r.out)
			}
			if c.again {
				r.with.Version = "3.2.0"
			}
			if wrong := r.finished(); wrong != "" {
				t.Errorf("%s, %s: %s", name, c.what, wrong)
			}
		}
	}
	r := used(t, kindOf(t, "upgrade"))
	r.bad["3.2.0"], r.bad["3.3.0"] = "dies", "dies"
	r.reboot()
	r.with.Program, r.with.Version = r.program("/home/sam/download/newer", "3.3.0", samID), "3.3.0"
	no := false
	r.resume(false, &no)
	r.says("neither works", "HOPS 3.3.0 is still in place, and doesn't work yet")
	yes := true
	r.resume(false, &yes)
	r.fails("neither works")
	if db := r.database(r.newData()); db != "data of 3.1.0:dashboards" {
		t.Errorf("neither works: the data is %q", db)
	}
}

func TestResume_Refuses(t *testing.T) {
	quick(t)
	r := used(t, kindOf(t, "upgrade"))
	r.with.Version = "3.1.9"
	was := r.state()
	r.resume(false, nil)
	if d := difference(r.state(), was, true); d != "" || r.out.OK || r.out.Again {
		t.Errorf("an older program: %+v, changed: %s", r.out, d)
	}

	r = used(t, kindOf(t, "move"))
	delete(r.runs, ourService)
	must(t, os.Rename(r.layout.Data(), r.path("/elsewhere"))) // its disk isn't connected
	r.resume(false, nil)
	r.breaches = nil // it starts with a computer that hasn't its data
	r.says("no data", "isn't in "+r.layout.Data()+" now. Nothing was changed.", "that disk may not be connected")
	if r.runs[ourService] != nil {
		t.Error("HOPS was started without its data")
	}
	must(t, os.Rename(r.path("/elsewhere"), r.layout.Data()))
	r.resume(false, nil)
	if !r.out.OK {
		t.Errorf("with its data back: %s", r.out.Text)
	}

	r = used(t, kindOf(t, "upgrade"))
	r.bad["3.2.0"] = "silent"
	must(t, os.RemoveAll(Incoming(Previous(r.newData()))))
	r.resume(false, nil) // nothing is asked that can't be done
	r.fails("the copy is gone")
	r.says("the copy is gone", "What was there before can't be put back by this command", "HOPS made a safety backup of your data before it changed anything. Don't delete it: "+r.newData()+"/backups/hops-backup-")
}

// It worked, and was cut off while tidying up; now it doesn't work. What is kept for going back is still put away.
func TestResume_CheckedAndNowBad(t *testing.T) {
	quick(t)
	r := newTrial(t, kindOf(t, "upgrade"))
	r.onHit = func(name string) {
		if rec, _ := r.layout.ReadRecord(); rec != nil && rec.Stage == StageChecked {
			panic(cut{})
		}
	}
	r.run(false)
	r.onHit = nil
	r.reboot()
	r.bad["3.2.0"] = "silent"
	r.resume(false, nil)
	r.fails("checked")
	r.says("checked", "worked then, but it doesn't now", "go-back")
	if kept, err := r.layout.ReadKeptRecord(); err != nil || kept == nil || kept.FromVersion != "3.1.0" || r.out.OK {
		t.Errorf("kept: %+v (%v), %+v", kept, err, r.out)
	}
	if db := r.database(Previous(r.newData())); db != "data of 3.1.0:dashboards" {
		t.Errorf("the kept data is %q", db)
	}
}

// ---- when putting back fails too ----

// Every call and every change of the undo fails once, or from there on. Nothing is said to be back that isn't; and both
// ways out that the last lines name work: to run the command again, and to type the lines.
func TestRun_UndoFails(t *testing.T) {
	quick(t)
	for _, name := range []string{"move", "upgrade", "data", "repair", "fresh", "other data in place", "another service hops", "upgrade, mounted"} {
		t.Run(name, func(t *testing.T) {
			k := kindOf(t, name)
			broken := func() (*trial, *int) {
				r := newTrial(t, k)
				r.bad["3.2.0"] = "dies"
				first := new(int)
				return r, first
			}
			undoing := func(r *trial, first *int) {
				r.doing(onMount(name), func(ctx context.Context) Outcome {
					return Run(ctx, r, r.layout, r.p, r.with, func(s string) {
						if strings.HasPrefix(s, "Putting everything back") {
							*first = r.n
						}
						r.say(s)
					})
				})
			}
			count, first := broken()
			undoing(count, first)
			if wrong := count.asBefore(); wrong != "" || *first == 0 {
				t.Fatalf("not as before: %s", wrong)
			}
			if count.n-*first < 40 {
				t.Fatalf("only %d changes: %q", count.n-*first, count.points[*first:])
			}
			bad := 0
			for at := *first + 1; at <= count.n; at++ {
				call := count.points[at-1]
				for _, how := range []string{"before", "half", "onward"} {
					if how == "half" && call != "GiveBack" || how == "onward" && call == "disk" {
						continue
					}
					what := fmt.Sprintf("%s: %d of %d (%s), %s", name, at, count.n, call, how)
					fail := func() *trial {
						r, first := broken()
						r.at, r.how = at, how
						if how == "onward" {
							r.how, r.onward = "before", true
							r.only = func(name string) bool { return name == call }
						}
						undoing(r, first)
						r.how, r.onward, r.only = "", false, nil
						r.fails(what)
						return r
					}
					r := fail()
					if strings.Contains(r.out.Text, "wasn't installed") || strings.Contains(r.out.Text, "taken out again") {
						if wrong := r.asBefore(); wrong != "" && !r.saidLeft() {
							t.Errorf("%s: it says that all is back, but %s\n%s", what, wrong, r.out.Text)
						}
						continue
					}
					bad++
					r.says(what, "Do this first.", theLine, "puts it back by hand")
					if r.p.Action != FreshInstall {
						r.says(what, "Your data isn't lost: as it was before, it is in ")
					}
					r.resume(onMount(name), nil)
					r.fails(what + ", then run again")
					if r.sameButOff(what+", then run again", false); !r.out.Again {
						t.Errorf("%s, then run again: %s", what, r.out.Text)
					}
					r = fail()
					r.typeLines(what)
					if t.Failed() {
						t.Fatalf("%s\n%s", what, r.out.Text)
					}
				}
			}
			t.Logf("%d of %d weren't put back at once", bad, count.n-*first)
			if bad < 5 {
				t.Errorf("only %d weren't put back", bad)
			}
		})
	}
}

// saidLeft: the last lines name something that is left over.
func (r *trial) saidLeft() bool {
	text := flat(r.out.Text)
	return strings.Contains(text, "which does no harm") || strings.Contains(text, "can delete")
}

// typeLines does what an admin does who types the lines that put HOPS back by hand, in a real shell. What would reach
// outside the temporary folder is only made up.
func (r *trial) typeLines(what string) {
	r.t.Helper()
	_, steps, ok := strings.Cut(r.out.Text, "puts it back by hand")
	if !ok {
		r.t.Fatalf("%s: there are no lines:\n%s", what, r.out.Text)
	}
	typedLines := 0
	for _, l := range strings.Split(steps, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "sudo ") {
			continue
		}
		typedLines++
		if !strings.Contains(l, r.layout.Root) && !strings.HasPrefix(l, "sudo systemctl ") {
			r.t.Fatalf("%s: this would reach outside the test: %s", what, l)
		}
		w := strings.Fields(l)
		switch w[1] {
		case "systemctl":
			r.systemctl(what, w[2:])
		case "chown":
			uid, _ := strconv.Atoi(strings.Split(w[3], ":")[0])
			r.owned(strings.Trim(w[4], "'"), uid)
		case "mv", "cp", "mkdir", "chmod", "find", "rm":
			out, err := exec.Command("bash", "-c", `sudo() { "$@"; }; `+l).CombinedOutput() // #nosec G204 -- the line under test, in a temporary folder
			if err != nil {
				r.t.Fatalf("%s: %s: %v, %s\n%s", what, l, err, out, r.out.Text)
			}
		default:
			r.t.Fatalf("%s: %s", what, l)
		}
	}
	r.look("after the lines")
	r.fails(what + ", typed by hand")
	if typedLines == 0 {
		r.t.Errorf("%s: nothing to type:\n%s", what, r.out.Text)
	}
	old := r.p.Old
	if rec, err := r.layout.ReadRecord(); rec != nil || err != nil {
		r.t.Errorf("%s: the record is still there (%v)", what, err)
	}
	if r.p.Action == FreshInstall {
		return
	}
	version := "3.1.0"
	if r.p.Action == Repair {
		version = "3.2.0"
	}
	if db := r.database(old.DataDir); db != "data of "+version+":dashboards" {
		r.t.Errorf("%s: typed by hand, the data is %q\n%s", what, db, r.out.Text)
	}
	if old.Kind != hopsfind.SystemService {
		return
	}
	if p := r.runs[old.Service]; old.PID != 0 && (p == nil || p.version != version || p.DataDir != old.DataDir) || r.service(old.Service).Boot != old.Enabled {
		r.t.Errorf("%s: typed by hand, %+v runs\n%s", what, p, r.out.Text)
	}
}

func (r *trial) systemctl(what string, w []string) {
	r.t.Helper()
	service := w[len(w)-1]
	now := slices.Contains(w, "--now")
	if w[0] != "daemon-reload" && r.hasUnit(service) != nil {
		r.t.Fatalf("%s: systemctl %q: there is no such service", what, w)
	}
	in, _ := r.effective(service)
	switch w[0] {
	case "daemon-reload":
	case "disable":
		r.service(service).Boot = false
		if now {
			delete(r.runs, in.Service)
		}
	case "enable":
		r.service(service).Boot = true
		if now {
			r.begin(in.Service, in)
		}
	case "start":
		r.begin(in.Service, in)
	default:
		r.t.Fatalf("%s: systemctl %q", what, w)
	}
}

// ---- 1 thing each ----

func TestRun_KeptVersionReplacedOnlyAfterCheck(t *testing.T) {
	r := newTrial(t, kindOf(t, "upgrade"))
	asked := false
	r.onHit = func(name string) {
		if name == "Health" {
			asked = true
			if b, _ := os.ReadFile(r.path("/opt/hops/previous/hops")); string(b) != "HOPS 3.0.0" || r.database(Previous(r.layout.Data())) != "database b" {
				t.Errorf("what was kept is gone before the check: %q", b)
			}
		}
	}
	r.run(false)
	if b, _ := os.ReadFile(r.path("/opt/hops/previous/hops")); !asked || string(b) != "HOPS 3.1.0" || r.database(Previous(r.layout.Data())) != "data of 3.1.0:dashboards" {
		t.Errorf("kept now: %q, %q", b, r.database(Previous(r.layout.Data())))
	}
	kept, err := r.layout.ReadKeptRecord()
	must(t, err)
	if kept == nil || kept.FromVersion != "3.1.0" || kept.Stage != StageChecked || kept.Owners == nil || kept.Owners.UID != hopsID || kept.Unit != unitWasReplaced {
		t.Errorf("the kept record is %+v", kept)
	}
}

func TestRun_V2InsideOptHops(t *testing.T) {
	r := newTrial(t, kindOf(t, "inside /opt/hops"))
	was := snapshot(t, r.path("/opt/hops/data"))
	r.run(false)
	sameTree(t, "the old data", snapshot(t, r.path("/opt/hops/data")), was, true)
	if b, _ := os.ReadFile(r.path("/opt/hops/previous/hops")); string(b) != "HOPS 2.2.0" || r.finished() != "" {
		t.Errorf("kept: %q, %s", b, r.finished())
	}
	if strings.Contains(r.out.Text, "delete the file") {
		t.Errorf("it says that the new program can be deleted:\n%s", r.out.Text)
	}
}

func TestRun_ForeignUnitAndDropInsMovedTogether(t *testing.T) {
	for _, name := range []string{"another service hops", "fresh, with a service that is off", "data, with an installer's service that is off", "move, with an installer's service that is off", "move"} {
		r := newTrial(t, kindOf(t, name))
		was := unitAt(t, r.layout.Unit())
		r.run(false)
		kept := r.path("/opt/hops/previous/hops.service")
		if d := difference(unitAt(t, kept), was, true); d != "" || r.finished() != "" {
			t.Errorf("%s: the service that is kept: %s; %s", name, d, r.finished())
		}
		absent(t, r.layout.UnitDropIns())
		if said := strings.Contains(flat(r.out.Text), kept); said != (name != "move") {
			t.Errorf("%s: said where it is: %v\n%s", name, said, r.out.Text)
		}
	}
}

func TestRun_OwnDropInKept(t *testing.T) {
	r := newTrial(t, kindOf(t, "own drop-in"))
	drop, err := os.ReadFile(r.layout.UnitDropIns() + "/override.conf")
	must(t, err)
	r.run(false)
	now, _ := os.ReadFile(r.layout.UnitDropIns() + "/override.conf")
	if string(now) != string(drop) || r.runs[ourService].DataDir != r.path("/srv/dashboards") || r.finished() != "" {
		t.Errorf("the change is %q now; %s", now, r.finished())
	}
	if db := r.database(r.path("/srv/dashboards.previous")); db != "data of 3.1.0:dashboards" {
		t.Errorf("the copy beside it: %q", db)
	}
	absent(t, r.layout.Data())
}

func TestRun_ByHandNotRestarted(t *testing.T) {
	r := newTrial(t, kindOf(t, "by hand"))
	r.bad["3.2.0"] = "dies"
	r.run(false)
	line := "cd " + r.path("/home/sam/hops") + " && " + r.path("/home/sam/hops/hops") + " --host 192.0.2.7"
	if len(r.runs) != 0 || !strings.Contains(r.out.Text, "\n  "+line+"\n") {
		t.Errorf("%d run, and the line isn't there:\n%s", len(r.runs), r.out.Text)
	}
	r.says("by hand", "it isn't running", "sign in as sam")
}

func TestRun_OtherDataInPlaceSetAside(t *testing.T) {
	r := newTrial(t, kindOf(t, "other data in place"))
	r.run(false)
	aside := SetAside(r.layout.Data(), stampOf(r.clockAt()))
	if db := r.database(aside); db != "data of 3.0.0:dashboards" {
		t.Errorf("the other data: %q", db)
	}
	r.says("other data", "is now in "+aside)
	info, err := os.Stat(aside)
	must(t, err)
	if info.Mode().Perm() != 0o700 {
		t.Errorf("it is open: %v", info.Mode())
	}
}

// install.sh left these of the upgrade before.
func TestRun_OldScriptLeftovers(t *testing.T) {
	left := []string{"/opt/hops/hops.prev", "/opt/hops/hops.failed", "/etc/systemd/system/hops.service.prev"}
	for _, bad := range []string{"", "dies"} {
		r := newTrial(t, kindOf(t, "upgrade"))
		for _, p := range left {
			put(t, r.path("/"), p, "old", 0o600, longAgo)
		}
		r.bad["3.2.0"] = bad
		r.run(false)
		for _, p := range left {
			if there := isThere(r.path(p)); there != (bad != "") {
				t.Errorf("%q: %s is there: %v", bad, p, there)
			}
		}
	}
}

// Cron starts the old HOPS again after it had stayed stopped for 10 seconds.
func TestRun_StartedAgainByCron(t *testing.T) {
	r := newTrial(t, kindOf(t, "by hand"))
	r.onHit = func(name string) {
		if name == "WriteUnit" && r.runs["4242"] == nil {
			in := *r.p.Old
			in.PID, in.StartedBy = 4242, "cron.service"
			r.begin("4242", in)
		}
	}
	r.run(false)
	r.fails("cron")
	delete(r.before, "running 903")
	r.before["running 4242"] = "3.1.0 on " + r.p.Old.DataDir
	if wrong := r.asBefore(); wrong != "" || r.out.OK {
		t.Errorf("not as before: %s", wrong)
	}
	r.says("cron", "something started it again: process 4242", "cron.service", "It is running now, so you can open it")
}

// What install.sh told, and this still does.
func TestRun_AnotherPort(t *testing.T) {
	r := newTrial(t, kindOf(t, "upgrade"))
	r.with.Ports = []int{8080}
	r.onHit = func(name string) {
		if name == "SetBoot true" {
			r.lands = 8081
		}
	}
	r.run(false)
	r.says("port", "HOPS came up on port 8081, and not on port 8080", "http://192.0.2.10:8081")

	r = newTrial(t, kindOf(t, "upgrade"))
	r.ports[8080] = `"nginx" (process 99)`
	r.run(false)
	r.fails("taken")
	if wrong := r.asBefore(); wrong != "" {
		t.Errorf("taken: %s", wrong)
	}
	r.says("taken", `Another program is using port 8080, which HOPS needs: "nginx" (process 99)`)

	r = newTrial(t, kindOf(t, "fresh"))
	r.here.Container = "lxc"
	r.run(false)
	if !slices.ContainsFunc(r.said, func(s string) bool { return strings.Contains(s, "This computer is a container (lxc)") }) {
		t.Errorf("nothing about the container: %q", r.said)
	}
}

func TestRun_HostThatWouldDoNothing(t *testing.T) {
	r := newTrial(t, kindOf(t, "own drop-in"))
	r.with.Options.Host, r.p.Host = "192.0.2.10", "192.0.2.10"
	r.run(false)
	if wrong := r.asBefore(); wrong != "" || r.out.OK {
		t.Errorf("not as before: %s", wrong)
	}
	r.says("host", "Nothing was changed", "--host 192.0.2.10 would have no effect", "sudo systemctl edit hops")
}

// An earlier run left copies, and its record is gone: they may be the only ones.
func TestRun_LeftoversOfALostRecord(t *testing.T) {
	left := []string{"/opt/hops/previous.incoming", "/var/lib/hops.incoming", "/var/lib/hops.previous.incoming"}
	for _, bad := range []string{"", "dies"} {
		r := newTrial(t, kindOf(t, "upgrade"))
		for _, dir := range left {
			put(t, r.path(dir), "x", "only copy", 0o600, longAgo)
		}
		r.before = r.state()
		r.bad["3.2.0"] = bad
		r.run(false)
		r.fails("leftovers")
		if bad != "" {
			if wrong := r.asBefore(); wrong != "" {
				t.Errorf("not as before: %s", wrong)
			}
			continue
		}
		for _, dir := range left {
			aside := SetAside(r.path(dir), stampOf(r.clockAt()))
			if b, _ := os.ReadFile(filepath.Join(aside, "x")); string(b) != "only copy" {
				t.Errorf("%s is gone", dir)
			}
			r.says("leftovers", "It is now called "+aside)
		}
	}
}

// clockAt is when the run began: the record's time.
func (r *trial) clockAt() time.Time { return time.Date(2026, 12, 27, 14, 5, 0, 0, time.UTC) }

// A second stop, while everything is put back, does nothing: it is put back.
func TestRun_StoppedTwice(t *testing.T) {
	r := newTrial(t, kindOf(t, "upgrade"))
	r.onHit = func(name string) {
		if name == "Health" || name == "Stop" {
			r.cancel()
		}
	}
	r.run(false)
	r.fails("twice")
	if wrong := r.asBefore(); wrong != "" {
		t.Errorf("not as before: %s", wrong)
	}
	r.says("twice", "Stopped, as you asked")
}

func TestRun_Settle(t *testing.T) {
	r := newTrial(t, kindOf(t, "upgrade"))
	data := r.layout.Data()
	put(t, filepath.Join(data, workCopying), "new/hops.db", "half", 0o600, longAgo)
	r.p = Plan{Action: ContinueUnfinished, Old: r.p.Old, Settle: data}
	r.run(false)
	r.breaches = r.breaches[1:] // how it was
	r.fails("settle")
	if wrong := r.asBefore(); wrong != "" || !r.out.Again {
		t.Errorf("%s, %+v", wrong, r.out)
	}
	put(t, filepath.Join(data, workCopying), "new/hops.db", "half", 0o600, longAgo)
	r.at, r.how, r.onward, r.only = 1, "before", true, func(name string) bool { return name == "Settle" }
	r.run(false)
	if r.runs[ourService] != nil || r.out.Again {
		t.Errorf("HOPS runs on data that isn't whole: %+v", r.out)
	}
	r.says("settle", "HOPS is off, so that it doesn't start on data that isn't whole", theLine)
}

func TestOwners(t *testing.T) {
	c := newComputer(t)
	c.account = true
	data := c.data("/var/lib/hops", "3.1.0", samID)
	link(t, "own", filepath.Join(data, "mine"))
	must(t, os.Chmod(filepath.Join(data, "own"), 0o500|fs.ModeSetgid))
	must(t, os.Chmod(data, 0o755))
	defer c.plug()()
	defer func() { must(t, os.Chmod(filepath.Join(data, "own"), 0o700)) }()
	was := c.state()
	owners, err := c.Owners(data, false)
	must(t, err)
	must(t, c.Own(data))
	if d := difference(c.state(), was, true); d == "" {
		t.Error("Own changed nothing")
	}
	put(t, data, "later.txt", "", 0o600, longAgo)
	c.at, c.how = c.n+1, "half"
	names(t, c.GiveBack(data, owners), "only root can use the folder "+named(data))
	must(t, c.GiveBack(data, owners))
	info, err := os.Lstat(filepath.Join(data, "later.txt"))
	must(t, err)
	if c.ids[inodeOf(info)] != [2]int{samID, samID} {
		t.Errorf("a file that is new belongs to %v", c.ids[inodeOf(info)])
	}
	must(t, os.Remove(filepath.Join(data, "later.txt")))
	if d := difference(c.state(), was, true); d != "" {
		t.Errorf("not given back: %s", d)
	}
}

// The disk gets full at any file that is written, and stays so until something is removed.
func TestRun_DiskFull(t *testing.T) {
	quick(t)
	for _, name := range []string{"move", "upgrade", "data", "fresh", "another service hops"} {
		k := kindOf(t, name)
		written := 0
		for at := 1; ; at++ {
			r := newTrial(t, k)
			n, full := 0, false
			was := do
			do.Create = func(file string) (*os.File, error) {
				if n++; n == at {
					full = true
				}
				if full {
					return nil, &fs.PathError{Op: "open", Path: file, Err: syscall.ENOSPC}
				}
				return was.Create(file)
			}
			do.RemoveAll = func(p string) error {
				full = full && !isThere(p)
				return was.RemoveAll(p)
			}
			do.Rename = func(from, to string) error {
				full = full && !isThere(to)
				return was.Rename(from, to)
			}
			r.run(false)
			do = was
			if n < at {
				break
			}
			written = max(written, n)
			what := fmt.Sprintf("%s: full at file %d of %d", name, at, written)
			r.fails(what)
			if r.out.OK { // it worked, and only the tidying up couldn't be done
				r.says(what, "1 thing is left to do", "the disk is full")
				r.resume(false, nil)
				if wrong := r.finished(); wrong != "" {
					t.Errorf("%s, then run again: %s", what, wrong)
				}
				continue
			}
			if wrong := r.asBefore(); wrong != "" {
				t.Fatalf("%s: %s\n%s", what, wrong, r.out.Text)
			}
			r.says(what, "the disk is full", "df -h")
		}
		if written < 15 {
			t.Errorf("%s: only %d files were written", name, written)
		}
	}
}

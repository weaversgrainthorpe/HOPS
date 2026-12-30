//go:build linux

package selfinstall

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// screen is a way that a run ends. do gets a computer on which kind was planned, and runs it.
type screen struct {
	name, kind string
	do         func(r *trial)
}

// failing makes the calls of one name fail once everything is being put back, and runs.
func (r *trial) failing(name string) {
	r.bad["3.2.0"] = "dies"
	r.how, r.onward, r.at = "before", true, 1
	r.only = func(call string) bool {
		return call == name && len(r.said) > 0 && strings.Contains(strings.Join(r.said, "\n"), "Putting everything back")
	}
	r.run(false)
}

func works(r *trial) { r.run(false) }

func dies(r *trial) {
	r.bad["3.2.0"] = "dies"
	r.run(false)
}

// listens notes the choice of Listen on in the data, as HOPS does whenever it starts.
func (r *trial) listens(on string) {
	must(r.t, os.WriteFile(filepath.Join(r.layout.Data(), safemode.LastListenFile), []byte(on+"\n"), 0o600))
	r.owned(filepath.Join(r.layout.Data(), safemode.LastListenFile), hopsID)
}

// asRoot has the HOPS that was started by hand run as root, as "sudo ./hops" does.
func (r *trial) asRoot() {
	r.p.Old.User = "root"
	delete(r.runs, "903")
	r.begin("903", *r.p.Old)
}

func screens() []screen {
	return []screen{
		{"new-install", "fresh", works},
		{"new-install-address-not-known", "fresh", func(r *trial) { r.with.Address = ""; r.run(false) }},
		{"new-install-this-computer-only", "fresh", func(r *trial) { r.p.Host = "127.0.0.1"; r.run(false) }},
		{"move", "move", works},
		{"move-by-hand", "by hand", works},
		{"move-folder-may-hold-more", "move", func(r *trial) { r.p.OnlyHOPS = false; r.run(false) }},
		{"move-other-data-in-place", "other data in place", works},
		{"move-inside-opt-hops", "inside /opt/hops", works},
		{"move-another-service-hops", "another service hops", works},
		{"upgrade", "upgrade", works},
		{"upgrade-another-port", "upgrade", func(r *trial) {
			r.onHit = func(name string) {
				if name == "SetBoot true" {
					r.lands = 8081
				}
			}
			r.run(false)
		}},
		{"upgrade-tidying-left", "upgrade", func(r *trial) {
			do.Rename = func(from, to string) error {
				if to == r.layout.Kept() {
					return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EROFS}
				}
				return os.Rename(from, to)
			}
			r.run(false)
		}},
		{"move-disk-not-confirmed", "other data in place, mounted", func(r *trial) {
			renamed := false
			do.SyncDir = func(dir string) error {
				if dir == r.layout.Data() && isThere(filepath.Join(dir, workDone)) && !renamed {
					renamed = true
					return syscall.EIO
				}
				return nil
			}
			r.doingWithSync(func(ctx context.Context) Outcome { return Run(ctx, r.sys(), r.layout, r.p, r.with, r.say) })
		}},
		{"upgrade-program-elsewhere", "program elsewhere", works},
		{"upgrade-container", "upgrade", func(r *trial) { r.here.Container = "lxc"; r.run(false) }},
		{"data-in-place", "data", works},
		{"repair", "repair", works},
		{"repair-listen-on-this-computer-only", "repair", func(r *trial) { r.listens(settings.ListenLocal); r.run(false) }},

		{"failed-new-install", "fresh", dies},
		{"failed-move", "move", dies},
		{"failed-by-hand", "by hand", dies},
		{"failed-by-hand-as-root", "by hand", func(r *trial) { r.asRoot(); dies(r) }},
		{"failed-upgrade", "upgrade", func(r *trial) { r.bad["3.2.0"] = "unsafe"; r.run(false) }},
		{"failed-data-in-place", "data", dies},
		{"failed-repair-was-not-running", "repair", dies},
		{"failed-old-not-answering", "upgrade", func(r *trial) { r.bad["3.2.0"], r.bad["3.1.0"] = "dies", "silent"; r.run(false) }},
		{"failed-old-never-answered", "upgrade", func(r *trial) {
			r.bad["3.2.0"], r.bad["3.1.0"], r.with.FromVersion = "dies", "silent", ""
			r.run(false)
		}},
		{"failed-started-by-cron", "by hand", func(r *trial) {
			r.onHit = func(name string) {
				if name == "WriteUnit" && r.runs["4242"] == nil {
					in := *r.p.Old
					in.PID, in.StartedBy = 4242, "cron.service"
					r.begin("4242", in)
				}
			}
			r.run(false)
		}},
		{"failed-port-taken", "upgrade", func(r *trial) { r.ports[8080] = `"nginx" (process 99)`; r.run(false) }},
		{"failed-disk-full", "move", func(r *trial) {
			create := do.Create
			do.Create = func(file string) (*os.File, error) {
				if strings.Contains(file, "hops.incoming") {
					return nil, &fs.PathError{Op: "open", Path: file, Err: syscall.ENOSPC}
				}
				return create(file)
			}
			r.run(false)
		}},
		{"failed-something-left", "move", func(r *trial) { r.failing("RemoveAccount") }},
		{"stopped", "move", func(r *trial) {
			r.onHit = func(name string) {
				if name == "CopyTree" {
					r.cancel()
				}
			}
			r.run(false)
		}},
		{"refused-host", "own drop-in", func(r *trial) {
			r.with.Options.Host, r.p.Host = "192.0.2.10", "192.0.2.10"
			r.run(false)
		}},

		{"not-back-owners", "upgrade", func(r *trial) { r.failing("GiveBack") }},
		{"not-back-data", "upgrade", func(r *trial) { r.failing("Settle") }},
		{"not-back-service", "another service hops", func(r *trial) { r.failing("MoveUnit") }},
		{"not-back-still-running", "move", func(r *trial) { r.failing("Stop") }},
		{"not-back-not-started", "upgrade", func(r *trial) { r.failing("Start") }},
		{"not-back-new-install", "fresh", func(r *trial) { r.failing("SetBoot false") }},

		{"data-made-complete", "upgrade", func(r *trial) { r.settling("") }},
		{"data-still-incomplete", "upgrade", func(r *trial) { r.settling("Settle") }},
	}
}

func (r *trial) settling(fails string) {
	data := r.layout.Data()
	put(r.t, filepath.Join(data, workCopying), "new/hops.db", "half", 0o600, longAgo)
	r.p = Plan{Action: FinishCopy, Old: r.p.Old, Settle: data}
	if fails != "" {
		r.at, r.how, r.onward, r.only = 1, "before", true, func(name string) bool { return name == fails }
	}
	r.run(false)
}

// doingWithSync is doing on a mount, with do.SyncDir as the screen has made it.
func (r *trial) doingWithSync(f func(ctx context.Context) Outcome) {
	sync := do.SyncDir
	r.doing(true, func(ctx context.Context) Outcome {
		do.SyncDir = sync
		return f(ctx)
	})
}

// The address that the last lines give answers: not on the network when Listen on is "This computer only", and the firewall has no part
// in it then. A --host decides alone, as it does for HOPS.
func TestRun_ListenOn(t *testing.T) {
	const network, here = "http://192.0.2.10:8080", "http://127.0.0.1:8080"
	for _, c := range []struct {
		kind, listen, host string
		at, not            string
	}{
		{"data", settings.ListenLocal, "", here, network},
		{"data", settings.ListenAll, "", network, here},
		{"data", "", "", network, here},
		{"data", settings.ListenLocal, "192.0.2.10", network, "Listen on"},
		{"data", settings.ListenAll, "127.0.0.1", here, "Listen on"},
		{"repair", settings.ListenLocal, "", here, network},
	} {
		seams(t)
		r := newTrial(t, kindOf(t, c.kind))
		r.p.Host = c.host
		if c.listen != "" {
			r.listens(c.listen)
		}
		r.run(false)
		if text := flat(r.out.Text); !r.out.OK || !strings.Contains(text, c.at) || strings.Contains(text, c.not) || strings.Contains(text, "firewall") != (c.at == network && c.kind == "data") {
			t.Errorf("%+v:\n%s", c, r.out.Text)
		}
	}
}

// Copying says how much, as the plan did, and from 250 MB on that it takes a while.
func TestRun_SaysHowMuchItCopies(t *testing.T) {
	const long = " This can take several minutes."
	for size, want := range map[int64]string{
		0:            "Copying your data.",
		24 * mb:      "Copying your data (24 MB).",
		249 * mb:     "Copying your data (249 MB).",
		250 * mb:     "Copying your data (250 MB)." + long,
		2050*mb - 10: "Copying your data (2,050 MB)." + long,
	} {
		seams(t)
		r := newTrial(t, kindOf(t, "upgrade"))
		r.p.DataSize = size
		r.run(false)
		if !slices.Contains(r.said, want) {
			t.Errorf("%d: %q isn't in %q", size, want, r.said)
		}
	}
}

// A copy that can take several minutes says, once, when the comparing starts: with the data moved or upgraded where it is, on
// a disk of its own too, and when everything is put back after it. A small copy, or one of an unknown size, doesn't.
func TestRun_SaysWhenItCompares(t *testing.T) {
	const comparing = "All of it is copied. Now checking the copy against the original."
	for _, name := range []string{"move", "upgrade", "other data in place", "move, mounted", "upgrade, mounted", "other data in place, mounted"} {
		for _, how := range []string{"works", "dies"} {
			for _, size := range []int64{0, 249 * mb, 250 * mb} {
				t.Run(fmt.Sprintf("%s, %s, %d MB", name, how, size/mb), func(t *testing.T) {
					seams(t)
					r := newTrial(t, kindOf(t, name))
					r.p.DataSize = size
					if how == "dies" {
						r.bad["3.2.0"] = "dies"
					}
					r.run(onMount(name))
					if r.out.OK != (how == "works") {
						t.Fatalf("OK is %v: %s", r.out.OK, r.out.Text)
					}
					want := []string{flat(string(copying(size))), "Your data is copied, and the copy is the same as the original."}
					if size == 250*mb {
						want = slices.Insert(want, 1, comparing)
					}
					said := make([]string, len(r.said))
					times := 0
					for i, line := range r.said {
						if said[i] = flat(line); said[i] == comparing {
							times++
						}
					}
					at := slices.Index(said, want[0])
					if at < 0 || at+len(want) > len(said) || !slices.Equal(said[at:at+len(want)], want) {
						t.Errorf("%q isn't in %q", want, said)
					}
					if times != len(want)-2 {
						t.Errorf("it said %d times that it compares: %q", times, said)
					}
				})
			}
		}
	}
}

// Each end of a run is in testdata/screens, to be read as the admin does; and what the terminal shows meanwhile.
func TestRun_Screens(t *testing.T) { runScreens(t, screens(), "screens") }

func runScreens(t *testing.T, all []screen, folder string) {
	inLondon(t)
	want := map[string]bool{}
	for _, s := range all {
		t.Run(s.name, func(t *testing.T) {
			seams(t)
			r := newTrial(t, kindOf(t, s.kind))
			was := wide
			t.Cleanup(func() { wide = was })
			clean := strings.NewReplacer(r.layout.Root, "", "This step fails", "The disk didn't answer").Replace
			wide = func(text string) int { return utf8.RuneCountInString(clean(text)) }
			s.do(r)
			text := clean(r.out.Text)
			if text == "" || !strings.HasSuffix(text, "\n") {
				t.Errorf("the text doesn't end its last line: %q", text)
			}
			for line := range strings.Lines(clean(strings.Join(r.said, "\n"))) {
				if utf8.RuneCountInString(strings.TrimSpace(line)) > widest {
					t.Errorf("this line is too long for the window: %s", line)
				}
			}
			r.shownAs("run-"+s.name+".txt", text)
			want["run-"+s.name+".txt"] = true
			if s.name == "upgrade" || s.name == "failed-upgrade" || s.name == "upgrade-container" {
				r.shownAs("run-log-"+s.name+".txt", clean(strings.Join(r.said, "\n"))+"\n")
				want["run-log-"+s.name+".txt"] = true
			}
		})
	}
	files, err := filepath.Glob(filepath.Join("testdata", folder, "run-*"))
	must(t, err)
	for _, f := range files {
		if !want[filepath.Base(f)] {
			t.Errorf("%s is no run's screen", f)
		}
	}
}

func (r *trial) shownAs(name, text string) {
	r.t.Helper()
	folder := "screens"
	if r.mac != nil {
		folder = "screens-mac"
	}
	file := filepath.Join("testdata", folder, name)
	if *update {
		must(r.t, os.WriteFile(file, []byte(text), 0o600))
		return
	}
	b, err := os.ReadFile(file)
	must(r.t, err)
	if text != string(b) {
		r.t.Errorf("%s: got\n%s\nwant\n%s", name, text, b)
	}
}

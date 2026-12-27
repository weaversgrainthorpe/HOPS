//go:build linux

package selfinstall

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unicode/utf8"
)

// screen is a way that a run ends. do gets a computer on which kind was planned, and runs it.
type screen struct {
	name, kind string
	do         func(r *trial)
}

// asking resumes and gives back the question, then what the answer leads to.
func (r *trial) asking(answer bool, err error) (question string) {
	rec, readErr := r.layout.ReadRecord()
	must(r.t, readErr)
	r.doing(false, func(ctx context.Context) Outcome {
		return Resume(ctx, r, r.layout, *rec, r.with, func(q string) (bool, error) { question = q; return answer, err }, r.say)
	})
	return question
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

func (r *trial) cutAtCheck(bad string) {
	r.onHit = func(name string) {
		if name == "Health" {
			panic(cut{})
		}
	}
	r.run(false)
	r.onHit = nil
	r.bad["3.2.0"] = bad
	r.reboot()
}

func (r *trial) cutAt(call string) {
	r.onHit = func(name string) {
		if name == call {
			panic(cut{})
		}
	}
	r.run(false)
	r.onHit = nil
	r.reboot()
}

func works(r *trial) { r.run(false) }

func dies(r *trial) {
	r.bad["3.2.0"] = "dies"
	r.run(false)
}

func screens() []screen {
	question := func() func(*trial) {
		return func(r *trial) {
			r.cutAtCheck("silent")
			r.out.Text = r.asking(false, nil) + "\n"
		}
	}
	answer := func(yes bool, err error) func(*trial) {
		return func(r *trial) {
			r.cutAtCheck("unsafe")
			r.asking(yes, err)
		}
	}
	return []screen{
		{"new-install", "fresh", works},
		{"new-install-address-not-known", "fresh", func(r *trial) { r.with.Address = ""; r.run(false) }},
		{"new-install-this-computer-only", "fresh", func(r *trial) { r.p.Host = "127.0.0.1"; r.run(false) }},
		{"move", "move", works},
		{"move-by-hand", "by hand", works},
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
			r.doingWithSync(func(ctx context.Context) Outcome { return Run(ctx, r, r.layout, r.p, r.with, r.say) })
		}},
		{"data-in-place", "data", works},
		{"repair", "repair", works},

		{"failed-new-install", "fresh", dies},
		{"failed-move", "move", dies},
		{"failed-by-hand", "by hand", dies},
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

		{"picked-up", "move", func(r *trial) { r.cutAt("CopyTree"); r.resume(false, nil) }},
		{"picked-up-by-hand", "by hand", func(r *trial) { r.cutAt("CopyTree"); r.resume(false, nil) }},
		{"picked-up-worked", "upgrade", func(r *trial) { r.cutAtCheck(""); r.resume(false, nil) }},
		{"picked-up-now-bad", "upgrade", func(r *trial) {
			r.onHit = func(string) {
				if rec, _ := r.layout.ReadRecord(); rec != nil && rec.Stage == StageChecked {
					panic(cut{})
				}
			}
			r.run(false)
			r.onHit = nil
			r.reboot()
			r.bad["3.2.0"] = "silent"
			r.resume(false, nil)
		}},
		{"picked-up-data-gone", "move", func(r *trial) {
			r.cutAtCheck("")
			must(r.t, os.Rename(r.layout.Data(), r.path("/elsewhere")))
			r.resume(false, nil)
		}},
		{"picked-up-stopped", "upgrade", func(r *trial) {
			r.cutAtCheck("silent")
			r.onHit = func(name string) {
				if name == "Health" {
					r.cancel()
				}
			}
			r.asking(false, nil)
		}},
		{"picked-up-copy-gone", "upgrade", func(r *trial) {
			r.cutAtCheck("silent")
			must(r.t, os.RemoveAll(Incoming(Previous(r.layout.Data()))))
			r.asking(false, nil)
		}},
		{"question", "upgrade", question()},
		{"question-data-in-place", "data", question()},
		{"question-new-install", "fresh", question()},
		{"question-repair", "repair", question()},
		{"answered-no", "upgrade", answer(false, nil)},
		{"answered-by-nobody", "upgrade", answer(false, errors.New("no terminal"))},
		{"went-back", "upgrade", answer(true, nil)},
		{"went-back-by-hand", "by hand", answer(true, nil)},
		{"went-back-new-install", "fresh", answer(true, nil)},
		{"went-back-repair", "repair", answer(true, nil)},

		{"data-made-whole", "upgrade", func(r *trial) { r.settling("") }},
		{"data-not-made-whole", "upgrade", func(r *trial) { r.settling("Settle") }},
	}
}

func (r *trial) settling(fails string) {
	data := r.layout.Data()
	put(r.t, filepath.Join(data, workCopying), "new/hops.db", "half", 0o600, longAgo)
	r.p = Plan{Action: ContinueUnfinished, Old: r.p.Old, Settle: data}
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

// Each end of a run is in testdata/screens, to be read as the admin does; and what the terminal shows meanwhile.
func TestRun_Screens(t *testing.T) {
	inLondon(t)
	want := map[string]bool{}
	for _, s := range screens() {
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
			r.shownAs("run-"+s.name+".txt", text)
			want["run-"+s.name+".txt"] = true
			if s.name == "upgrade" || s.name == "failed-upgrade" {
				r.shownAs("run-log-"+s.name+".txt", clean(strings.Join(r.said, "\n"))+"\n")
				want["run-log-"+s.name+".txt"] = true
			}
		})
	}
	files, err := filepath.Glob(filepath.Join("testdata", "screens", "run-*"))
	must(t, err)
	for _, f := range files {
		if !want[filepath.Base(f)] {
			t.Errorf("%s is no run's screen", f)
		}
	}
}

func (r *trial) shownAs(name, text string) {
	r.t.Helper()
	file := filepath.Join("testdata", "screens", name)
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

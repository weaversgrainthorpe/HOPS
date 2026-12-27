//go:build !windows

package selfinstall

import (
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// Every line that a refusal gives to type leads on: a reader who does what the steps say, and then types it, isn't
// refused again. It is done here on the facts, never on this computer.
func TestDecide_LinesLeadOn(t *testing.T) {
	inLondon(t)
	followed := 0
	for _, c := range decisions() {
		if p := Decide(c.facts, c.o); p.Action == Refuse {
			followed += followAll(t, c.name, c.facts, p.Refusal, 1)
		}
	}
	t.Logf("%d lines followed", followed)
	if followed < 40 {
		t.Errorf("only %d lines were followed", followed)
	}
}

// followAll follows each way that a refusal gives. A line that is said to need something first may be refused, and then
// those steps lead on: more is how often.
func followAll(t *testing.T, name string, facts Facts, refusal string, more int) (followed int) {
	f, first := copied(facts), false
	for text := range strings.Lines(refusal) {
		text = strings.TrimSpace(text)
		if strings.Contains(text, "Something has to be done first") {
			first = more > 0
		}
		at := strings.Index(text, "curl -fsSL ")
		if at < 0 {
			follow(t, &f, text)
			continue
		}
		if strings.HasSuffix(text, "| bash") { // inside a container
			continue
		}
		o := typedOptions(t, &f, text[at:])
		next := Decide(f, o)
		switch {
		case next.Action != Refuse:
		case first:
			followed += followAll(t, name, f, next.Refusal, more-1)
		default:
			t.Errorf("%s: after\n%s\nthis is refused:\n  %s\n%s", name, refusal, text, shown(next))
		}
		followed++
		f, first = copied(facts), false // the next line is another way
	}
	return followed
}

func copied(f Facts) Facts {
	f.Found.Installs = slices.Clone(f.Found.Installs)
	for i := range f.Found.Installs {
		f.Found.Installs[i].How = slices.DeleteFunc(slices.Clone(f.Found.Installs[i].How), func(how string) bool { return how == hopsfind.FromFolder })
	}
	f.Found.Installs = slices.DeleteFunc(f.Found.Installs, func(in hopsfind.Install) bool { return in.Program == "" })
	f.HasDatabase, f.Sizes, f.Unfit, f.Free = maps.Clone(f.HasDatabase), maps.Clone(f.Sizes), maps.Clone(f.Unfit), maps.Clone(f.Free)
	return f
}

// follow does to the facts what a line on the screen, or the words around it, have the reader do.
func follow(t *testing.T, f *Facts, text string) {
	t.Helper()
	each := func(change func(in *hopsfind.Install) (keep bool)) {
		f.Found.Installs = slices.DeleteFunc(f.Found.Installs, func(in hopsfind.Install) bool { return false })
		var left []hopsfind.Install
		for _, in := range f.Found.Installs {
			if change(&in) {
				left = append(left, in)
			}
		}
		f.Found.Installs = left
	}
	w := strings.Fields(strings.NewReplacer("'", "", `"`, "").Replace(text))
	last := ""
	if len(w) > 0 {
		last = w[len(w)-1]
	}
	switch {
	case strings.HasPrefix(text, "sudo systemctl disable --now "):
		if last == serviceFile && f.OtherService != nil {
			f.OtherService = &OtherService{Starts: f.OtherService.Starts}
		}
		each(func(in *hopsfind.Install) bool {
			if in.StartedBy == last && !in.StartedByUserService {
				if last == serviceFile {
					f.OtherService = &OtherService{Starts: "/home/sam/start.sh"}
				}
				return false
			}
			if in.Service == last && in.Kind == hopsfind.SystemService {
				in.PID, in.Enabled = 0, false
			}
			return true
		})
	case strings.HasPrefix(text, "systemctl --user disable --now "):
		each(func(in *hopsfind.Install) bool {
			return in.StartedBy != last && (in.Service != last || in.Kind != hopsfind.UserService)
		})
	case strings.HasPrefix(text, "sudo kill "):
		pid, _ := strconv.Atoi(last)
		each(func(in *hopsfind.Install) bool { return in.PID != pid })
	case strings.HasPrefix(text, "sudo systemctl stop "):
		each(func(in *hopsfind.Install) bool {
			if in.Service == last {
				in.PID = 0
			}
			return true
		})
	case strings.HasPrefix(text, "sudo mv -i "):
		each(func(in *hopsfind.Install) bool { return in.Service != filepath.Base(w[3]) })
	case strings.HasPrefix(text, "sudo mv -T "), strings.HasPrefix(text, "sudo cp -a ") && len(w) == 5:
		from, to := w[3], w[4]
		f.HasDatabase[to], f.Sizes[to] = f.HasDatabase[from], f.Sizes[from]
		if w[1] == "mv" {
			f.HasDatabase[from], f.Sizes[from] = false, Tree{}
		}
		if from == f.Layout.Data() {
			f.DataInPlace = nil
		}
	case strings.HasPrefix(text, "sudo mv /opt/hops/install-record.json "):
		f.Record, f.RecordProblem = nil, nil
	case strings.HasPrefix(text, "sudo dmesg"), strings.Contains(text, "no_root_squash"), strings.HasPrefix(text, "sudo rm "), strings.Contains(text, " && sudo rm "),
		strings.Contains(text, "changed while it was"), strings.Contains(text, "ls -l "), strings.Contains(text, "Couldn't look everywhere"):
		clear(f.Unfit)
		f.Found.Blocked = nil
		for _, in := range f.Found.Installs {
			f.HasDatabase[in.DataDir] = in.DataDir != ""
		}
	case strings.Contains(text, "connect it, and type:"):
		f.HasDatabase[f.Layout.Data()] = true
	case strings.HasPrefix(text, "There isn't enough room"):
		clear(f.Free)
	case strings.Contains(text, "is using port"), strings.HasPrefix(text, "Another program is using"), strings.Contains(text, "another program is using"):
		f.PortHolder = nil
	}
}

// typedOptions are the options in a line that was printed, with what the finder and the facts then say of them.
func typedOptions(t *testing.T, f *Facts, text string) Options {
	t.Helper()
	f.HasTerminal = true       // whoever types it is there
	found := "/srv/found/data" // what the find step lists: the data of a HOPS that is known, or else this
	for _, in := range f.Found.Installs {
		if f.HasDatabase[in.DataDir] {
			found = in.DataDir
		}
	}
	text = strings.NewReplacer("<data_folder>", found, "<address>", "192.0.2.20", "'", "", `"`, "").Replace(text)
	_, version, ok := strings.Cut(text, "/releases/download/v")
	if ok {
		f.Self, _, _ = strings.Cut(version, "/")
		if damaged, ok := f.RecordProblem.(*DamagedRecord); ok && damaged.ToVersion == f.Self {
			f.RecordProblem = nil // that version can read it
		}
	}
	var o Options
	_, options, _ := strings.Cut(text, "bash -s -- ")
	w := strings.Fields(options)
	for i := 0; i < len(w); i++ {
		value := func() string { i++; return w[i] }
		switch w[i] {
		case "--yes":
			o.Yes = true
		case "--url":
			o.URL = value()
		case "--version":
			o.Version = value()
		case "--host":
			o.Host = value()
		case "--from":
			o.From = value()
		default:
			t.Errorf("no such option: %s in %s", w[i], text)
		}
	}
	if o.From == "" {
		return o
	}
	f.HasDatabase[o.From], f.Sizes[o.From] = true, size(24)
	known := false
	for i := range f.Found.Installs {
		if in := &f.Found.Installs[i]; in.DataDir == o.From {
			in.How, known = append(in.How, hopsfind.FromFolder), true
		}
	}
	if !known {
		f.Found.Installs = append(f.Found.Installs, onlyFolder(o.From))
	}
	return o
}

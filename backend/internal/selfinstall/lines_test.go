//go:build !windows

package selfinstall

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// Every line that a refusal gives to type leads on: a reader who does what the steps say, and then types it, isn't
// refused again, and gets what the line was for. It is done here on the facts, never on this computer.
func TestDecide_LinesLeadOn(t *testing.T) {
	inLondon(t)
	followed := 0
	for _, c := range decisions() {
		p := Decide(c.facts, c.o)
		if problem := unsaid(c.facts, p); problem != "" {
			t.Errorf("%s: %s:\n%s", c.name, problem, shown(p))
		}
		if p.Action != Refuse {
			continue
		}
		// What the find step lists: the data of a HOPS that is known, or else another folder, or the standard one.
		folders := []string{""}
		if strings.Contains(p.Refusal, aFolder) {
			folders = []string{"/srv/found/data", "/var/lib/hops"}
			for _, in := range c.facts.Found.Installs {
				if c.facts.HasDatabase[in.DataDir] {
					folders = append(folders, in.DataDir)
				}
			}
		}
		for _, found := range folders {
			followed += followAll(t, c.name+", finding "+cmp.Or(found, "nothing"), c.facts, c.o, p.Refusal, found, 1)
		}
	}
	t.Logf("%d lines followed", followed)
	if followed < 85 {
		t.Errorf("only %d lines were followed", followed)
	}
}

// followAll follows each way that a refusal gives. A line that is said to need something first may be refused, and then
// those steps lead on: more is how often.
func followAll(t *testing.T, name string, facts Facts, was Options, refusal, found string, more int) (followed int) {
	f, first := copied(facts), false
	for text := range strings.Lines(refusal) {
		text = strings.TrimSpace(text)
		if strings.Contains(text, "to be done first") {
			first = more > 0
		}
		at := strings.Index(text, "curl -fsSL ")
		if at < 0 {
			follow(t, &f, was, text)
			continue
		}
		if strings.HasSuffix(text, "| bash") { // inside a container
			continue
		}
		o := typedOptions(t, &f, text[at:], found)
		next := Decide(f, o)
		problem := unsaid(f, next)
		switch {
		case problem != "":
		case next.Action != Refuse:
			problem = notMeant(f, o, next)
		case first:
			followed += followAll(t, name, f, o, next.Refusal, found, more-1)
		default:
			problem = "this is refused"
		}
		if problem != "" {
			t.Errorf("%s: after\n%s\n%s:\n  %s\n%s", name, refusal, problem, text, shown(next))
		}
		followed++
		f, first = copied(facts), false // the next line is another way
	}
	return followed
}

// notMeant is how a plan isn't what its line was for, "" if it is.
func notMeant(f Facts, o Options, p Plan) string {
	real := func(folder string) string { return cmp.Or(f.Real[folder], folder) }
	switch {
	case p.Action == Choose, p.Action == FinishCopy:
	case o.From == "":
		if p.Action == FreshInstall && len(f.Found.Installs) > 0 {
			return "this installs a new HOPS beside the old one"
		}
	case p.Action == UseDataInPlace:
		if real(o.From) != real(f.Layout.Data()) {
			return "this uses other data than --from"
		}
	case p.Old == nil || real(p.Old.DataDir) != real(o.From):
		return "this isn't about the folder of --from: " + string(p.Action)
	}
	return ""
}

// unsaid is what a plan does to another HOPS, or to a service that is there, without saying or knowing so. "" is nothing.
func unsaid(f Facts, p Plan) string {
	if !slices.Contains(installs, p.Action) {
		return ""
	}
	target, own := f.Layout.Data(), false
	if p.Old != nil {
		own = isServiceHops(p.Old)
		if p.Action != Move {
			target = p.Old.DataDir
		}
	}
	text := strings.Join(strings.Fields(p.Screen), " ")
	there := f.OtherService != nil || slices.ContainsFunc(f.Found.Looked, func(line string) bool { return strings.HasPrefix(line, "service hops.service: its program") })
	for _, in := range f.Found.Installs {
		there = there || isServiceHops(&in)
		if p.Old != nil && in.Program == p.Old.Program && in.Service == p.Old.Service && in.PID == p.Old.PID && in.DataDir == p.Old.DataDir {
			continue
		}
		taken := isServiceHops(&in) || in.Program == f.Layout.Program() || in.DataDir == target
		if at := strings.Index(text, "left alone: "); at >= 0 && in.Program != "" && taken && strings.Contains(text[at:], " in "+folderOf(&in)+".") {
			return "it says it leaves " + folderOf(&in) + " alone, and takes what that uses"
		}
	}
	program, folder := unitStarts(f.Units[serviceFile])
	fits := isInstallers(f.Units[serviceFile]) && program == f.Layout.Program() && folder == target && f.OtherService == nil
	if want := there && !own && !fits; p.KeepUnit != want {
		return "KeepUnit is " + strconv.FormatBool(p.KeepUnit) + ", but the service that is there starts " + program + " with " + folder + ", and the new HOPS uses " + target
	}
	if p.KeepUnit && !strings.Contains(text, "kept in "+f.Layout.Kept()) {
		return "it doesn't say that the old service is kept"
	}
	return ""
}

// unitStarts is the program and the --data that a service has in the end, folder "" if only systemd can fill that in.
func unitStarts(unit string) (program, folder string) {
	for line := range strings.Lines(unit) {
		start, ok := strings.CutPrefix(strings.TrimSpace(line), "ExecStart=")
		if w := strings.Fields(start); ok && len(w) > 0 {
			program, folder = w[0], ""
			if at := slices.Index(w, "--data"); at > 0 && !strings.Contains(w[at+1], "%") {
				folder = w[at+1]
			}
		}
	}
	return program, folder
}

func copied(f Facts) Facts {
	f.Found.Installs = slices.Clone(f.Found.Installs)
	for i := range f.Found.Installs {
		f.Found.Installs[i].How = slices.DeleteFunc(slices.Clone(f.Found.Installs[i].How), func(how string) bool { return how == hopsfind.FromFolder })
	}
	f.Found.Installs = slices.DeleteFunc(f.Found.Installs, func(in hopsfind.Install) bool { return in.Program == "" })
	f.HasDatabase, f.Sizes, f.Unfit, f.Free = maps.Clone(f.HasDatabase), maps.Clone(f.Sizes), maps.Clone(f.Unfit), maps.Clone(f.Free)
	f.Units = maps.Clone(f.Units)
	return f
}

// follow does to the facts what a line on the screen, or the words around it, have the reader do.
func follow(t *testing.T, f *Facts, was Options, text string) {
	t.Helper()
	each := func(change func(in *hopsfind.Install) (keep bool)) {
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
				_, in.DataDir = unitStarts(f.Units[last]) // only its file tells now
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
	case strings.HasPrefix(text, "sudo mv -i ") && last == f.Layout.Unit():
		f.UnitElsewhere = nil
	case strings.HasPrefix(text, "1. Remove the service hops in the program that makes it"):
		f.UnitElsewhere = nil
		each(func(in *hopsfind.Install) bool { return in.Service != serviceFile })
	case strings.HasPrefix(text, "sudo mv -i "):
		if strings.Contains(w[3], "@") {
			t.Errorf("this takes away the service that others are made from: %s", text)
		}
		each(func(in *hopsfind.Install) bool { return in.Service != filepath.Base(w[3]) })
	case strings.HasPrefix(text, "sudo mv -T "):
		from, to := w[3], w[4]
		f.HasDatabase[to], f.Sizes[to] = f.HasDatabase[from], f.Sizes[from]
		f.HasDatabase[from], f.Sizes[from] = false, Tree{}
		if from == f.Layout.Data() {
			f.DataInPlace = nil
		}
	case strings.HasPrefix(text, "sudo mkdir ") && strings.Contains(text, " && sudo cp -a "): // a copy of a folder in a new one
		from, to := strings.TrimSuffix(w[9], "/."), w[4]
		f.HasDatabase[to], f.Sizes[to] = f.HasDatabase[from], f.Sizes[from]
	case strings.HasPrefix(text, "sudo mkdir ") && len(w) > 10: // and the files of HOPS go there, out of a folder with other things in it
		from := filepath.Dir(w[8])
		f.HasDatabase[last], f.Sizes[last], f.HasDatabase[from] = true, f.Sizes[from], false
	case strings.HasPrefix(text, "sudo dmesg"), strings.Contains(text, "no_root_squash"), strings.HasPrefix(text, "sudo rm "), strings.Contains(text, " && sudo rm "),
		strings.Contains(text, "changed while it was"), strings.Contains(text, "ls -l "), strings.Contains(text, "Couldn't look everywhere"):
		clear(f.Unfit)
		if f.DataInPlace == nil {
			f.HasDatabase[f.Layout.Data()] = false
		}
		f.Found.Blocked = nil
		for _, in := range f.Found.Installs {
			f.HasDatabase[in.DataDir] = in.DataDir != ""
		}
		if was.From != "" {
			f.HasDatabase[was.From], f.Sizes[was.From] = true, size(24)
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
func typedOptions(t *testing.T, f *Facts, text, found string) Options {
	t.Helper()
	f.HasTerminal = true // whoever types it is there
	if strings.Contains(text, aFolder) {
		tree := size(24)
		f.HasDatabase[found], f.Sizes[found] = true, tree
		if found == f.Layout.Data() {
			f.DataInPlace = &tree
		}
	}
	text = strings.NewReplacer("<data_folder>", found, "<address>", "192.0.2.20", "'", "", `"`, "").Replace(text)
	if _, version, ok := strings.Cut(text, "--version "); ok {
		f.Self = strings.TrimPrefix(strings.Fields(version)[0], "v")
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
	if !f.HasDatabase[o.From] {
		f.Found.Looked = append(slices.Clone(f.Found.Looked), o.From+" ("+hopsfind.FromFolder+"): no hops.db")
		return o
	}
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

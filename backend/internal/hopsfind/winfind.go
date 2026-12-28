package hopsfind

import (
	"errors"
	"strings"
)

// What Windows tells of its services and running programs, turned into a Job and the words of a command line. Nothing here
// asks Windows itself (winproc_windows.go and winjobs_windows.go do), so it is tested on every system.

// startAutomatic is the start type of a service that starts with the computer, at once or a little later ("delayed"), and startDisabled of
// one that can't be started at all.
const (
	startAutomatic = 2
	startDisabled  = 4
)

// winService is a service as Windows tells of it.
type winService struct {
	name    string
	line    string // its own start line
	account string
	start   uint32        // its start type
	pid     int           // 0 when it isn't running
	nssm    *nssmSettings // nil when it isn't NSSM's
	going   bool          // it was deleted, and goes once no window shows it any more
}

// nssmSettings is what NSSM starts for a service: it is a program that runs another as a service, as the guides up to 3.1.0
// have it for HOPS.
type nssmSettings struct {
	application, parameters string
	directory               string // "" when none is given
}

// errServiceGone: a service that was in the list is there no more.
var errServiceGone = errors.New("this service was removed")

// SettingsUnread is in the line about a service that wasn't read.
const SettingsUnread = "couldn't read its settings"

// jobsOf is what these services start, and what of them couldn't be read. read asks Windows about one, and nssm what NSSM has of it.
func jobsOf(names []string, systemDir string, isFile func(string) bool, read func(string) (winService, error), nssm func(string) (*nssmSettings, error)) (jobs []Job, unread []string) {
	for _, name := range names {
		s, err := read(name)
		if errors.Is(err, errServiceGone) {
			continue // it was removed just now
		}
		if err == nil && s.going && s.pid == 0 {
			continue // it was deleted: nothing can start it any more
		}
		known := err == nil
		if known { // with NSSM's settings unread, it is still the service that started what runs under it
			s.nssm, err = nssm(name)
		}
		if err != nil {
			unread = append(unread, Textf("service %s: "+SettingsUnread+" (%s)", name, ErrReason(err)))
		}
		if known {
			jobs = append(jobs, s.job(systemDir, isFile))
		}
	}
	return jobs, unread
}

// job is what a service starts. systemDir is the folder Windows starts a service in.
func (s winService) job(systemDir string, isFile func(string) bool) Job {
	j := Job{Name: s.name, Kind: SystemService, Dir: systemDir, User: s.account, Enabled: s.start == startAutomatic, TurnedOff: s.start == startDisabled, PID: s.pid}
	if s.nssm == nil {
		j.Program, j.Args = startLine(s.line, isFile)
		return j
	}
	j.Program, j.Args, j.Dir = withExe(s.nssm.application, isFile), commandWords(s.nssm.parameters), s.nssm.directory
	j.RunBy, _ = startLine(s.line, isFile)
	if j.Dir == "" { // NSSM then starts it in the program's own folder
		j.Dir = winFolder(j.Program)
	}
	return j
}

// nssmCommand is what a service of NSSM's starts, for the search that reset-password does.
func nssmCommand(service, program, parameters, dir string) ServiceCommand {
	return ServiceCommand{Name: service, Exe: program, Args: commandWords(parameters), Dir: dir}
}

// winFolder is the folder of a Windows path, "" when it names none.
func winFolder(path string) string {
	end := strings.LastIndexAny(path, `\/`)
	switch {
	case end < 0:
		return ""
	case strings.HasSuffix(path[:end], ":"): // the top of a disk
		end++
	}
	return path[:end]
}

// startLine is the program and the words of a service's start line. Without quote marks round it, a program with a space in
// its path is the first that is there of what the line could mean, as Windows takes it; when none is, it is taken to end at
// the first .exe.
func startLine(line string, isFile func(string) bool) (program string, args []string) {
	line = strings.Trim(line, " \t")
	if quoted, ok := strings.CutPrefix(line, `"`); ok {
		program, rest, _ := strings.Cut(quoted, `"`)
		return withExe(program, isFile), commandWords(rest)
	}
	firstWord, firstExe := 0, 0
	for i := 1; i <= len(line); i++ {
		if i < len(line) && line[i] != ' ' && line[i] != '\t' {
			continue
		}
		if p := withExe(line[:i], isFile); isFile(p) {
			return p, commandWords(line[i:])
		}
		if firstWord == 0 {
			firstWord = i
		}
		if firstExe == 0 && strings.HasSuffix(strings.ToLower(line[:i]), ".exe") {
			firstExe = i
		}
	}
	end := firstExe
	if end == 0 {
		end = firstWord
	}
	return line[:end], commandWords(line[end:])
}

// withExe is a program's path with the .exe that Windows adds to one written without it.
func withExe(program string, isFile func(string) bool) string {
	if name := program[strings.LastIndexAny(program, `\/`)+1:]; !strings.Contains(name, ".") && isFile(program+".exe") {
		return program + ".exe"
	}
	return program
}

// commandWords splits a command line into words as Windows programs do, and as HOPS, a Go program, reads its own: "..."
// keeps spaces, "" inside it is a quote mark, and a backslash only counts before a quote mark, where \\ is a backslash and
// \" a quote mark. So "C:\my data\" doesn't end where it seems to: the guide warns of it.
func commandWords(line string) []string {
	var words []string
	var word []byte
	inWord, quoted := false, false
	for i := 0; i < len(line); i++ {
		slashes := 0
		for i < len(line) && line[i] == '\\' {
			slashes++
			i++
		}
		if slashes > 0 {
			inWord = true
			if i < len(line) && line[i] == '"' {
				word = append(word, strings.Repeat(`\`, slashes/2)...)
				if slashes%2 == 1 {
					word = append(word, '"')
					continue
				}
			} else {
				word = append(word, strings.Repeat(`\`, slashes)...)
			}
			if i == len(line) {
				break
			}
		}
		switch c := line[i]; {
		case c == '"':
			if quoted && i+1 < len(line) && line[i+1] == '"' {
				word = append(word, '"')
				i++
			}
			inWord, quoted = true, !quoted
		case !quoted && (c == ' ' || c == '\t'):
			if inWord {
				words = append(words, string(word))
			}
			word, inWord = nil, false
		default:
			word, inWord = append(word, c), true
		}
	}
	if inWord {
		words = append(words, string(word))
	}
	return words
}

// partOfWindows reports whether a running program whose file Windows won't tell has none, by its name in Windows' list: a
// program is listed by its file's name (hops.exe), and what is part of Windows itself by a plain one (System, Registry).
func partOfWindows(name string) bool { return !strings.Contains(name, ".") }

package selfinstall

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// InstallCommand is the word that the admin types.
const InstallCommand = "install"

// Terminal is where the admin sits.
type Terminal interface {
	io.Writer
	// ReadLine is what is typed there, without the end of the line. io.EOF: nothing more will be.
	ReadLine() (string, error)
	// Forget drops what was typed there and not read yet: it can't be the answer to a question that is only shown now.
	Forget() error
}

// Command is `hops install`: it looks, shows, asks, and does the work.
type Command struct {
	Sys      Sys
	Search   hopsfind.Search // Exe is this program
	Layout   Layout
	Options  Options // From is a full path
	Version  string
	Address  string           // this computer's address on its network, "" if it isn't known
	Line     string           // this command as it was typed, for the administrator to type (System.Typed)
	Terminal Terminal         // nil: there is none, and nobody to ask
	Out      io.Writer        // where everything goes when there is no terminal
	Signals  <-chan os.Signal // those of Watched

	noSudo  bool       // this computer hasn't got it, and this is root
	writing sync.Mutex // the work writes, and Ctrl+C does meanwhile
	tail    string     // how what was printed ends
	gone    bool       // what is printed can't be seen any more
	log     *os.File   // nil until the work begins
	notes   []string   // for the log, from before it was there
}

// Watched are the signals that Command.Signals has to get: Ctrl+C, being told to end, and 2 ways to see that the window or the
// connection is gone. None of them may end this program by itself. On Windows it is only Ctrl+C: when its window is closed, Windows ends
// a program within seconds whatever it does, which is no time to put anything back. So that is left to be like a power cut.
func Watched() []os.Signal { return watched(ThisSystem()) }

func watched(on System) []os.Signal {
	if on == Windows {
		return []os.Signal{os.Interrupt}
	}
	return []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGPIPE}
}

func isStop(s os.Signal) bool { return s == os.Interrupt || s == syscall.SIGTERM }

// The exit codes.
const (
	exitOK      = 0   // HOPS runs as planned, or there was nothing to do
	exitNot     = 1   // it was refused, answered with no, or it failed; 2 is for a mistyped command
	exitStopped = 130 // Ctrl+C before any work was begun, as every shell has it
)

// Run does the whole command, and gives its exit code.
func (c *Command) Run() int {
	if !c.Sys.Root() {
		c.print(c.notRoot())
		return exitNot
	}
	c.noSudo = !c.Sys.Sudo()
	if old, err := os.Open(c.Layout.LogFile()); err == nil {
		err = lockFile(old)
		_ = old.Close() // it was only looked at
		if errors.Is(err, errLocked) {
			c.screen(c.stillRunning())
			return exitNot
		}
	}
	for {
		plan, facts, exit := c.settleOn()
		if plan == nil {
			return exit
		}
		if err := c.startLog(facts, *plan); err != nil {
			c.screen(c.noLog(err))
			return exitNot
		}
		out, stopped := c.work(*plan, facts)
		c.screen(out.Text)
		switch {
		case out.OK:
			return exitOK
		case !out.Again:
			return exitNot
		case stopped:
			c.screen(c.stoppedAfter())
			return exitNot
		}
		c.Options.Pick = 0 // the list may be another
	}
}

// sudoToType is sudo in a line to type. In a sentence it has a comma or a colon after it.
var sudoToType = regexp.MustCompile(`(?m)(^|[ \t])sudo(?: |(\n))`)

// withoutSudo is a screen for a computer that has no sudo, as many containers haven't: whoever reads it there is root already.
func withoutSudo(text string) string { return sudoToType.ReplaceAllString(text, "$1$2") }

// print writes to the terminal, and to the log once there is one. A terminal that is gone doesn't stop the work.
func (c *Command) print(text string) {
	c.writing.Lock()
	defer c.writing.Unlock()
	if c.noSudo {
		text = withoutSudo(text)
	}
	to := c.Out
	if c.Terminal != nil {
		to = c.Terminal
	}
	c.tail = (c.tail + text)[max(0, len(c.tail)+len(text)-2):]
	if c.log != nil {
		if _, err := c.log.WriteString(text); err != nil {
			text += "This couldn't be written in the log " + c.Layout.LogFile() + ": " + why(err) + "\n"
		}
	}
	if _, err := io.WriteString(to, text); err != nil {
		c.gone = true
	}
}

// Note is for the log only.
func (c *Command) Note(text string) {
	c.writing.Lock()
	defer c.writing.Unlock()
	if c.log == nil {
		c.notes = append(c.notes, text)
		return
	}
	_, _ = c.log.WriteString("(" + text + ")\n") // the next line that is shown says it when the log can't be written
}

var nothingWas = regexp.MustCompile(`Nothing(\s+)was(\s+)changed\.`)

// screen prints a text with an empty line before it, unless it is the first.
func (c *Command) screen(text string) {
	if c.log != nil { // after a data folder was made complete
		text = nothingWas.ReplaceAllString(text, "Nothing more${1}was${2}changed.")
	}
	switch {
	case c.tail == "" || c.tail == "\n\n":
	case strings.HasSuffix(c.tail, "\n"):
		text = "\n" + text
	default:
		text = "\n\n" + text
	}
	c.print(text)
}

// left is how the command ends on a signal while no work goes on.
func (c *Command) left(s os.Signal) int {
	if !isStop(s) {
		return exitNot // nobody can see it any more
	}
	c.screen("Stopped. Nothing was changed.\n")
	if c.log != nil {
		return exitNot
	}
	return exitStopped
}

// settleOn looks at this computer, shows what will be done, and asks. nil: nothing is to be done, and the command ends with exit.
func (c *Command) settleOn() (p *Plan, facts Facts, exit int) {
	facts, s, err := c.look()
	switch {
	case s != nil:
		return nil, facts, c.left(s)
	case err != nil:
		c.screen(cantLook(err, c.again()))
		return nil, facts, exitNot
	}
	for {
		plan := c.trusted(Decide(facts, c.Options))
		if plan.Question == "" {
			c.screen(planText(plan))
			switch {
			case plan.Action == Nothing:
				return nil, facts, exitOK
			case plan.Action == Refuse || c.gone:
				return nil, facts, exitNot
			}
			return &plan, facts, exitOK
		}
		answer, s, err := c.ask(planText(plan))
		if s != nil {
			return nil, facts, c.left(s)
		}
		answer = strings.ToLower(strings.TrimSpace(answer))
		switch n, notNumber := strconv.Atoi(answer); {
		case err != nil:
			c.screen(c.notChanged("There was no answer. Nothing was changed.", plan.Old))
			return nil, facts, exitNot
		case plan.Action == Choose && answer != "" && answer != "q":
			if c.Options.Pick = n; notNumber != nil || n == 0 {
				c.Options.Pick = -1 // which is in no list
			}
			continue
		case answer != "y" && answer != "yes":
			c.screen(c.notChanged("Nothing was changed.", plan.Old))
			return nil, facts, exitNot
		}
		return &plan, facts, exitOK
	}
}

// look gathers the facts. That can take long, on a disk that doesn't answer say. So Ctrl+C is answered at once, and then only waits
// until the copy of somebody's settings that may have been made is removed; pressed again, it doesn't.
func (c *Command) look() (facts Facts, s os.Signal, err error) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		facts, err = Gather(c.Sys, c.Search, c.Layout, c.Options, c.Version)
	}()
	select {
	case <-done:
		facts.HasTerminal = c.Terminal != nil
		return facts, nil, err
	case s := <-c.Signals:
		if isStop(s) {
			c.print("\n")
		}
		select {
		case <-done:
		case <-c.Signals:
		}
		return Facts{}, s, nil
	}
}

// ask shows a question, and waits for a line from the terminal or for a signal.
func (c *Command) ask(question string) (string, os.Signal, error) {
	err := c.Terminal.Forget()
	c.screen(question)
	if err != nil {
		return "", nil, err
	}
	type typedLine struct {
		text string
		err  error
	}
	read := make(chan typedLine, 1)
	go func() {
		text, err := c.Terminal.ReadLine()
		read <- typedLine{text, err}
	}()
	select {
	case t := <-read:
		if t.err == nil {
			c.tail = "\n" // which the admin typed
		}
		return t.text, nil, t.err
	case s := <-c.Signals:
		return "", s, nil
	}
}

// ---- the work ----

// errLocked: another run of this command has the log.
var errLocked = errors.New("the work of another run goes on")

// startLog begins a new log, and keeps the one before. The log is also what keeps 2 runs apart: it is locked until this program
// ends, however it does.
func (c *Command) startLog(facts Facts, p Plan) error {
	if c.log != nil {
		return nil
	}
	file := c.Layout.LogFile()
	if c.Layout.On != Linux { // which always has /var/log
		if err := makeLogFolder(filepath.Dir(file)); err != nil {
			return couldnt("make the folder", filepath.Dir(file), err)
		}
	}
	before, err := openLog(file)
	if err == nil {
		defer func() { _ = before.Close() }() // it was only read
		if err = lockFile(before); err == nil {
			err = rename(file, file+".1")
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	log, err := do.Create(file)
	if err != nil {
		return couldnt("make the file", file, err)
	}
	if c.Layout.On == Mac { // where people read logs in Console, without being root
		if err := chmod(file, 0o644); err != nil {
			_ = log.Close() // it has nothing in it
			return err
		}
	}
	begins := string(moment(c.Sys.Now())) + ": HOPS " + c.Version + ", " + string(p.Action) + "\n"
	for _, n := range append(c.notes, facts.Unknown...) {
		begins += "(" + n + ")\n"
	}
	if err = lockFile(log); err == nil {
		_, err = log.WriteString(begins)
	}
	if err != nil {
		_ = log.Close() // it has nothing in it
		return couldnt("write", file, err)
	}
	c.log = log
	c.screen(c.begins(p))
	return nil
}

// work does the plan. Once it has begun, Ctrl+C means that everything is put back, and a window that is gone means nothing.
func (c *Command) work(p Plan, facts Facts) (out Outcome, stopped bool) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	works := atomic.Bool{}
	ended, watched := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(watched)
		for {
			select {
			case <-ended:
				return
			case s := <-c.Signals:
				switch {
				case !isStop(s) || stopped:
				case works.Load():
					c.print(c.worksAlready())
					stopped = true
				default:
					stop() // before the words, as HOPS may answer while they are written
					c.print("\nStopping. Everything is put back first, and pressing Ctrl+C again doesn't cut that short.\n")
					stopped = true
				}
			}
		}
	}()
	data := c.Layout.Data()
	if p.Old != nil {
		data = p.Old.DataDir
	}
	out = Run(ctx, c.Sys, c.Layout, p, With{Program: c.Search.Exe, Version: c.Version, FromVersion: facts.Versions[data], Ports: facts.portsOf(data),
		Address: c.Address, Options: c.Options, Works: func() { works.Store(true) }}, func(line string) { c.print(line + "\n") })
	close(ended)
	<-watched
	return out, stopped
}

// ---- the words ----

// planText is what the admin sees of a plan. A question is left on its line, for the answer.
func planText(p Plan) string {
	text := p.Screen
	for _, last := range []string{p.Refusal, p.Question} {
		if last == "" {
			continue
		}
		if text != "" {
			text += "\n"
		}
		text += strings.TrimSuffix(last, "\n") + "\n"
	}
	if p.Question != "" {
		return strings.TrimSuffix(text, "\n") + " "
	}
	return text
}

func (c *Command) again() line {
	return (&decider{Facts: Facts{Layout: c.Layout}, o: c.Options}).again()
}

// notRoot has the line as it was typed, for an administrator.
func (c *Command) notRoot() string {
	var p page
	p.say("This command changes the whole computer, so it needs the rights of an administrator. Nothing was changed. %s", c.Layout.On.words().asAdministrator())
	p.run(c.Line)
	return p.done()
}

// NoComputer is for an error of OS: what to do on a computer that this command isn't for. It doesn't say where this program is:
// install.sh has downloaded it, and removes it again.
func NoComputer(err error) string {
	var p page
	switch {
	case errors.Is(err, ErrNotCovered):
		p.say("This command can't install HOPS on this kind of computer. Nothing was changed.")
		p.gap()
		p.say("The guide says how to put HOPS on this computer:")
		p.run(guide)
	case errors.Is(err, ErrNoSystemd):
		p.say("This computer doesn't use systemd, which is what starts HOPS with the computer, so HOPS can't be installed here by this command. Nothing was changed.")
		p.gap()
		p.say("You can still run HOPS by hand, or in Docker. Installation & Deployment: the details has the steps:")
		p.run(guideDetails)
		p.say("To install HOPS here, follow those under Binary download or under Docker. To upgrade a HOPS that you start yourself, follow Steps for Linux without systemd, under Upgrading.")
	default:
		p.say("This command couldn't find out what it needs to know of this computer. Nothing was changed.")
		p.under("%s", reason(err))
		p.gap()
		p.say("The guide says how to put HOPS on this computer by hand:")
		p.run(guideDetails)
	}
	return p.done()
}

// NoTerminal is for an error of OpenTerminal.
func NoTerminal(err error) string {
	var p page
	p.say("This command couldn't open the window that it was typed in, so it can't ask you anything there.")
	p.under("%s", reason(err))
	p.say("It goes on as if nobody is there: what needs a yes from you isn't done.")
	return p.done() + "\n"
}

func cantLook(err error, again line) string {
	var p page
	if busy := (*updating)(nil); errors.As(err, &busy) {
		p.say("The HOPS in %s is updating its data now, and mustn't be stopped halfway. Nothing was changed.", busy.folder)
		p.tryAgain("That can take several minutes on a small computer. When your dashboards open again, type:", again)
		return p.done()
	}
	p.say("This command couldn't find out enough about this computer to go on. Nothing was changed.")
	p.under("%s", reason(err))
	p.tryAgain("Once that is put right, type this to try again:", again)
	return p.done()
}

// notChanged also says it when HOPS's own service is off for good, as a window that was closed in the middle leaves it: old is the HOPS that
// was found, nil if none.
func (c *Command) notChanged(first prose, old *hopsfind.Install) string {
	var p page
	again := prose("To run this command again, type:")
	if old != nil && c.Layout.isService(old) && old.PID == 0 && !old.Enabled {
		p.put("", first+" Your HOPS was off already, and it won't start with this computer either. To start it, now and whenever this computer starts, type:")
		p.runLines(c.Layout.On.words().service(bootOnNow, c.Layout.On.bareService(old)))
		p.put("", again)
	} else {
		p.put("", first+" "+again)
	}
	p.run(c.again().String())
	return p.done()
}

// noLog: the work isn't begun without one.
func (c *Command) noLog(err error) string {
	if errors.Is(err, errLocked) {
		return c.stillRunning()
	}
	var p page
	p.say("HOPS %s wasn't installed. Nothing was changed. This command writes down what it does, and couldn't begin to:", c.Version)
	if not := (*notTrusted)(nil); errors.As(err, &not) {
		p.under("%s", reason(not))
		not.steps(&p, c.again().String())
		return p.done()
	}
	p.under("%s", reason(err))
	p.tryAgain("Once that is put right, type this to try again:", c.again())
	return p.done()
}

// begins has the line for a computer that goes off in the middle. An old HOPS that was started by hand isn't found after that, so there the line leads
// to its data; see work.again. Windows's words have that case in them.
func (c *Command) begins(p Plan) string {
	var on page
	const ifOff prose = "If this computer goes off or restarts before the end, type "
	if old := p.Old; c.Layout.On != Windows && p.Action != FinishCopy && old != nil && old.Kind == hopsfind.ByHand && old.PID != 0 {
		d := &decider{Facts: Facts{Layout: c.Layout}, o: c.Options}
		on.put("", c.Layout.On.words().begins(c.Layout.LogFile(), ""))
		on.gap()
		on.say("%sthis, as a HOPS that you start yourself is only found while it runs:", ifOff)
		on.run(d.from(old.DataDir, old).String())
		d.hostKept(&on, old)
	} else {
		on.put("", c.Layout.On.words().begins(c.Layout.LogFile(), ifOff+"the same command again. "))
	}
	return on.done() + "\n"
}

// worksAlready answers a Ctrl+C that comes after the new HOPS has passed its check.
func (c *Command) worksAlready() string {
	var p page
	p.say("HOPS %s is installed and running already, so there is nothing to stop: this only tidies up, and then ends.", c.Version)
	return "\n" + p.done()
}

func (c *Command) stillRunning() string {
	var p page
	p.say("%s So this time, nothing was changed.", c.Layout.On.words().still())
	p.gap()
	p.say("To see how far it is, type this. Ctrl+C then only ends the watching:")
	p.runLines(c.Layout.On.words().follow(c.Layout.LogFile()))
	p.tryAgain("Its last lines say how it ended. If HOPS isn't installed then, they also say what to type to try again. If they don't, type this:", c.again())
	return p.done()
}

// stoppedAfter is for a Ctrl+C while a data folder was made complete.
func (c *Command) stoppedAfter() string {
	var p page
	p.say("Stopped, as you asked, before anything else was begun.")
	p.tryAgain("To install or upgrade HOPS after all, type:", c.again())
	return p.done()
}

// ZoneOfThisComputer has every time on the screens in this computer's own time zone, as no HOPS is there yet to say another.
func ZoneOfThisComputer() { hopstime.Apply("") }

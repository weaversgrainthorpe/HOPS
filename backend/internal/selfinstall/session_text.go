package selfinstall

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// The words of `hops install` around the work: before it can begin, while it goes on, and when it didn't say how it ended. What
// was found is in text.go, and how a run ended in run_text.go.

// unitLog shows what systemd kept of the unit.
const unitLog = "sudo journalctl -u " + workName + " -n 50"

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

func (f *Front) again() line { return (&decider{o: f.Options}).again() }

// tryAgain ends a screen after which the command can simply be run again.
func tryAgain(p *page, first prose, l line) {
	p.gap()
	p.put("", first)
	p.run(l.String())
}

// ---- it can't begin ----

// notRoot has the line as it was typed, with sudo.
func notRoot(typed string) string {
	var p page
	p.say("This command changes the whole computer, so it needs the rights of an administrator. Nothing was changed. Type:")
	p.run(typed)
	return p.done()
}

// NoComputer is for an error of OS: what to do on a computer that this command isn't for. program is this one.
func NoComputer(err error, program string) string {
	var p page
	switch {
	case errors.Is(err, ErrNotCovered):
		p.say("This command installs HOPS on Linux only. Nothing was changed.")
		p.gap()
		p.say("The guide says how to put HOPS on this computer:")
		p.run(guide)
	case errors.Is(err, ErrNoSystemd):
		p.say("This computer doesn't use systemd, which is what starts HOPS with the computer, so HOPS can't be installed here by this command. Nothing was changed.")
		p.gap()
		p.say("You can still run HOPS by hand. It then runs until you stop it with Ctrl+C or close the window, and keeps its data in the folder data beside the program. Type:")
		p.run(hopsfind.ShellQuote(program))
		p.gap()
		p.say("The guide has the other ways to run HOPS, in a container for example:")
		p.run(guide)
	default:
		p.say("This command couldn't find out what it needs to know of this computer. Nothing was changed.")
		p.under("%s", reason(err))
		p.gap()
		p.say("The guide says how to put HOPS on this computer by hand:")
		p.run(guide)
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

func (f *Front) cantLook(err error) string { return cantLook(err, f.again()) }

func cantLook(err error, again line) string {
	var p page
	if busy := (*updating)(nil); errors.As(err, &busy) {
		p.say("The HOPS in %s is updating its data now, and mustn't be stopped halfway. Nothing was changed.", busy.folder)
		p.gap()
		p.say("That can take several minutes on a small computer. When your dashboards open again, type:")
		p.run(again.String())
		return p.done()
	}
	p.say("This command couldn't find out enough about this computer to go on. Nothing was changed.")
	p.under("%s", reason(err))
	tryAgain(&p, "Once that is put right, type this to try again:", again)
	return p.done()
}

func (f *Front) notStarted(err error) string {
	var p page
	no, none := (*noPrograms)(nil), (*noFolder)(nil)
	switch {
	case errors.As(err, &no):
		p.say("HOPS can't be installed yet, because no program can be started from the disk that %s is on: that disk is mounted with the option noexec. Nothing was changed.", no.dir)
		p.gap()
		disk := no.dir
		if mounts, err := mountsIn(f.Search.ProcDir); err == nil {
			if real, err := resolve(no.dir); err == nil && mountOf(mounts, real) != "" {
				disk = mountOf(mounts, real)
			}
		}
		p.steps(
			step{prose("Let programs run from it, until this computer starts again:"), typed("sudo mount -o remount,exec " + hopsfind.ShellQuote(disk))},
			step{words("Keep it so. Open the list of disks, take the word noexec out of the line that has %s in it, and save it:", disk), typed("sudoedit /etc/fstab")},
			step{prose("Run this command again:"), typed(f.again().String())})
		return p.done()
	case errors.As(err, &none):
		p.say("HOPS can't be installed yet. Nothing was changed. This command only starts a program as root from a folder that nobody else can change, and there is none:")
		for _, why := range none.why {
			p.under("%s", capital(prose(hopsfind.Shown(why))))
		}
		p.gap()
		p.say("To close such a folder to the others, make it root's and take away their right to change it. For %s, type these lines, one at a time:", filepath.Dir(f.Layout.ProgramDir()))
		dir := hopsfind.ShellQuote(filepath.Dir(f.Layout.ProgramDir()))
		p.run("sudo chown root:root " + dir)
		p.run("sudo chmod go-w " + dir)
	default:
		p.say("The work couldn't be started. Nothing was changed.")
		p.under("%s", reason(err))
	}
	tryAgain(&p, "Once that is put right, type this to try again:", f.again())
	return p.done()
}

func notByHand() string {
	var p page
	p.say("hops %s is a part of hops %s, which starts it by itself. Nothing was changed. To install or upgrade HOPS, type:", WorkCommand, InstallCommand)
	p.run(line{}.String())
	return p.done()
}

// ---- the answers ----

func (f *Front) notChanged(noAnswer bool) string {
	var p page
	if noAnswer {
		p.say("There was no answer. Nothing was changed.")
	} else {
		p.say("Nothing was changed.")
	}
	p.say("To run this command again, type:")
	p.run(f.again().String())
	return p.done()
}

func changedSince(again line) string {
	var p page
	p.say("Something on this computer changed after you were asked, so what you said yes to is no longer what would happen. Nothing was changed.")
	tryAgain(&p, "To see how it is now, and be asked again, type:", again)
	return p.done()
}

func stoppedBefore(again line) string {
	var p page
	p.say("Stopped, as you asked. Nothing was changed.")
	tryAgain(&p, "To run this command again, type:", again)
	return p.done()
}

// stoppedAfter is for a Ctrl+C while something was still finished: the lines before it say how HOPS is now.
func stoppedAfter(again line) string {
	var p page
	p.say("Stopped, as you asked, before anything new was begun.")
	tryAgain(&p, "To install or upgrade HOPS after all, type:", again)
	return p.done()
}

// ---- while it goes on ----

func notKnownYet() string {
	var p page
	p.say("systemd, which runs the work, is slow to answer, so it isn't known yet whether the work has begun. This waits for it.")
	return p.done() + "\n"
}

func goesOn() string {
	var p page
	p.say("The work has begun. It goes on by itself when this window is closed or the connection is lost. To stop it, press Ctrl+C.")
	return p.done() + "\n"
}

func alreadyRunning() string {
	var p page
	p.say("This command is already running on this computer: it was started in another window, or before a connection was lost. This is how far it is. To stop it, press Ctrl+C.")
	return p.done() + "\n"
}

func askedElsewhere(question string) string {
	var p page
	p.say("It now waits for the answer to this question, in the window where it was started:")
	for text := range strings.SplitSeq(question, "\n") {
		p.WriteString(strings.TrimRight("  "+text, " ") + "\n")
	}
	p.gap()
	p.say("If that window is gone, press Ctrl+C here to stop it. Then run this command again, and you are asked in this window.")
	return p.done()
}

func answerLost(err error) string {
	var p page
	p.say("Your answer didn't arrive, so it counts as no answer.")
	p.under("%s", reason(err))
	return p.done()
}

func cantStop(err error) string {
	var p page
	p.say("It couldn't be stopped from here, so it goes on.")
	p.under("%s", reason(err))
	p.say("To end it at once, open another terminal window on this computer and type the line below. What it has done by then stays until this command is run again, which puts it right.")
	p.run("sudo systemctl stop " + workName)
	return p.done()
}

func cantReadLog(err error, file string) string {
	var p page
	p.say("How far it is couldn't be read. The work goes on, and this waits until it has ended.")
	p.under("%s", reason(err))
	p.say("To look yourself, open another terminal window on this computer and type:")
	p.run("sudo tail " + hopsfind.ShellQuote(file))
	return p.done()
}

func (f *Front) cantFollow(err error) string {
	var p page
	p.say("systemd, which runs the work, hasn't answered for 1 minute, and the work has said nothing either. So how far it is can't be seen from here. It may be going on.")
	p.under("%s", reason(err))
	tryAgain(&p, "Wait a few minutes, and then type this. It shows how far it is, or how it ended:", f.again())
	return p.done()
}

// ---- when nobody looked ----

// lost is for a unit that is gone and didn't say how it went.
func (w *follower) lost() string {
	var p page
	if t := w.trouble; t != nil {
		if t.Log {
			p.say("HOPS %s wasn't installed. Nothing was changed. Nothing is begun without a log to write in, and that couldn't be made:", w.Version)
		} else {
			p.say("HOPS %s wasn't installed. Nothing was changed. The work ended before it had done anything, because of this:", w.Version)
		}
		p.under("%s", reason(errors.New(t.Why)))
		tryAgain(&p, "Once that is put right, type this to try again:", w.again())
		return p.done()
	}
	if !w.logged && w.unreadable == nil && w.mine != nil && w.mine.err != nil {
		return w.notStarted(w.mine.err)
	}
	record, err := w.Layout.ReadRecord()
	switch {
	case w.unreadable != nil:
		p.say("The work has ended, but how it went couldn't be read.")
	case !w.logged && err == nil && record == nil:
		p.say("The work was ended before it had done anything. Nothing was changed.")
	case w.last != endedAtOnce:
		p.say("The work ended without saying how it went. It may have been stopped from outside, this computer may have run out of memory, or the disk with /var/log may be full.")
	}
	switch {
	case err != nil:
		p.say("What it wrote down about how far it got can't be read. Run the command again, and it says what to do about that.")
	case record != nil:
		p.say("It wasn't finished. How far it got is written down, so nothing is lost: run the command again, and it goes on from there or puts everything back.")
	case w.logged || w.unreadable != nil:
		p.say("It left no note of anything that is half done. Run the command again, and it says how this computer is now.")
	}
	tryAgain(&p, "To run it again, type:", w.again())
	p.gap()
	p.say("To see what systemd kept of it, which can be its last lines, type:")
	p.run(unitLog)
	return p.done()
}

func lastRunEnded(at time.Time) string {
	var p page
	p.say("The last run of this command ended on %s. This is what it said:", moment(at))
	return p.done()
}

func lastNotReadable(err error, file string) string {
	var p page
	p.say("How the last run of this command ended couldn't be read. This run goes by how the computer is now, so you don't need that.")
	p.under("%s", reason(err))
	p.say("If you want to look yourself, type:")
	p.run("sudo ls -l " + hopsfind.ShellQuote(file))
	return p.done()
}

func shownTwice(err error) string {
	var p page
	p.say("Couldn't note that you have seen this, so the next run of this command shows it once more. That does no harm.")
	p.under("%s", reason(err))
	return p.done()
}

func leftoverStays(err error) string {
	var p page
	p.say("A folder that this command had made for itself couldn't be removed. It does no harm, and the next run of this command tries again.")
	p.under("%s", reason(err))
	return p.done()
}

func (f *Front) tooOften() string {
	var p page
	p.say("This command has now tried %d times to put right what an earlier run left, and it still isn't. So it stops here. The lines above say how HOPS is now.", mostTries)
	p.gap()
	p.say("To see all that was done and why, type:")
	p.run("sudo cat " + hopsfind.ShellQuote(f.Layout.LogFile()))
	p.gap()
	p.say("If you can't find what is wrong, ask here, and add what that shows. Take out what is private first:")
	p.run(questions)
	return p.done()
}

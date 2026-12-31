package selfinstall

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// unixWords is what Linux and a Mac have in common: the same install.sh, sudo, and a shell. A method of it that needs one of the
// system's own words can't be here: it would get none.
type unixWords struct{}

// sudo is a line for the administrator, each word quoted where the shell needs it.
func sudo(words ...string) typed {
	quoted := make([]string, len(words))
	for i, one := range words {
		quoted[i] = hopsfind.ShellQuote(one)
	}
	return typed("sudo " + strings.Join(quoted, " "))
}

func (unixWords) command(l line) string { return l.piped("sudo bash") }

// piped is the line that gives install.sh to a shell.
func (l line) piped(shell string) string {
	from := l.address("install.sh")
	if l.url != "" || l.version != "" {
		from = hopsfind.ShellQuote(from)
	}
	options := l.options(hopsfind.ShellQuote, `"`)
	if options != "" {
		options = " -s --" + options
	}
	return "curl -fsSL " + from + " | " + shell + options
}

func (unixWords) program(path string, args ...string) string {
	return string(sudo(append([]string{path}, args...)...))
}

func (unixWords) asAdministrator() prose { return "Type:" }
func (unixWords) window() prose {
	return "open a terminal on this computer, or connect to it with SSH,"
}

func (unixWords) another() string { return "open another terminal window on this computer" }

func (unixWords) kill(pid int) typed { return sudo("kill", fmt.Sprint(pid)) }
func (w unixWords) stopByHand(stop prose, pid int) step {
	return step{stop + ". Press Ctrl+C in the window it was started in, or type:", w.kill(pid)}
}
func (w unixWords) howToStop(pid int) string { return "type: " + string(w.kill(pid)) }
func (unixWords) stillThere(*hopsfind.Install) string {
	return ". It may be finishing a backup. Wait a few minutes, then run this command again"
}
func (unixWords) stopping(old prose, _ *hopsfind.Install) prose { return words("Stopping %s.", old) }
func (unixWords) willStop(_ *hopsfind.Install, back int) prose {
	return words("Stop HOPS. Your dashboards can't be opened until step %d is done.", back)
}
func (unixWords) systemLog() prose           { return "" }
func (unixWords) accountMade(l Layout) prose { return words("the account %s", l.Account()) }
func (unixWords) starts() prose              { return "a line in cron" }
func (unixWords) starters() string           { return "a cron job, a script or another service" }

// copyOf makes the folder first: cp would put the copy inside one that is there already.
func (unixWords) copyOf(from, to string) typed {
	return sudo("mkdir", "-m", "700", to) + " && " + sudo("cp", "-a", from+"/.", to+"/")
}
func (unixWords) remove(path string) typed               { return sudo("rm", path) }
func (unixWords) removeProgram(path string) typed        { return sudo("rm", "-f", path) }
func (unixWords) programBack(kept, program string) typed { return sudo("mv", kept, program) }
func (unixWords) into(folder string, files []string) typed {
	return sudo(append(append([]string{"mv"}, files...), folder)...)
}
func (w unixWords) intoNew(folder string, files []string) typed {
	return sudo("mkdir", "-m", "700", folder) + " && " + w.into(folder, files)
}

// inPlaceOf asks first whether the copy is there: cp would put the next one inside it. It asks as root, as others may not see into the folder.
func (unixWords) inPlaceOf(link, target string) typed {
	copied := link + ".copy"
	return "if " + sudo("test", "-e", copied) + "; then echo " + typed(hopsfind.ShellQuote(notCopied+copied)) + "; else " +
		sudo("cp", "-a", target, copied) + " && " + sudo("rm", link) + " && " + sudo("mv", copied, link) + "; fi"
}
func (unixWords) removeCopy(link string) typed { return sudo("rm", "-r", link+".copy") }

// The slash after a folder has the lines do for a link to a folder too.
func (unixWords) giveBack(data string, o *Owners) []typed {
	return []typed{sudo("chown", "-R", fmt.Sprintf("%d:%d", o.UID, o.GID), data+"/"), sudo("chmod", fmt.Sprintf("%o", o.Mode.Perm()), data)}
}
func (unixWords) list(file string) typed   { return sudo("ls", "-l", file) }
func (unixWords) read(file string) typed   { return sudo("cat", file) }
func (unixWords) follow(file string) typed { return sudo("tail", "-f", file) }
func (unixWords) room() typed              { return "df -h" }

func (unixWords) toStart(user string) prose {
	if user == "" {
		return "To start it, type:"
	}
	return words("%s type:", toStartAs(user))
}

// toStartAs is how to become the account that a HOPS is started by hand as, up to what is typed then. Root most often has no password, so nobody
// can sign in as root.
func toStartAs(user string) prose {
	if user == rootAccount {
		return words("To start it, type %s and press Enter, then", "sudo -i")
	}
	return words("To start it, sign in as %s and", user)
}

func (unixWords) startLine(old *hopsfind.Install) string {
	all := []string{hopsfind.ShellQuote(old.Program)}
	for _, a := range old.Args {
		all = append(all, hopsfind.ShellQuote(a))
	}
	start := strings.Join(all, " ")
	if old.Dir != "" {
		start = "cd " + hopsfind.ShellQuote(old.Dir) + " && " + start
	}
	return start
}

func (unixWords) begins(log string, ifOff prose) prose {
	return words("The work begins. If this window is closed or the connection is lost, it goes on to its end. To stop it and have everything put back, press Ctrl+C. "+
		"%sAll that is shown here is also written in %s", ifOff, log)
}
func (unixWords) still() prose {
	return "This command is still running from before: it goes on when its window is closed or the connection is lost."
}

// aside is a file's new name when it makes way by hand.
func aside(file string) typed { return sudo("mv", "-i", file, file+".old") }

// inFolderOf is a file beside another.
func inFolderOf(file, name string) string { return filepath.Join(filepath.Dir(file), name) }

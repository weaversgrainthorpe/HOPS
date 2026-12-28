//go:build !windows

package selfinstall

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// foreign are the words of a line that can't be typed on a system.
var foreign = map[System]*regexp.Regexp{
	Mac:     regexp.MustCompile(`systemctl|journalctl|systemd|hostname -I|dmesg|cron|-printf|mv -t|mv -T|--max-depth|userdel|\bss -|no_root_squash|/srv/hops/data\. Keep|irm |PowerShell`),
	Windows: regexp.MustCompile(`systemctl|journalctl|systemd|hostname -I|dmesg|cron|launchctl|\bsudo\b|\bcurl\b|\bbash\b|SSH|\bdf -h|&& |no_root_squash|/srv/hops/data\. Keep`),
}

// linuxOnly are the decisions about what only Linux has: a container, cron, a service of an account, a service file elsewhere.
var linuxOnly = regexp.MustCompile(`container|cron|elsewhere|account`)

// Every screen of a decision, as a Mac or Windows would show it for the same things found, has only what can be typed there.
func TestDecide_OtherSystemsWords(t *testing.T) {
	inLondon(t)
	for on, bad := range foreign {
		seen := 0
		for _, c := range decisions() {
			if linuxOnly.MatchString(c.name) {
				continue
			}
			c.facts.Layout.On = on
			text := shown(Decide(c.facts, c.o))
			if found := bad.FindString(text); found != "" {
				t.Errorf("system %d, %s: %q in\n%s", on, c.name, found, text)
			}
			seen++
		}
		if seen < 90 {
			t.Errorf("only %d screens were looked at", seen)
		}
	}
}

// The same for the last lines of a run: it works, it was undone, and it couldn't be undone, when each step has to be put back by hand.
func TestRun_OtherSystemsWords(t *testing.T) {
	inLondon(t)
	broken := errors.New("it is broken")
	for on, bad := range foreign {
		l := Layout{Root: t.TempDir(), On: on}
		old := hopsfind.Install{Program: l.Program(), DataDir: l.Data(), Service: l.Service(), File: l.Unit(), Kind: hopsfind.SystemService, Enabled: true, PID: 903, User: "sam"}
		w := &work{sys: &trialClock{}, l: l, p: Plan{Action: UpgradeInPlace}, with: With{Version: "3.2.1", FromVersion: "3.2.0", Ports: []int{9000}}, old: old, data: l.Data(),
			wasRunning: true, wasEnabled: true, unitWas: unitWasMoved, programWas: true, changed: true, dataWas: true, owners: &Owners{UID: 501, GID: 20, Mode: 0o750},
			made: Made{Account: on == Mac}}
		w.at = w.sys.Now()
		for _, file := range []string{l.Unit(), w.keptUnit(), w.keptProgram(), l.Program(), l.FailedLog(), filepath.Join(l.Data(), database), filepath.Join(w.copied(), database)} {
			must(t, os.MkdirAll(filepath.Dir(file), 0o755))
			must(t, os.WriteFile(file, nil, 0o600))
		}
		all := &undone{failed: map[string]error{}}
		for _, s := range jobs() {
			all.failed[s.name] = broken
		}
		undone := &undone{failed: map[string]error{}, silent: broken}
		screens := []string{w.notUndone(broken, all), w.worked(nil), w.failed(&NotReady{text: "it is silent"}, undone)}
		if steps := strings.Count(screens[0], "Put it back:"); steps != 2 {
			t.Errorf("system %d: the program and the service aren't both put back:\n%s", on, screens[0])
		}
		w.old = hopsfind.Install{Program: l.at("/hops/hops"), Args: []string{"--data", "my data"}, DataDir: l.at("/hops/my data"), Kind: hopsfind.ByHand, PID: 903, User: "sam"}
		w.p.Action, undone.byHand = Move, true
		w.sys = &startsAgain{}
		again := w.lookAgain(t.Context()) // something started it while its data was copied
		c := &Command{Layout: l}
		screens = append(screens, w.failed(broken, undone), w.worked(nil), again.Error(), w.failed(again, undone), c.begins(Plan{}), c.stillRunning(), c.noLog(broken))
		for _, text := range screens {
			if found := bad.FindString(text); found != "" {
				t.Errorf("system %d: %q in\n%s", on, found, text)
			}
			if strings.Contains(text, "type:\n\n") || strings.Contains(text, "       \n") {
				t.Errorf("system %d: there is nothing to type in\n%s", on, text)
			}
		}
	}
}

// startsAgain is a computer on which something else starts HOPS again.
type startsAgain struct{ trialClock }

func (*startsAgain) Stop(old hopsfind.Install) error {
	old.PID = 904
	return &StillRunning{HOPS: old}
}

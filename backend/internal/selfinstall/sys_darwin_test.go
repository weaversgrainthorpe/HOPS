package selfinstall

import (
	"os"
	"testing"
	"time"
)

// On a real Mac: the answers of its own tools can be read. It only looks, and what each one says is shown (go test -v). Run it with sudo,
// as "hops install" is.
func TestThisMac(t *testing.T) {
	l := Layout{On: Mac}
	sys, err := OS(l, func(s string) { t.Logf("said besides: %s", s) })
	if err != nil {
		t.Fatal(err)
	}
	m := sys.(*macSys)
	show := func(what string, err error, is ...any) {
		t.Helper()
		if err != nil {
			t.Errorf("%s: %v", what, err)
			return
		}
		t.Logf("%s: %+v", what, is)
	}
	homes, err := m.Homes()
	show("home folders", err, homes)
	a, err := m.account()
	show("the account _hops (nil: there is none)", err, a)
	g, err := m.group()
	show("the group _hops (nil: there is none)", err, g)
	n, err := m.freeNumber("find a number for the account")
	show("the number that it would get", err, n)
	job, err := m.job(l.Service())
	show("HOPS's service (empty: launchd hasn't got it)", err, job)
	off, err := m.isOff(l.Service())
	show("it is turned off", err, off)
	for _, port := range []int{22, 8080, 65000} {
		who, err := m.PortHolder(port)
		show("who listens on a port", err, port, who)
	}
	if ended, err := m.ended(os.Getpid()); err != nil || ended {
		t.Errorf("this program has ended: %v, %v", ended, err)
	}
	began := time.Now()
	res, err := m.look()
	show("the running HOPSes", err, res.Installs, res.Blocked, time.Since(began))
	disks, err := macMounts()
	show("what is mounted", err, disks)
	t.Logf("this Mac's address: %q", OwnAddress())
}

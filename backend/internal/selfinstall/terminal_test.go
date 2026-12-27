//go:build linux

package selfinstall

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// aWindow is both ends of a made-up terminal: where a person types and reads, and where a program does.
func aWindow(t *testing.T) (person *os.File, program *tty) {
	t.Helper()
	person, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	must(t, err)
	t.Cleanup(func() { _ = person.Close() })
	conn, err := person.SyscallConn()
	must(t, err)
	number := 0
	must(t, conn.Control(func(fd uintptr) {
		must(t, unix.IoctlSetPointerInt(int(fd), unix.TIOCSPTLCK, 0))
		number, err = unix.IoctlGetInt(int(fd), unix.TIOCGPTN)
		must(t, err)
	}))
	other, err := os.OpenFile("/dev/pts/"+strconv.Itoa(number), os.O_RDWR|unix.O_NOCTTY, 0)
	must(t, err)
	t.Cleanup(func() { _ = other.Close() })
	return person, &tty{other}
}

func TestTerminal(t *testing.T) {
	person, program := aWindow(t)
	types := func(text string) {
		t.Helper()
		_, err := person.WriteString(text)
		must(t, err)
	}
	reads := func(want string, wantErr error) {
		t.Helper()
		if got, err := program.ReadLine(); got != want || !errors.Is(err, wantErr) {
			t.Errorf("got %q, %v; want %q, %v", got, err, want, wantErr)
		}
	}
	types("yes\nno\n")
	reads("yes", nil)
	reads("no", nil)
	types("y\nhalf")
	must(t, program.Forget())
	types("n\n")
	reads("n", nil)
	types("ye\x04\x04") // Ctrl+D: a line that isn't ended is no answer
	reads("", io.EOF)
	if _, err := io.WriteString(program, "Go ahead?"); err != nil {
		t.Error(err)
	}
	must(t, person.Close())
	if got, err := program.ReadLine(); got != "" || err == nil {
		t.Errorf("of a window that is closed: %q, %v", got, err)
	}
}

// What a tool does isn't stopped by Ctrl+C in the window: that goes to the window's own programs.
func TestRunTool_NotTheWindows(t *testing.T) {
	out, _, err := runTool(time.Minute, "/bin/sh", "-c", "exec cat /proc/self/stat")
	must(t, err)
	_, after, _ := strings.Cut(out, ") ")
	if f := strings.Fields(after); len(f) < 3 || f[2] == strconv.Itoa(unix.Getpgrp()) {
		t.Errorf("its group is this program's own: %s", out)
	}
}

func TestOwnAddress(t *testing.T) {
	const head = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n"
	route := func(name, to, metric, mask, flags string) string {
		return strings.Join([]string{name, to, "010200C0", flags, "0", "0", metric, mask, "0", "0", "0"}, "\t") + "\n"
	}
	cards := map[string][]net.Addr{
		"eth0":    {&net.IPNet{IP: net.ParseIP("2001:db8::4"), Mask: net.CIDRMask(64, 128)}, &net.IPNet{IP: net.IPv4(192, 0, 2, 4), Mask: net.CIDRMask(24, 32)}},
		"wlan0":   {&net.IPNet{IP: net.IPv4(192, 0, 2, 5), Mask: net.CIDRMask(24, 32)}},
		"docker0": {&net.IPNet{IP: net.IPv4(198, 51, 100, 1), Mask: net.CIDRMask(16, 32)}},
	}
	of := func(name string) ([]net.Addr, error) {
		if a, ok := cards[name]; ok {
			return a, nil
		}
		return nil, errors.New("no such network interface")
	}
	for name, c := range map[string]struct{ routes, want string }{
		"the way out":        {head + route("docker0", "006433C6", "0", "0000FFFF", "0001") + route("eth0", "00000000", "100", "00000000", "0003"), "192.0.2.4"},
		"2 of them":          {head + route("wlan0", "00000000", "600", "00000000", "0003") + route("eth0", "00000000", "100", "00000000", "0003"), "192.0.2.4"},
		"the first is off":   {head + route("eth0", "00000000", "100", "00000000", "0002") + route("wlan0", "00000000", "600", "00000000", "0003"), "192.0.2.5"},
		"no way out":         {head + route("docker0", "006433C6", "0", "0000FFFF", "0001"), ""},
		"a card that's gone": {head + route("eth9", "00000000", "100", "00000000", "0003"), ""},
		"not readable":       {"what\nis this\n", ""},
	} {
		proc := t.TempDir()
		put(t, filepath.Join(proc, "net"), "route", c.routes, 0o600, longAgo)
		if got := ownAddress(proc, of); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
	if got := ownAddress(t.TempDir(), of); got != "" {
		t.Errorf("without the file: %q", got)
	}
}

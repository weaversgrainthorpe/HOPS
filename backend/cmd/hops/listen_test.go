package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// freePort is a port nothing listens on right now.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}

// The saved address is bound, and remembered only once it is.
func TestOpenListenerUsesTheSavedAddress(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	ln, serving, err := openListener(dir, "", port, settings.ListenLocal)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if a := ln.Addr().(*net.TCPAddr); a.Port != port || !a.IP.IsLoopback() {
		t.Fatalf("bound %v, want 127.0.0.1:%d (This computer only)", a, port)
	}
	if serving.Fallback != nil || serving.Port != port || serving.Listen != settings.ListenLocal {
		t.Fatalf("serving %+v", serving)
	}
	if p, l, ok := safemode.LastAddr(dir); !ok || p != port || l != settings.ListenLocal {
		t.Fatalf("remembered %d %q %v", p, l, ok)
	}
}

// A saved port HOPS can't use: HOPS goes back to the last one that worked
// (so it stays reachable, and safe mode never inherits the bad port), and
// says which it uses and why.
func TestOpenListenerFallsBackToTheLastAddressThatWorked(t *testing.T) {
	dir := t.TempDir()
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	bad := busy.Addr().(*net.TCPAddr).Port
	good := freePort(t)
	if err := safemode.RememberAddr(dir, good, settings.ListenAll); err != nil {
		t.Fatal(err)
	}

	ln, serving, err := openListener(dir, "127.0.0.1", bad, settings.ListenAll)
	if err != nil {
		t.Fatalf("no fallback: %v", err)
	}
	defer ln.Close()
	if ln.Addr().(*net.TCPAddr).Port != good || serving.Port != good {
		t.Fatalf("listening on %v (serving %+v), want the last port that worked, %d", ln.Addr(), serving, good)
	}
	fb := serving.Fallback
	if fb == nil || fb.WantedPort != bad || fb.UsingPort != good || !strings.Contains(fb.Reason, "already used by another program") {
		t.Fatalf("fallback %+v", fb)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, safemode.LastPortFile))
	if p, _, ok := safemode.LastAddr(dir); strings.TrimSpace(string(raw)) == "" || !ok || p != good {
		t.Fatalf(".last-port = %q: the port that couldn't be used was remembered", raw)
	}
}

// No address that worked before: HOPS stops with the reason and what to do,
// and remembers nothing.
func TestOpenListenerWithNothingToFallBackTo(t *testing.T) {
	dir := t.TempDir()
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	bad := busy.Addr().(*net.TCPAddr).Port
	_, _, err = openListener(dir, "127.0.0.1", bad, settings.ListenAll)
	if want := fmt.Sprintf("port %d is already used by another program on this computer, and there is no other address that worked before to go back to. "+
		stopTheOther, bad); err == nil || err.Error() != want {
		t.Fatalf("err:\n got %v\nwant %s", err, want)
	}
	if _, _, ok := safemode.LastAddr(dir); ok {
		t.Fatal("a port that couldn't be used was remembered")
	}
}

// stopTheOther is what to do about a port another program has, as DEPLOY-DETAILS.md › HOPS won't start says it.
const stopTheOther = "Stop the other program, or give that program another port. Then start HOPS."

// Task 9.18 (A18-3): with the last port that worked taken too, what to do is said once; and a reason that no other program
// causes never sends the reader looking for one.
func TestOpenListenerSaysWhatToDo(t *testing.T) {
	was := netListen
	t.Cleanup(func() { netListen = was })
	for name, c := range map[string]struct {
		saved, last error
		want        string
	}{
		"both taken": {syscall.EADDRINUSE, syscall.EADDRINUSE, "port 9000 is already used by another program on this computer, and the last port that worked (8080) " +
			"can't be used either: port 8080 is already used by another program on this computer. " + stopTheOther},
		"not allowed, and the last one taken": {syscall.EACCES, syscall.EADDRINUSE, "HOPS isn't allowed to use port 9000 on this computer (numbers below 1024 need " +
			"special permission), and the last port that worked (8080) can't be used either: port 8080 is already used by another program on this computer. " + stopTheOther},
		"no such address": {syscall.EADDRNOTAVAIL, syscall.EADDRNOTAVAIL, "this computer has no such address to listen on for port 9000, and the last port that worked (8080) " +
			"can't be used either: this computer has no such address to listen on for port 8080. Put that right, then start HOPS again."},
	} {
		dir := t.TempDir()
		if err := safemode.RememberAddr(dir, 8080, settings.ListenAll); err != nil {
			t.Fatal(err)
		}
		netListen = func(_, addr string) (net.Listener, error) {
			if strings.HasSuffix(addr, ":9000") {
				return nil, c.saved
			}
			return nil, c.last
		}
		if _, _, err := openListener(dir, "", 9000, settings.ListenAll); err == nil || err.Error() != c.want {
			t.Errorf("%s:\n got %v\nwant %s", name, err, c.want)
		}
	}
}

// Task 9.59 (5): started with --host and an address this computer doesn't have, as after its address changed, HOPS names both and
// says how to put it right, however it is started. No other port helps, so none is tried or named.
func TestOpenListenerWithAHostThisComputerDoesntHave(t *testing.T) {
	was := netListen
	t.Cleanup(func() { netListen = was })
	aContainer(t, false)
	for name, c := range map[string]struct {
		host string
		err  error
		want string
	}{
		"an address": {"192.168.1.99", syscall.EADDRNOTAVAIL, "HOPS was started with --host 192.168.1.99, which isn't an address of this computer now. "},
		"a name":     {"old-name.example.lan", &net.DNSError{Err: "no such host", Name: "old-name.example.lan", IsNotFound: true}, "HOPS was started with --host old-name.example.lan, a name that this computer can't find an address for. "},
	} {
		dir := t.TempDir()
		if err := safemode.RememberAddr(dir, 8080, settings.ListenAll); err != nil {
			t.Fatal(err)
		}
		tried := 0
		netListen = func(_, addr string) (net.Listener, error) { tried++; return nil, c.err }
		_, _, err := openListener(dir, c.host, 9000, settings.ListenAll)
		if err == nil || err.Error() != c.want+changeHost(runtime.GOOS, c.host, false) || tried != 1 {
			t.Errorf("%s: %d tries\n got %v\nwant %s", name, tried, err, c.want+changeHost(runtime.GOOS, c.host, false))
		}
	}
	const yourself = "Use one of this computer's addresses instead. Or take --host 192.168.1.99 out: Listen on in HOPS's Settings then decides where HOPS answers. " +
		"If you start HOPS yourself, change the command that starts it, then start HOPS again. "
	const upgrades = "It also upgrades HOPS if there is a newer version." // as the note under Listen on has it
	for goos, want := range map[string]string{
		"linux": yourself + "For a service on Linux, in a terminal: type sudo systemctl edit --full hops. In the line that starts with ExecStart, change or delete " +
			"--host 192.168.1.99. Save and close the file, then type sudo systemctl restart hops.",
		"windows": yourself + "For the Windows service HOPS server: " + winOpen + ", and type the install command with --host and the new address at its end, or " +
			"0.0.0.0 for every network connection. That command is at \"https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md#options-on-windows\". " + upgrades,
		"darwin": yourself + "For the Mac service lan.hops.server: " + macOpen + ", and type the install command with --host and the new address at its end, or " +
			"0.0.0.0 for every network connection. That command is at \"https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md#options-on-a-mac\". " + upgrades,
	} {
		if got := changeHost(goos, "192.168.1.99", false); got != want {
			t.Errorf("%s:\n got %s\nwant %s", goos, got, want)
		}
	}
	theGuideHas(t, "DEPLOY-DETAILS.md", "#### Options on Windows", "--host 192.168.1.10")
	theGuideHas(t, "DEPLOY-DETAILS.md", "#### Options on a Mac", "--host 192.168.1.10")
}

// In Docker the address is one of HOPS's container, and --host is in docker-compose.yml: there is no service to change.
func TestOpenListenerWithAHostTheContainerDoesntHave(t *testing.T) {
	was := netListen
	t.Cleanup(func() { netListen = was })
	aContainer(t, true)
	for host, c := range map[string]struct {
		err  error
		want string
	}{
		"192.168.1.99":         {syscall.EADDRNOTAVAIL, "which isn't an address of HOPS's container. "},
		"old-name.example.lan": {&net.DNSError{Err: "no such host", Name: "old-name.example.lan", IsNotFound: true}, "a name that HOPS's container can't find an address for. "},
	} {
		netListen = func(_, _ string) (net.Listener, error) { return nil, c.err }
		want := "HOPS was started with --host " + host + ", " + c.want + "In docker-compose.yml, take --host " + host + " out of HOPS's command, then type docker compose up -d."
		if _, _, err := openListener(t.TempDir(), host, 9000, settings.ListenAll); err == nil || err.Error() != want {
			t.Errorf("got %v\nwant %s", err, want)
		}
	}
}

// The fallback keeps the Listen on choice you saved when it works on the last
// port that worked: a port problem never widens "This computer only" back to
// every network connection.
func TestOpenListenerFallbackKeepsTheWantedListenOn(t *testing.T) {
	dir := t.TempDir()
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	bad := busy.Addr().(*net.TCPAddr).Port
	good := freePort(t)
	if err := safemode.RememberAddr(dir, good, settings.ListenAll); err != nil {
		t.Fatal(err)
	}
	ln, serving, err := openListener(dir, "", bad, settings.ListenLocal)
	if err != nil {
		t.Fatalf("no fallback: %v", err)
	}
	defer ln.Close()
	a := ln.Addr().(*net.TCPAddr)
	if a.Port != good || !a.IP.IsLoopback() {
		t.Fatalf("bound %v, want 127.0.0.1:%d (the wanted This computer only, on the last port)", a, good)
	}
	if serving.Listen != settings.ListenLocal || serving.Fallback.UsingListen != settings.ListenLocal {
		t.Fatalf("serving %+v / %+v", serving, serving.Fallback)
	}
	if _, l, _ := safemode.LastAddr(dir); l != settings.ListenLocal {
		t.Fatalf("remembered listen %q", l)
	}
}

// Review 3.6c list r3, P1: everything start-up has to say is handed to the router (SetUpgradeOutcome, which records
// it) before HOPS opens its listener. A listener that can't open ends the start (os.Exit), and an upgrade already
// committed never makes its notices again, so recording them after it lost them for good. run() is read as written:
// the hand-over comes before the listener is opened.
func TestStartUpsNoticesAreRecordedBeforeHOPSListens(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var run *ast.FuncDecl
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == "run" && fd.Recv == nil {
			run = fd
		}
	}
	if run == nil {
		t.Fatal("main.go has no run()")
	}
	handedOver, listens := token.NoPos, token.NoPos
	ast.Inspect(run.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var name string
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			name = fn.Name
		case *ast.SelectorExpr:
			name = fn.Sel.Name
		}
		switch {
		case name == "SetUpgradeOutcome" && handedOver == token.NoPos:
			handedOver = call.Pos()
		case (name == "openServing" || name == "openListener") && listens == token.NoPos:
			listens = call.Pos()
		}
		return true
	})
	if handedOver == token.NoPos || listens == token.NoPos {
		t.Fatalf("run() has no SetUpgradeOutcome (%v) or no listener opened (%v)", handedOver, listens)
	}
	if handedOver > listens {
		t.Fatal("run() opens HOPS's listener before it hands start-up's notices to the router: a listener that can't open " +
			"ends the start, and those notices are lost")
	}
}

// startRouterSeen is a servingRouter that keeps what it was told.
type startRouterSeen struct {
	serving *api.Serving
	raised  []store.NewNotice
}

func (s *startRouterSeen) SetServing(v api.Serving)               { s.serving = &v }
func (s *startRouterSeen) RaiseStartNotices(ns []store.NewNotice) { s.raised = append(s.raised, ns...) }

// openServing tells the router where HOPS answers, and raises the start-page notice with that address, only once the
// listener is open; one that can't open tells it nothing (start-up's own notices were recorded before: see above).
func TestOpenServingRaisesTheStartPageNoticeOnceHOPSListens(t *testing.T) {
	pageFellBack = &fellBack{where: store.StartPageWhere{Port: 8080, Listen: settings.ListenAll}, why: "no database"}
	t.Cleanup(func() { pageFellBack = nil })
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	seen := &startRouterSeen{}
	if _, err := openServing(seen, t.TempDir(), "", busy.Addr().(*net.TCPAddr).Port, settings.ListenLocal); err == nil {
		t.Fatal("a busy address opened")
	}
	if seen.serving != nil || len(seen.raised) != 0 {
		t.Fatalf("told the router with no listener: %+v", seen)
	}
	port := freePort(t)
	ln, err := openServing(seen, t.TempDir(), "", port, settings.ListenLocal)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	want := store.StartPagePortSubject(store.StartPageWhere{Port: 8080, Listen: settings.ListenAll},
		store.StartPageWhere{Port: port, Listen: settings.ListenLocal})
	if seen.serving == nil || seen.serving.Port != port || len(seen.raised) != 1 || seen.raised[0].Subject != want {
		t.Fatalf("serving %+v, raised %+v; want the notice %q", seen.serving, seen.raised, want)
	}
}

// f1 ruling 2 (R2): when HOPS can't note the address it answers on in its data folder, the admin is told once HOPS
// is up, with what it means and what to do, never only in the log; a start that notes it raises nothing.
func TestOpenServingSaysWhenTheAddressCantBeNoted(t *testing.T) {
	t.Cleanup(func() { addrNotNoted = "" })
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, safemode.LastPortFile), 0o700); err != nil { // a folder where the file goes
		t.Fatal(err)
	}
	seen := &startRouterSeen{}
	ln, err := openServing(seen, dir, "", freePort(t), settings.ListenLocal)
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	if len(seen.raised) != 1 || seen.raised[0].Kind != store.AddressNotNotedKind || seen.raised[0].Detail == "" {
		t.Fatalf("raised %+v, want the address-not-noted notice with why", seen.raised)
	}
	words := store.Shown(seen.raised[0]).Words
	for _, want := range []string{"HOPS couldn't note in its data folder the address it answers on now", "HOPS works as usual",
		"older address", "Check that HOPS can use its data folder", "notes the address again each time it starts"} {
		if !strings.Contains(words, want) {
			t.Errorf("the notice %q lacks %q", words, want)
		}
	}
	seen = &startRouterSeen{}
	ln, err = openServing(seen, t.TempDir(), "", freePort(t), settings.ListenLocal)
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	if len(seen.raised) != 0 {
		t.Fatalf("a start that noted the address raised %+v", seen.raised)
	}
}

package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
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
	if raw, _ := os.ReadFile(filepath.Join(dir, safemode.LastPortFile)); strings.TrimSpace(string(raw)) == "" || safemode.Port(dir) != good {
		t.Fatalf(".last-port = %q: the port that couldn't be used was remembered", raw)
	}
}

// No address that worked before: HOPS stops with the reason (as before),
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
	if err == nil || !strings.Contains(err.Error(), "already used by another program") {
		t.Fatalf("err = %v", err)
	}
	if _, _, ok := safemode.LastAddr(dir); ok {
		t.Fatal("a port that couldn't be used was remembered")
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

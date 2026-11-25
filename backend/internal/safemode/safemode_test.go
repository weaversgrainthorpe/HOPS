package safemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// unsafeState builds a real refuse-to-start error: files moved aside with no journal.
func unsafeState(t *testing.T) (*database.UnsafeStartError, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hops.db")
	os.WriteFile(dbPath+".pre-apply", []byte("original"), 0o644)
	_, err := database.RecoverAndApplyRestore(dbPath)
	var u *database.UnsafeStartError
	if !errors.As(err, &u) {
		t.Fatalf("want UnsafeStartError, got %v", err)
	}
	return u, dir
}

func TestSafeModeServerAnswers503WithTheMessage(t *testing.T) {
	u, dir := unsafeState(t)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, addr, u) }()
	defer func() { cancel(); <-done }()

	var resp *http.Response
	var err error
	for i := 0; i < 50; i++ {
		if resp, err = http.Get("http://" + addr + "/"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 503 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	page := string(body)
	for _, want := range []string{"HOPS can't start safely", "Nothing was deleted", filepath.Join(dir, "hops.db.pre-apply"), "start HOPS again"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(page, "http://") || strings.Contains(page, "https://") || strings.Contains(page, "<script") || strings.Contains(page, "<link") {
		t.Error("the page loads external assets or script")
	}
	// Any route: 503 too.
	for _, p := range []string{"/settings", "/some/dashboard", "/api/config"} {
		r, err := http.Get("http://" + addr + p)
		if err != nil || r.StatusCode != 503 {
			t.Fatalf("%s: %v %v", p, r, err)
		}
		r.Body.Close()
	}
	// Health: 503 JSON with the reason.
	r, err := http.Get("http://" + addr + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	var h map[string]interface{}
	json.NewDecoder(r.Body).Decode(&h)
	r.Body.Close()
	if r.StatusCode != 503 || h["status"] != "unsafe-to-start" || !strings.Contains(fmt.Sprint(h["reason"]), "Nothing was deleted") {
		t.Fatalf("health: %d %v", r.StatusCode, h)
	}
	// The database was never created.
	if _, err := os.Stat(filepath.Join(dir, "hops.db")); !os.IsNotExist(err) {
		t.Fatal("safe mode created a database")
	}
}

func TestPortRemembered(t *testing.T) {
	dir := t.TempDir()
	if Port(dir) != DefaultPort {
		t.Fatal("default")
	}
	if err := RememberPort(dir, 18123); err != nil {
		t.Fatal(err)
	}
	if Port(dir) != 18123 {
		t.Fatal("not remembered")
	}
	os.WriteFile(filepath.Join(dir, LastPortFile), []byte("junk"), 0o644)
	if Port(dir) != DefaultPort {
		t.Fatal("junk accepted")
	}
}

// The address HOPS last listened on: port and "Listen on" choice, kept in
// two files so .last-port stays a bare number (install.sh reads it).
func TestAddrRemembered(t *testing.T) {
	dir := t.TempDir()
	if _, _, ok := LastAddr(dir); ok {
		t.Fatal("nothing remembered yet")
	}
	if err := RememberAddr(dir, 18124, "local"); err != nil {
		t.Fatal(err)
	}
	if p, l, ok := LastAddr(dir); !ok || p != 18124 || l != "local" {
		t.Fatalf("LastAddr = %d %q %v", p, l, ok)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, LastPortFile)); string(raw) != "18124\n" {
		t.Fatalf(".last-port = %q, want the bare number", raw)
	}
	os.Remove(filepath.Join(dir, LastListenFile))
	if _, l, _ := LastAddr(dir); l != "all" {
		t.Fatalf("no choice kept reads as %q, want all", l)
	}
}

// A refusal that isn't about a restore says so in its own words, not "A restore was interrupted".
func TestHandlerUsesTheLeadWhenGiven(t *testing.T) {
	u := &database.UnsafeStartError{
		Msg:   "there is a database elsewhere",
		Lead:  "HOPS found its data somewhere else.",
		Files: []string{"/srv/old/data/hops.db"},
		Steps: []string{"1. Start HOPS with --data /srv/old/data."},
	}
	rec := httptest.NewRecorder()
	Handler(u).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	page := rec.Body.String()
	if rec.Code != 503 || !strings.Contains(page, "HOPS found its data somewhere else.") ||
		strings.Contains(page, "A restore was interrupted") || !strings.Contains(page, "--data /srv/old/data") {
		t.Errorf("status %d, page:\n%s", rec.Code, page)
	}
}

// Restart HOPS marks its restart, so that start takes no start-up backup; the
// mark counts once, and only when fresh.
func TestRestartMark(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	if TakeRestartMark(dir, now) {
		t.Fatal("no mark: a normal start")
	}
	if err := MarkRestart(dir, now); err != nil {
		t.Fatal(err)
	}
	if !TakeRestartMark(dir, now.Add(5*time.Second)) {
		t.Fatal("a fresh mark: the restart from Settings")
	}
	if TakeRestartMark(dir, now.Add(6*time.Second)) {
		t.Fatal("the mark counts once")
	}
	MarkRestart(dir, now)
	if TakeRestartMark(dir, now.Add(10*time.Minute)) {
		t.Fatal("a stale mark (a failed restart, started by hand later) must not skip the backup")
	}
	if _, err := os.Stat(filepath.Join(dir, RestartMarkFile)); !os.IsNotExist(err) {
		t.Fatal("a stale mark is removed too")
	}
}

// Task 170 (R3): the mark is read by the one reader, so a mark in another form HOPS has written (an
// offset, or no zone: UTC) still counts.
func TestRestartMarkReadInEveryForm(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	for _, mark := range []string{"2026-11-15T23:00:00+11:00\n", "2026-11-15 12:00:00", "2026-11-15T12:00:00Z"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, RestartMarkFile), []byte(mark), 0o600); err != nil {
			t.Fatal(err)
		}
		if !TakeRestartMark(dir, now.Add(5*time.Second)) {
			t.Errorf("mark %q: not read as a fresh restart", mark)
		}
	}
}

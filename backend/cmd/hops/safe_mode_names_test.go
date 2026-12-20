package main

import (
	"context"
	"database/sql"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 5.A5c: the recovery page answers only to the names HOPS knows, read from its data as saved: its
// addresses, localhost, Other names for HOPS and the address for helpers. When they can't be read, or the data is
// an older release's with no list, it answers to any name, so no admin is shut out of recovering HOPS.
func TestSafeModeAnswersOnlyToTheNamesHOPSKnows(t *testing.T) {
	ctx := context.Background()
	path := newFormDB(t, func(db *sql.DB) {
		if err := store.SetHostNames(ctx, db, []string{"hops.example.lan"}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.SetHelpersAddress(ctx, db, "http://hops-helpers.example.lan:8080"); err != nil {
			t.Fatal(err)
		}
	})
	front := safeModeNames(path, "127.0.0.1:18400")
	if front == nil {
		t.Fatal("no check on data in the new form")
	}
	h := front(safemode.Handler(&safemode.UnsafeStartError{Msg: "x", Lead: "y", DB: path}, safeModeSignIn(path)))
	for host, want := range map[string]int{
		"evil.example": http.StatusMisdirectedRequest, "evil.example:18400": http.StatusMisdirectedRequest,
		"hops.example.lan": http.StatusServiceUnavailable, "HOPS.example.lan.:18400": http.StatusServiceUnavailable,
		"hops-helpers.example.lan:8080": http.StatusServiceUnavailable, "192.0.2.10:18400": http.StatusServiceUnavailable,
		"localhost:18400": http.StatusServiceUnavailable,
	} {
		for _, p := range []string{"/", "/api/config"} {
			req := httptest.NewRequest("GET", p, nil)
			req.Host = host
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != want {
				t.Errorf("%s by %q: %d, want %d", p, host, w.Code, want)
			}
		}
	}
	// Signing in by a name HOPS doesn't know is never tried.
	req := httptest.NewRequest("POST", "/safe-mode/sign-in", strings.NewReader("password=x"))
	req.Host = "evil.example"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusMisdirectedRequest {
		t.Errorf("sign-in by an unknown name: %d", w.Code)
	}

	// Answers to any name: no database, an older release's data, data that can't be read.
	old := filepath.Join(t.TempDir(), "hops.db")
	db, err := sql.Open("sqlite", old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	junk := filepath.Join(t.TempDir(), "hops.db")
	if err := os.WriteFile(junk, []byte("not a database at all, just some text that is long enough to read"), 0o600); err != nil {
		t.Fatal(err)
	}
	for what, p := range map[string]string{"no database": "", "an older release's data": old, "data that can't be read": junk} {
		if safeModeNames(p, "127.0.0.1:18400") != nil {
			t.Errorf("%s: a check, so an admin could be shut out", what)
		}
	}
}

// The page as served (ServeListener) has the check in front.
func TestSafeModeServesTheCheck(t *testing.T) {
	path := newFormDB(t, func(*sql.DB) {})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	opts := safeModeSignIn(path)
	opts.Front = safeModeNames(path, ln.Addr().String())
	go func() {
		done <- safemode.ServeListener(ctx, ln, &safemode.UnsafeStartError{Msg: "x", Lead: "y", DB: path}, opts)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	client := &http.Client{Timeout: 5 * time.Second}
	get := func(host string) (int, string) {
		req, _ := http.NewRequest("GET", "http://"+ln.Addr().String()+"/", nil)
		req.Host = host
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := get("evil.example"); code != http.StatusMisdirectedRequest || !strings.Contains(body, "http://127.0.0.1:") {
		t.Errorf("evil.example: %d %s, want 421 offering this computer's address", code, body)
	}
	if code, _ := get(ln.Addr().String()); code != http.StatusServiceUnavailable {
		t.Errorf("its address: %d", code)
	}
}

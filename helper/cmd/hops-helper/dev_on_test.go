//go:build dev && !windows

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// run --test-hops pairs with that HOPS, links in the foreground with the
// test folder, and leaves nothing behind (no service, no settings).
func TestDevRunPairsAndLinks(t *testing.T) {
	sandbox(t)
	folder := t.TempDir()
	var mu sync.Mutex
	var pairBody map[string]any
	hellos := make(chan map[string]any, 4)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/helpers/pair", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		json.NewDecoder(r.Body).Decode(&pairBody)
		mu.Unlock()
		io.WriteString(w, `{"helperId":"h-dev","secret":"sec-dev"}`)
	})
	mux.HandleFunc("GET /api/helpers/link", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "HOPS-Helper h-dev.sec-dev" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"helper-removed"}`)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	mux.HandleFunc("POST /api/helpers/report", func(w http.ResponseWriter, r *http.Request) {
		var rep map[string]map[string]any
		json.NewDecoder(r.Body).Decode(&rep)
		if h, ok := rep["hello"]; ok {
			hellos <- h
		}
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	saved := stopContext
	stopContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	defer func() { stopContext = saved }()

	before, _ := os.ReadDir(os.TempDir())
	done := make(chan int, 1)
	go func() {
		done <- run([]string{"run", "--test-hops", srv.URL, "--test-code", "K7Q-DEV", "--test-folder", folder, "--test-time-scale", "60"})
	}()
	select {
	case h := <-hellos:
		if h["folder"] != folder || h["link"] != float64(1) {
			t.Errorf("hello %v", h)
		}
	case code := <-done:
		t.Fatalf("run ended early with %d", code)
	case <-time.After(10 * time.Second):
		t.Fatal("no hello")
	}
	mu.Lock()
	if pairBody["code"] != "K7Q-DEV" || pairBody["folder"] != folder {
		t.Errorf("pair body %v", pairBody)
	}
	mu.Unlock()
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run didn't stop")
	}
	// The temporary settings folder is gone.
	after, _ := os.ReadDir(os.TempDir())
	for _, e := range after {
		if strings.HasPrefix(e.Name(), "hops-helper-test-") && !contains(before, e.Name()) {
			t.Errorf("left %s behind", e.Name())
		}
	}
}

func contains(ents []os.DirEntry, name string) bool {
	for _, e := range ents {
		if e.Name() == name {
			return true
		}
	}
	return false
}

func TestDevFlagsNeedTestHops(t *testing.T) {
	sandbox(t)
	for _, args := range [][]string{
		{"run", "--test-code", "X"},
		{"run", "--test-folder", "/tmp"},
		{"run", "--test-hops", "http://hops.example.invalid"},
		{"run", "--test-hops", "http://hops.example.invalid", "--test-code", "X"},
		{"run", "--test-time-scale", "0"},
	} {
		if code, _, _ := capture(t, args...); code != 1 {
			t.Errorf("%v: exit %d, want 1", args, code)
		}
	}
}

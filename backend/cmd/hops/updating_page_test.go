package main

import (
	"context"
	"database/sql"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The "HOPS is updating" page in the start sequence (owner, 2026-12-05: "Yes, show an 'updating' page"): shown on
// the address HOPS last listened on while a long start-up step runs; HOPS's own server, or the "can't start
// safely" page when the step failed, takes its listener over, so a browser asking all the while never sees
// "can't connect".

// pageAt is a data folder whose last address was 127.0.0.1 (This computer only) on a free port, with no --host.
func pageAt(t *testing.T) (*config.Config, int) {
	t.Helper()
	dir := t.TempDir()
	port := freePort(t)
	if err := safemode.RememberAddr(dir, port, settings.ListenLocal); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stopUpdatingPage)
	return &config.Config{DataDir: dir}, port
}

func answer(url string) (string, error) {
	c := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
	r, err := c.Get(url)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	return string(b), err
}

// mustAnswer asks url once: its answer has want.
func mustAnswer(t *testing.T, url, want string) {
	t.Helper()
	body, err := answer(url)
	if err != nil || !strings.Contains(body, want) {
		t.Fatalf("%s: %v, answer lacks %q", url, err, want)
	}
}

// asking asks for url without a pause, recording every answer and every error: started is closed once it has 5
// answers; it stops once it has had until 5 times (or after 10 s), and wait gives what it saw.
func asking(url, until string) (started <-chan struct{}, wait func() ([]string, []error)) {
	var answers []string
	var errs []error
	first, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		deadline := time.Now().Add(10 * time.Second)
		seen := 0
		for seen < 5 && time.Now().Before(deadline) {
			body, err := answer(url)
			if err != nil {
				errs = append(errs, err)
			} else {
				answers = append(answers, body)
				if strings.Contains(body, until) {
					seen++
				}
			}
			if len(answers) == 5 {
				close(first)
			}
		}
		if len(answers) < 5 {
			close(first)
		}
	}()
	return first, func() ([]string, []error) {
		<-done
		return answers, errs
	}
}

// HOPS's own server on the same address takes the page's listener over: no "can't connect" in between, and the
// page never answers again.
func TestTheServerTakesOverTheUpdatingPage(t *testing.T) {
	cfg, port := pageAt(t)
	showUpdatingPage(cfg, "a test step")
	if updatingPage == nil {
		t.Fatal("the updating page isn't shown")
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/"
	mustAnswer(t, url, "HOPS is updating")
	started, wait := asking(url, "HOPS itself")
	<-started
	ln, serving, err := openListener(cfg.DataDir, "", port, settings.ListenLocal)
	if err != nil {
		t.Fatal(err)
	}
	if serving.Fallback != nil || serving.Port != port {
		t.Fatalf("serving %+v", serving)
	}
	if updatingPage != nil {
		t.Fatal("the updating page is still there after HOPS took its listener")
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "HOPS itself") })}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	answers, errs := wait()
	if len(errs) > 0 {
		t.Fatalf("%d requests failed while HOPS took over, first: %v", len(errs), errs[0])
	}
	if len(answers) == 0 || !strings.Contains(answers[len(answers)-1], "HOPS itself") {
		t.Fatal("HOPS never answered")
	}
	seen := false
	for _, a := range answers {
		seen = seen || strings.Contains(a, "HOPS itself")
		if seen && strings.Contains(a, "HOPS is updating") {
			t.Fatal("the updating page answered after HOPS had")
		}
	}
}

// HOPS serving on another address (a port saved since): the page is stopped first and its address freed.
func TestTheServerOnAnotherAddressStopsTheUpdatingPage(t *testing.T) {
	cfg, port := pageAt(t)
	showUpdatingPage(cfg, "a test step")
	other := freePort(t)
	ln, serving, err := openListener(cfg.DataDir, "", other, settings.ListenLocal)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if serving.Port != other || updatingPage != nil {
		t.Fatalf("serving %+v, page %v", serving, updatingPage)
	}
	freed, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("the page's address is still taken: %v", err)
	}
	freed.Close()
}

// The step failed: the "can't start safely" page takes the updating page's listener over, as it would serve
// without it; a browser asking sees updating, then that page, never "can't connect", and never updating again.
func TestTheCantStartPageTakesOverTheUpdatingPage(t *testing.T) {
	cfg, port := pageAt(t)
	showUpdatingPage(cfg, "a test step")
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/"
	mustAnswer(t, url, "HOPS is updating")
	started, wait := asking(url, "HOPS isn't available right now.")
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() {
		defer close(served)
		serveSafeMode(ctx, cfg, &safemode.UnsafeStartError{Msg: "the step failed", Lead: "The step failed."})
	}()
	answers, errs := wait()
	cancel()
	<-served
	if updatingPage != nil {
		t.Fatal("the updating page is still there under the can't-start page")
	}
	if len(errs) > 0 {
		t.Fatalf("%d requests failed while the can't-start page took over, first: %v", len(errs), errs[0])
	}
	if len(answers) == 0 || !strings.Contains(answers[len(answers)-1], "HOPS isn't available right now.") {
		t.Fatal("the can't-start page never answered")
	}
	seen := false
	for _, a := range answers {
		seen = seen || strings.Contains(a, "HOPS isn't available right now.")
		if seen && strings.Contains(a, "HOPS is updating") {
			t.Fatal("the updating page answered over the failure")
		}
	}
}

// An address the page can't have: logged, no page, and the start goes on (never a failed start for want of it).
func TestNoUpdatingPageWhenItsAddressIsTaken(t *testing.T) {
	cfg, port := pageAt(t)
	taken, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	showUpdatingPage(cfg, "a test step")
	if updatingPage != nil {
		t.Fatal("a page was shown on a taken address")
	}
	stopUpdatingPage() // nothing to stop: no harm
}

// Controller, 2026-12-06: the pages HOPS shows before it can serve itself listen on the port HOPS will use, the one
// saved in the data being started (an older release's settings as the upgrade carries them, or today's row),
// never a remembered port that may be stale or missing, nor 8080 by default. Only when the data can't be read do
// they go by the last address HOPS listened on, and the log says why.
func TestTheStartPagesListenWhereHOPSWill(t *testing.T) {
	dbPath := olderData(t, "")
	dir := filepath.Dir(dbPath)
	saved, stale := freePort(t), freePort(t)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO app_settings (key, value) VALUES ('server.port', ?)`, strconv.Itoa(saved)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	cfg := &config.Config{DataDir: dir, BindHost: "127.0.0.1"}
	want := "127.0.0.1:" + strconv.Itoa(saved)
	// No remembered address (a HOPS 2 data folder, or one an older HOPS never started in).
	if a, _, why := startListenAddr(cfg); a != want || why != "" {
		t.Fatalf("no remembered address: %s (%q), want %s", a, why, want)
	}
	// A remembered address that isn't the saved one (the port was changed and HOPS not yet restarted).
	if err := safemode.RememberAddr(dir, stale, settings.ListenAll); err != nil {
		t.Fatal(err)
	}
	if a, _, why := startListenAddr(cfg); a != want || why != "" {
		t.Fatalf("a stale remembered address: %s (%q), want %s", a, why, want)
	}
	// The updating page answers there.
	t.Cleanup(stopUpdatingPage)
	showUpdatingPage(cfg, "a step")
	mustAnswer(t, "http://"+want+"/", "HOPS is updating")
	stopUpdatingPage()
	// A restore staged on Settings › Backups: HOPS starts on the restored backup, so its saved port.
	restored := freePort(t)
	pending := restoreswap.PendingRestorePath(dbPath)
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pending, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	pdb, err := sql.Open("sqlite", pending)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pdb.Exec(`UPDATE app_settings SET value = ? WHERE key = 'server.port'`, strconv.Itoa(restored)); err != nil {
		t.Fatal(err)
	}
	pdb.Close()
	if a, _, why := startListenAddr(cfg); a != "127.0.0.1:"+strconv.Itoa(restored) || why != "" {
		t.Fatalf("a staged restore: %s (%q), want the restored backup's port %d", a, why, restored)
	}
	// The same file once a start undid that restore and couldn't set it aside (R20-6): HOPS starts on today's data.
	journal := restoreswap.RestoreJournalPath(dbPath)
	if err := os.WriteFile(journal, []byte(`{"stageSha256":"00","state":"undone"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if a, _, why := startListenAddr(cfg); a != want || why != "" {
		t.Fatalf("an undone restore still there: %s (%q), want today's %s", a, why, want)
	}
	if err := os.Remove(journal); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(pending); err != nil {
		t.Fatal(err)
	}
	// Data HOPS can't read: the last address it listened on, and why.
	if err := os.WriteFile(dbPath, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if a, _, why := startListenAddr(cfg); a != "127.0.0.1:"+strconv.Itoa(stale) || why == "" {
		t.Fatalf("unreadable data: %s (%q), want the last address and why", a, why)
	}
	// Nothing remembered either: HOPS's default port, and why.
	if err := os.Remove(filepath.Join(dir, safemode.LastPortFile)); err != nil {
		t.Fatal(err)
	}
	if a, _, why := startListenAddr(cfg); a != "127.0.0.1:8080" || why == "" {
		t.Fatalf("unreadable data, nothing remembered: %s (%q), want the default port and why", a, why)
	}
}

// Controller, 2026-12-06 (review 3.6c list fixes, Q1): when the "HOPS is updating" page couldn't read the saved port
// and answered elsewhere, the admin is told once HOPS is up (R2: never only a log line): what happened, where the
// page answered, and that there is nothing to do; why is behind Details. A page that read the port raises nothing.
// Review 3.6c list r2, N1: the notice is made once HOPS listens, with both ports, so its words can say whether the
// page's port was HOPS's own (nothing different for anyone) or another (what a browser on HOPS's port saw).
func TestAStartPageThatCouldntReadThePortTellsTheAdmin(t *testing.T) {
	cfg, port := pageAt(t)
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "hops.db"), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	showUpdatingPage(cfg, "a step")
	stopUpdatingPage()
	page := store.StartPageWhere{Port: port, Listen: settings.ListenLocal} // pageAt's last address
	for _, c := range []struct {
		name string
		host string
		hops api.Serving
		want store.StartPageWhere
		says string
	}{
		{"HOPS on the page's address", "", api.Serving{Port: port, Listen: settings.ListenLocal}, page,
			strconv.Itoa(port) + ". That is the port HOPS answers on now, so nothing was different for anyone."},
		{"HOPS on another port", "", api.Serving{Port: port + 1, Listen: settings.ListenLocal}, store.StartPageWhere{Port: port + 1, Listen: settings.ListenLocal},
			strconv.Itoa(port) + " instead of " + strconv.Itoa(port+1) + ", the port HOPS answers on"},
		// Review 3.6c list r3, P7: the whole address, not only the port.
		{"HOPS on the page's port for every device", "", api.Serving{Port: port, Listen: settings.ListenAll}, store.StartPageWhere{Port: port, Listen: settings.ListenAll},
			strconv.Itoa(port) + " only for the computer HOPS runs on, while HOPS answers on port " + strconv.Itoa(port) + " for every device"},
	} {
		ns := startPageNotices(c.host, c.hops)
		if len(ns) != 1 {
			t.Fatalf("%s: %d notices, want one: %+v", c.name, len(ns), ns)
		}
		n := ns[0]
		if n.Kind != "start-page-port" || n.Subject != store.StartPagePortSubject(page, c.want) || n.Detail == "" {
			t.Fatalf("%s: %+v", c.name, n)
		}
		n.At = 1700000000000
		shown := store.Shown(n)
		want := "While HOPS was starting (" + shown.When + "), it couldn't read the port saved in its settings, so its " +
			"\"HOPS is updating\" page answered on port " + c.says
		if !shown.Known || !strings.HasPrefix(shown.Words, want) || !strings.Contains(shown.Words, "Nothing to do") {
			t.Fatalf("%s: words %q, want them to start %q and say there is nothing to do", c.name, shown.Words, want)
		}
	}

	// The port read from the data: no notice.
	dbPath := olderData(t, "")
	cfg = &config.Config{DataDir: filepath.Dir(dbPath), BindHost: "127.0.0.1"}
	showUpdatingPage(cfg, "a step")
	stopUpdatingPage()
	if ns := startPageNotices("", api.Serving{}); len(ns) != 0 {
		t.Fatalf("a page that read the port raised %+v", ns)
	}
}

package api

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// helperRig is a test HOPS with a signed-in admin, served over a real
// listener (the link and event streams need one).
type helperRig struct {
	t       *testing.T
	rt      *Router
	h       http.Handler
	db      *sql.DB // the old copy (sessions)
	sdb     *sql.DB // the new tables: the dashboards and their remote script tiles, the computers, their codes and Move keys
	srv     *httptest.Server
	session string
	csrf    string
	ticks   chan time.Time // the link's ping ticker
}

func newHelperRig(t *testing.T) *helperRig {
	t.Helper()
	rt, h, db := setupTestRouterInDir(t, t.TempDir())
	deleteFreshDashboards(t, db, "the helper rig") // the rig's dashboards are the only ones (putTiles, saveInTables)
	g := &helperRig{t: t, rt: rt, h: h, db: db, ticks: make(chan time.Time, 1)}
	g.sdb = settingsDBOf(t, rt)
	rt.helperReg.NewTicker = func(d time.Duration) (<-chan time.Time, func()) {
		if d != 10*time.Second {
			t.Errorf("the link pings every %s, want 10s", d)
		}
		return g.ticks, func() {}
	}
	g.session, g.csrf = loginTestUserWithCSRF(t, h)
	// As main.go serves: each request knows its connection (the link's dead-link limit, dropDeadLink).
	g.srv = httptest.NewUnstartedServer(h)
	g.srv.Config.ConnContext = WithConn
	g.srv.Start()
	t.Cleanup(g.srv.Close)
	return g
}

// do serves one request in memory and returns the recorder.
func (g *helperRig) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	g.h.ServeHTTP(w, req)
	return w
}

// admin sends an admin request (session + CSRF).
func (g *helperRig) admin(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "hops_session="+g.session+"; hops_csrf="+g.csrf)
	req.Header.Set("X-CSRF-Token", g.csrf)
	return g.do(req)
}

func (g *helperRig) mintCode() string {
	g.t.Helper()
	w := g.admin("POST", "/api/helpers/codes", "")
	if w.Code != http.StatusOK {
		g.t.Fatalf("mint: %d %s", w.Code, w.Body)
	}
	var got struct {
		Code      string    `json:"code"`
		ExpiresAt time.Time `json:"expiresAt"`
		MintedAt  time.Time `json:"mintedAt"`
	}
	json.Unmarshal(w.Body.Bytes(), &got)
	if got.Code == "" || got.ExpiresAt.Sub(time.Now()) < 59*time.Minute || got.ExpiresAt.Sub(time.Now()) > time.Hour ||
		got.ExpiresAt.Sub(got.MintedAt) != time.Hour {
		g.t.Fatalf("mint answered %s", w.Body)
	}
	return got.Code
}

func pairBody(code string, extra map[string]string) string {
	m := map[string]string{"code": code, "name": "pgdev", "os": "linux", "arch": "amd64", "account": "jo",
		"version": "3.2.0", "folder": "/home/jo/HOPS actions"}
	for k, v := range extra {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func (g *helperRig) pair(code string, extra map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/helpers/pair", strings.NewReader(pairBody(code, extra)))
	req.Header.Set("Content-Type", "application/json")
	return g.do(req)
}

// fakeHelper is a paired helper speaking the wire protocol.
type fakeHelper struct {
	os         string // what its hello says; "" is linux
	g          *helperRig
	id, secret string
	cmds       chan helpers.Command
	cancel     context.CancelFunc
	ended      chan struct{} // closed when the link stream ends
}

func (g *helperRig) newHelper() *fakeHelper {
	g.t.Helper()
	w := g.pair(g.mintCode(), nil)
	if w.Code != http.StatusOK {
		g.t.Fatalf("pair: %d %s", w.Code, w.Body)
	}
	var got struct{ HelperID, Secret string }
	json.Unmarshal(w.Body.Bytes(), &got)
	return &fakeHelper{g: g, id: got.HelperID, secret: got.Secret}
}

// moveProofOf is what the helper's link.MoveProof sends: code signed with
// the Move key of secret.
func moveProofOf(secret, code string) string {
	return hex.EncodeToString(ed25519.Sign(helpers.MoveKey(secret), []byte("hops-helper-move-v2 "+code)))
}

// repair is the pair-request fields proving f's secret for code (ruling I).
func (f *fakeHelper) repair(code string) map[string]string {
	return map[string]string{"helperId": f.id, "moveProof": moveProofOf(f.secret, code)}
}

func (f *fakeHelper) auth() string { return "HOPS-Helper " + f.id + "." + f.secret }

// link opens the command stream (and says hello with link and runs).
func (f *fakeHelper) link(link int, runs ...string) *http.Response {
	f.g.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	f.g.t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", f.g.srv.URL+"/api/helpers/link", nil)
	req.Header.Set("Authorization", f.auth())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.g.t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		cancel()
		return resp
	}
	f.cancel, f.cmds, f.ended = cancel, make(chan helpers.Command, 100), make(chan struct{})
	go func(cmds chan helpers.Command, ended chan struct{}) {
		defer close(ended)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			var c helpers.Command
			json.Unmarshal(sc.Bytes(), &c)
			cmds <- c
		}
	}(f.cmds, f.ended)
	if runs == nil {
		runs = []string{}
	}
	if w := f.report(map[string]any{"hello": map[string]any{"version": "3.2.0", "os": cmp.Or(f.os, "linux"), "arch": "amd64",
		"account": "jo", "folder": "/home/jo/HOPS actions", "link": link, "runs": runs}}); w.Code != http.StatusNoContent {
		f.g.t.Fatalf("hello: %d %s", w.Code, w.Body)
	}
	return resp
}

func (f *fakeHelper) report(body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/helpers/report", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", f.auth())
	return f.g.do(req)
}

func (f *fakeHelper) events(evs ...helpers.ReportEvent) {
	f.g.t.Helper()
	if w := f.report(map[string]any{"events": evs}); w.Code != http.StatusNoContent {
		f.g.t.Fatalf("events: %d %s", w.Code, w.Body)
	}
}

// next waits for the next command that isn't a ping.
func (f *fakeHelper) next() helpers.Command {
	f.g.t.Helper()
	for {
		select {
		case c := <-f.cmds:
			if c.Type != "ping" {
				return c
			}
		case <-time.After(5 * time.Second):
			f.g.t.Fatal("no command came")
		}
	}
}

func TestHelperPairCodeSingleUse(t *testing.T) {
	g := newHelperRig(t)
	code := g.mintCode()
	w := g.pair(code, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("pair: %d %s", w.Code, w.Body)
	}
	var got map[string]string
	json.Unmarshal(w.Body.Bytes(), &got)
	if got["helperId"] == "" || got["secret"] == "" {
		t.Fatalf("pair answered %s", w.Body)
	}
	w = g.pair(code, nil)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `"error":"code-invalid"`) {
		t.Errorf("second use: %d %s", w.Code, w.Body)
	}
	w = g.pair("0000-0000-0000-0000", nil)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `"error":"code-invalid"`) {
		t.Errorf("unknown code: %d %s", w.Code, w.Body)
	}
	// The secret is stored only as a hash.
	var hash []byte
	g.sdb.QueryRow(`SELECT secret_hash FROM helpers WHERE id = ?`, got["helperId"]).Scan(&hash)
	if len(hash) != 32 || bytes.Contains(hash, []byte(got["secret"])) {
		t.Errorf("secret_hash %x", hash)
	}
	// Listed for the admin, offline.
	w = g.admin("GET", "/api/helpers", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"pgdev"`) || !strings.Contains(w.Body.String(), `"online":false`) {
		t.Errorf("list: %d %s", w.Code, w.Body)
	}
	// When each computer was added (W4: the page tells same-named computers apart by it).
	var listed []struct {
		CreatedAt time.Time `json:"createdAt"`
		PairedAt  time.Time `json:"pairedAt"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil || len(listed) != 1 || listed[0].CreatedAt.IsZero() ||
		time.Since(listed[0].CreatedAt) > time.Minute || !listed[0].PairedAt.Equal(listed[0].CreatedAt) {
		t.Errorf("createdAt/pairedAt: %v %s", err, w.Body)
	}
}

// Ruling F: a re-pair carrying the current id and secret keeps the helper.
func TestHelperPairAgainKeepsIdentity(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	// Added (and paired) a day ago.
	dayAgo := time.Now().Add(-24 * time.Hour).UnixMilli()
	if _, err := g.sdb.Exec(`UPDATE helpers SET added_at = ?, paired_at = ? WHERE id = ?`, dayAgo, dayAgo, f.id); err != nil {
		t.Fatal(err)
	}
	code := g.mintCode()
	minted := time.Now()
	w := g.pair(code, map[string]string{"helperId": f.id, "moveProof": moveProofOf(f.secret, code), "version": "3.2.1"})
	var got map[string]string
	json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 200 || got["helperId"] != f.id || got["secret"] == f.secret {
		t.Fatalf("re-pair: %d %s", w.Code, w.Body)
	}
	if r := f.report(map[string]any{"events": []any{}}); r.Code != http.StatusUnauthorized {
		t.Errorf("old secret still works: %d", r.Code)
	}
	var n int
	g.sdb.QueryRow(`SELECT COUNT(*) FROM helpers`).Scan(&n)
	if n != 1 {
		t.Errorf("%d helpers after re-pair", n)
	}
	// The list says it paired again (pairedAt moves on, createdAt doesn't): the Add a computer page
	// tells by it that its code was used though no new computer appeared.
	var listed []struct {
		ID        string    `json:"id"`
		CreatedAt time.Time `json:"createdAt"`
		PairedAt  time.Time `json:"pairedAt"`
	}
	l := g.admin("GET", "/api/helpers", "")
	if err := json.Unmarshal(l.Body.Bytes(), &listed); err != nil || len(listed) != 1 {
		t.Fatalf("list: %v %s", err, l.Body)
	}
	if h := listed[0]; time.Since(h.CreatedAt) < 23*time.Hour || h.PairedAt.Before(minted.Add(-time.Second)) {
		t.Errorf("createdAt %v, pairedAt %v (code made %v)", h.CreatedAt, h.PairedAt, minted)
	}
}

// v1Proof is the old (before v2) re-pair proof.
func v1Proof(secret, code string) string {
	sum := sha256.Sum256([]byte(secret))
	mac := hmac.New(sha256.New, sum[:])
	mac.Write([]byte("hops-helper-repair-v1 " + code))
	return hex.EncodeToString(mac.Sum(nil))
}

// codeWorks: code is unused and unexpired in the tables.
func (g *helperRig) codeWorks(code string) bool {
	g.t.Helper()
	ok, err := store.CheckHelperCode(context.Background(), g.sdb, code, time.Now().UnixMilli())
	if err != nil {
		g.t.Fatal(err)
	}
	return ok
}

// A computer whose Move key HOPS doesn't hold (every pairing stores it with the computer, so only a damaged
// database lacks it): its Move is refused in plain words that say what to do, and the code stays unused.
func TestPairMoveKeyMissingSaid(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	if _, err := g.sdb.Exec(`DELETE FROM helper_move_keys`); err != nil {
		t.Fatal(err)
	}
	code := g.mintCode()
	w := g.pair(code, f.repair(code))
	g.wantCode(w, http.StatusConflict, "move-not-ready",
		"HOPS can't check that this is the same computer, because what it keeps about this computer is incomplete. Remove the computer in HOPS (Settings › HOPS helpers), then add it again from Add a computer.")
	if !g.codeWorks(code) {
		t.Error("the refused Move used the code")
	}
}

// warnRecorder keeps the Warn records slog is given.
type warnRecorder struct {
	mu   sync.Mutex
	recs []map[string]slog.Value
}

func (h *warnRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (h *warnRecorder) Handle(_ context.Context, r slog.Record) error {
	if r.Level != slog.LevelWarn {
		return nil
	}
	m := map[string]slog.Value{"msg": slog.StringValue(r.Message)}
	r.Attrs(func(a slog.Attr) bool { m[a.Key] = a.Value; return true })
	h.mu.Lock()
	defer h.mu.Unlock()
	h.recs = append(h.recs, m)
	return nil
}
func (h *warnRecorder) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *warnRecorder) WithGroup(string) slog.Handler      { return h }

// take returns the records about refused reports since the last take.
func (h *warnRecorder) take() []map[string]slog.Value {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]slog.Value
	for _, r := range h.recs {
		if strings.Contains(r["msg"].String(), "too many reports") {
			out = append(out, r)
		}
	}
	h.recs = nil
	return out
}

// L5: reports are limited per helper (by id), so one computer can't flood
// HOPS; another computer is unaffected in the same minute. HOPS's log says
// when it refuses, once a minute per computer, with the count and name.
func TestReportRateLimitedPerHelper(t *testing.T) {
	rec := &warnRecorder{}
	prev := slog.Default()
	slog.SetDefault(slog.New(rec))
	defer slog.SetDefault(prev)
	g := newHelperRig(t)
	clk := time.Now()
	g.rt.reportRefusals.now = func() time.Time { return clk }
	h1, h2 := g.newHelper(), g.newHelper()
	empty := map[string]any{"events": []any{}}
	for i := 0; i < 12000; i++ {
		if w := h1.report(empty); w.Code != http.StatusNoContent {
			t.Fatalf("report %d: %d %s", i+1, w.Code, w.Body)
		}
	}
	if recs := rec.take(); len(recs) != 0 {
		t.Fatalf("logged a refusal before any: %v", recs)
	}
	g.wantCode(h1.report(empty), http.StatusTooManyRequests, "report-rate-limited",
		"This computer sent HOPS too many reports in the last minute. It sends them again shortly.")
	recs := rec.take()
	if len(recs) != 1 || recs[0]["count"].Int64() != 1 || recs[0]["name"].String() != "pgdev" || recs[0]["helper"].String() != h1.id {
		t.Fatalf("first refusal logged %v, want 1 record, count 1, name pgdev", recs)
	}
	for i := 0; i < 3; i++ {
		g.wantCode(h1.report(empty), http.StatusTooManyRequests, "report-rate-limited", "")
	}
	if recs := rec.take(); len(recs) != 0 {
		t.Fatalf("logged again within the minute: %v", recs)
	}
	clk = clk.Add(61 * time.Second) // the log's clock only; the limiter's window is real time
	g.wantCode(h1.report(empty), http.StatusTooManyRequests, "report-rate-limited", "")
	if recs := rec.take(); len(recs) != 1 || recs[0]["count"].Int64() != 4 {
		t.Fatalf("after the minute: %v, want 1 record with count 4 (3 held over + 1)", recs)
	}
	if w := h2.report(empty); w.Code != http.StatusNoContent {
		t.Errorf("another computer: %d %s", w.Code, w.Body)
	}
}

// Ruling I: a re-pair naming a known helper with a wrong proof (or the raw
// secret, as before) is refused with its own words; no helper is added and
// the code stays unused.
func TestHelperRepairWrongProofRefused(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	code := g.mintCode()
	for name, extra := range map[string]map[string]string{
		"wrong proof": {"helperId": f.id, "moveProof": moveProofOf("not its secret", code)},
		"raw secret":  {"helperId": f.id, "secret": f.secret},
		// A helper from before v2 sends "proof", HMAC keyed by the
		// secret's hash: something a copy of the database could make.
		"v1 proof":              {"helperId": f.id, "proof": v1Proof(f.secret, code)},
		"v1 proof as moveProof": {"helperId": f.id, "moveProof": v1Proof(f.secret, code)},
	} {
		w := g.pair(code, extra)
		g.wantCode(w, http.StatusUnauthorized, "repair-refused", "")
		if !strings.Contains(w.Body.String(), "Remove the computer in HOPS") {
			t.Errorf("%s: %s", name, w.Body)
		}
	}
	var n int
	g.sdb.QueryRow(`SELECT COUNT(*) FROM helpers`).Scan(&n)
	if n != 1 {
		t.Errorf("%d helpers after refused re-pairs", n)
	}
	if !g.codeWorks(code) {
		t.Error("a refused re-pair used the code")
	}
}

// A computer that moves to HOPS's new address re-pairs with its proof: the
// same helper, so the tiles naming it still run on it.
func TestHelperMoveKeepsIdAndTiles(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	code := g.mintCode()
	w := g.pair(code, f.repair(code))
	var got struct{ HelperID, Secret string }
	json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != 200 || got.HelperID != f.id {
		t.Fatalf("move: %d %s", w.Code, w.Body)
	}
	moved := &fakeHelper{g: g, id: got.HelperID, secret: got.Secret}
	moved.link(1)
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	if c := moved.next(); c.Type != "run" || c.RunID != id || c.Action != "say-hello" {
		t.Errorf("the moved computer got %+v", c)
	}
}

// The helper routes take no session and need no CSRF token; a session alone
// never opens them.
func TestHelperRoutesBearerOnlyNoCSRF(t *testing.T) {
	g := newHelperRig(t)
	// Pairing with a browser's cookies but no CSRF token works: cookies are
	// never read there.
	req := httptest.NewRequest("POST", "/api/helpers/pair", strings.NewReader(pairBody(g.mintCode(), nil)))
	req.Header.Set("Cookie", "hops_session="+g.session+"; hops_csrf="+g.csrf)
	if w := g.do(req); w.Code != http.StatusOK {
		t.Fatalf("pair with cookies, no CSRF: %d %s", w.Code, w.Body)
	}
	f := g.newHelper()
	if w := f.report(map[string]any{"events": []any{}}); w.Code != http.StatusNoContent {
		t.Errorf("report with credential, no CSRF: %d %s", w.Code, w.Body)
	}
	for _, p := range []struct{ method, path string }{{"GET", "/api/helpers/link"}, {"POST", "/api/helpers/report"}} {
		req := httptest.NewRequest(p.method, p.path, strings.NewReader(`{"events":[]}`))
		req.Header.Set("Cookie", "hops_session="+g.session+"; hops_csrf="+g.csrf)
		req.Header.Set("X-CSRF-Token", g.csrf)
		// The browser's Bearer session is not a helper credential either.
		req.Header.Set("Authorization", "Bearer "+g.session)
		w := g.do(req)
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `"error":"helper-removed"`) {
			t.Errorf("%s %s with a session: %d %s", p.method, p.path, w.Code, w.Body)
		}
	}
}

func TestHelperLinkPingsAndIsReplaced(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	resp := f.link(1)
	if ct := resp.Header.Get("Content-Type"); ct != "application/x-ndjson" {
		t.Errorf("Content-Type %q", ct)
	}
	if !g.rt.helperReg.Online(f.id) {
		t.Fatal("not online")
	}
	g.ticks <- time.Now()
	select {
	case c := <-f.cmds:
		if c.Type != "ping" {
			t.Errorf("got %+v", c)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no ping")
	}
	w := g.admin("GET", "/api/helpers", "")
	if !strings.Contains(w.Body.String(), `"online":true`) || !strings.Contains(w.Body.String(), `"link":1`) {
		t.Errorf("list: %s", w.Body)
	}

	// A second link from the same helper replaces the first.
	first := f.ended
	f.link(1)
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("the older link stayed open")
	}
	if !g.rt.helperReg.Online(f.id) {
		t.Error("offline after being replaced")
	}
	g.ticks <- time.Now()
	select {
	case c := <-f.cmds:
		if c.Type != "ping" {
			t.Errorf("got %+v", c)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the new link has no ping")
	}
}

func TestHelperRemovedIsRefusedAndCut(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	f.link(1)
	if w := g.admin("DELETE", "/api/helpers/"+f.id, ""); w.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	select {
	case <-f.ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the removed helper's link stayed open")
	}
	if w := f.report(map[string]any{"events": []any{}}); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `"error":"helper-removed"`) {
		t.Errorf("report after remove: %d %s", w.Code, w.Body)
	}
	if resp := f.link(1); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("link after remove: %d", resp.StatusCode)
	}
}

// H2: a helper whose first install failed takes itself out of HOPS with
// its own credential, as an admin's Remove would: its credential is dead
// after. Nothing else opens the route, it can only remove the helper whose
// secret it presents, and only while that helper is unused: one that has
// linked is refused (409 established) and kept.
func TestHelperUnpairRemovesOnlyItself(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	other := g.newHelper()
	unpair := func(auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/helpers/unpair", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		return g.do(req)
	}
	for _, bad := range []string{"", "HOPS-Helper " + f.id + ".wrong", "HOPS-Helper " + f.id + "." + other.secret,
		"HOPS-Helper " + other.id, "Bearer " + g.session} {
		if w := unpair(bad); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `"error":"helper-removed"`) {
			t.Errorf("unpair with %q: %d %s", bad, w.Code, w.Body)
		}
	}
	// A browser session (cookie and CSRF token) doesn't open it either.
	req := httptest.NewRequest("POST", "/api/helpers/unpair", nil)
	req.Header.Set("Cookie", "hops_session="+g.session+"; hops_csrf="+g.csrf)
	req.Header.Set("X-CSRF-Token", g.csrf)
	if w := g.do(req); w.Code != http.StatusUnauthorized {
		t.Errorf("unpair with a session: %d %s", w.Code, w.Body)
	}
	req = httptest.NewRequest("GET", "/api/helpers/unpair", nil)
	req.Header.Set("Authorization", f.auth())
	if w := g.do(req); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET unpair: %d", w.Code)
	}

	// Unused since pairing: removed.
	if w := unpair(f.auth()); w.Code != http.StatusNoContent {
		t.Fatalf("unpair: %d %s", w.Code, w.Body)
	}
	if w := f.report(map[string]any{"events": []any{}}); w.Code != http.StatusUnauthorized {
		t.Errorf("report after unpair: %d %s", w.Code, w.Body)
	}
	if w := unpair(f.auth()); w.Code != http.StatusUnauthorized {
		t.Errorf("second unpair: %d %s", w.Code, w.Body)
	}
	list := g.admin("GET", "/api/helpers", "")
	if strings.Contains(list.Body.String(), `"id":"`+f.id+`"`) || !strings.Contains(list.Body.String(), `"id":"`+other.id+`"`) {
		t.Errorf("list after unpair: %s", list.Body)
	}

	// Established (it has linked): refused, nothing removed, its link stays.
	other.link(1)
	w := unpair(other.auth())
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"error":"established"`) {
		t.Errorf("unpair of an established helper: %d %s", w.Code, w.Body)
	}
	if !g.rt.helperReg.Online(other.id) {
		t.Error("the established helper's link was cut")
	}
	if w := other.report(map[string]any{"events": []any{}}); w.Code != http.StatusNoContent {
		t.Errorf("the established helper's report: %d %s", w.Code, w.Body)
	}
	if list := g.admin("GET", "/api/helpers", ""); !strings.Contains(list.Body.String(), `"id":"`+other.id+`"`) {
		t.Errorf("the established helper isn't listed: %s", list.Body)
	}
}

func TestHelperReportBodyCap(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	f.link(1)
	// Just under 1 MiB of events is taken (they're for no run HOPS has).
	line := strings.Repeat("x", 60<<10)
	var evs []helpers.ReportEvent
	for i := 1; i <= 16; i++ {
		evs = append(evs, helpers.ReportEvent{RunID: "r", Seq: uint64(i), Kind: "out", Line: line})
	}
	b, _ := json.Marshal(map[string]any{"events": evs})
	if len(b) >= reportLimit || len(b) < 900<<10 {
		t.Fatalf("body is %d bytes", len(b))
	}
	if w := f.report(json.RawMessage(b)); w.Code != http.StatusNoContent {
		t.Errorf("%d-byte report: %d %s", len(b), w.Code, w.Body)
	}
	big := `{"events":[{"runId":"r","seq":1,"kind":"out","line":"` + strings.Repeat("x", reportLimit) + `"}]}`
	w := f.report(json.RawMessage(big))
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), `"error":"report-too-large"`) {
		t.Errorf("too big: %d %s", w.Code, w.Body)
	}
	for _, bad := range []string{`{}`, `{"hello":{},"events":[]}`, `not json`, `{"actions":{"id":"x","listing":3}}`} {
		if w := f.report(json.RawMessage(bad)); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
}

// actionsAnswer is GET /api/helpers/{id}/actions's answer, read strictly: which keys it has, and each one.
func (g *helperRig) actions(id string) (int, map[string]json.RawMessage) {
	g.t.Helper()
	w := g.admin("GET", "/api/helpers/"+id+"/actions", "")
	var m map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		g.t.Fatalf("actions answer %d %s: %v", w.Code, w.Body, err)
	}
	return w.Code, m
}

// answerKeys is m's keys, sorted, joined by commas.
func answerKeys(m map[string]json.RawMessage) string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return strings.Join(ks, ",")
}

// actionsProblem is the answer's problem: it must be the only key (no list, no time: nothing old shown as current).
func actionsProblem(t *testing.T, code int, m map[string]json.RawMessage) string {
	t.Helper()
	if code != http.StatusOK || answerKeys(m) != "problem" {
		t.Fatalf("want only a problem, got %d %v", code, answerKeys(m))
	}
	var p string
	json.Unmarshal(m["problem"], &p)
	return p
}

// answerList is the fake helper answering HOPS's next list request with listing.
func (f *fakeHelper) answerList(listing any) {
	f.g.t.Helper()
	c := f.next()
	if c.Type != "list" || c.ID == "" {
		f.g.t.Fatalf("command %+v", c)
	}
	if w := f.report(map[string]any{"actions": map[string]any{"id": c.ID, "listing": listing}}); w.Code != http.StatusNoContent {
		f.g.t.Fatalf("actions report: %d %s", w.Code, w.Body)
	}
}

// askActions asks for f's scripts list in the background, the fake helper answering (or not) meanwhile.
func (g *helperRig) askActions(id string) chan [2]any {
	done := make(chan [2]any, 1)
	go func() {
		code, m := g.actions(id)
		done <- [2]any{code, m}
	}()
	return done
}

// The scripts list is asked live and never stored (phase 3.8 a4): a live answer is the listing with when
// (now, UTC with Z) and nothing else; when the computer then doesn't answer, the answer is only the problem,
// never the list it sent before; an unknown computer is 404.
func TestHelperActionsLiveThenStale(t *testing.T) {
	g := newHelperRig(t)
	fire := make(chan time.Time, 1)
	g.rt.helperReg.After = func(time.Duration) <-chan time.Time { return fire }
	f := g.newHelper()
	f.link(1)
	before := time.Now().UTC()
	done := g.askActions(f.id)
	f.answerList(map[string]any{"folder": "/home/jo/HOPS actions", "actions": []any{map[string]string{"name": "say-hello"}}, "ignored": []any{}})
	got := <-done
	code, live := got[0].(int), got[1].(map[string]json.RawMessage)
	if code != 200 || answerKeys(live) != "at,listing" || !strings.Contains(string(live["listing"]), "say-hello") {
		t.Fatalf("live: %d %v", code, live)
	}
	var at string
	json.Unmarshal(live["at"], &at)
	when, err := time.Parse(time.RFC3339Nano, at)
	if !strings.HasSuffix(at, "Z") || err != nil || when.Before(before.Add(-time.Second)) || when.After(time.Now().Add(time.Second)) {
		t.Errorf("at %q is not now in UTC with Z", at)
	}

	// Asked again, it doesn't answer: the problem only, no old list.
	done = g.askActions(f.id)
	if c := f.next(); c.Type != "list" {
		t.Fatalf("command %+v", c)
	}
	fire <- time.Now()
	got = <-done
	if p := actionsProblem(t, got[0].(int), got[1].(map[string]json.RawMessage)); strings.Contains(p, "say-hello") || p == "" {
		t.Errorf("after a failure: %q", p)
	}
	if code, _ := g.actions("nope"); code != http.StatusNotFound {
		t.Errorf("unknown: %d", code)
	}
}

// A computer that isn't connected: "Couldn't reach" and why, with what to check; no list.
func TestHelperActionsOfflineSaysCouldntReach(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	code, m := g.actions(f.id)
	if p := actionsProblem(t, code, m); p != "Couldn't reach \"pgdev\" — it isn't connected to HOPS. Check it is switched on and the HOPS helper is running." {
		t.Errorf("offline: %q", p)
	}
}

// A helper that speaks another link protocol: the existing words to update it; no list.
func TestHelperActionsOutdatedSaysUpdate(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	f.link(2)
	code, m := g.actions(f.id)
	if p := actionsProblem(t, code, m); p != runErrorText(helpers.CodeOutdated, "pgdev") {
		t.Errorf("outdated: %q", p)
	}
}

// No answer within 10 seconds (the timer injected): "Couldn't reach" with that why; no list. Its listing coming
// after is taken (204) but handed to nobody and kept nowhere, and logged: the next ask, again unanswered, has no list.
func TestHelperActionsNoAnswerWithin10Seconds(t *testing.T) {
	rec := &warnRecorder{}
	prev := slog.Default()
	slog.SetDefault(slog.New(rec))
	defer slog.SetDefault(prev)
	g := newHelperRig(t)
	fire := make(chan time.Time, 1)
	waits := make(chan time.Duration, 4)
	g.rt.helperReg.After = func(d time.Duration) <-chan time.Time { waits <- d; return fire }
	f := g.newHelper()
	f.link(1)
	done := g.askActions(f.id)
	c := f.next()
	if c.Type != "list" {
		t.Fatalf("command %+v", c)
	}
	fire <- time.Now()
	got := <-done
	const words = "Couldn't reach \"pgdev\" — it didn't answer within 10 seconds. Check it is switched on and the HOPS helper is running."
	if p := actionsProblem(t, got[0].(int), got[1].(map[string]json.RawMessage)); p != words {
		t.Errorf("no answer: %q", p)
	}
	if d := <-waits; d != 10*time.Second {
		t.Errorf("waited %s, want 10s", d)
	}
	if w := f.report(map[string]any{"actions": map[string]any{"id": c.ID, "listing": map[string]any{"folder": "/f", "actions": []any{map[string]string{"name": "late-one"}}}}}); w.Code != http.StatusNoContent {
		t.Fatalf("late report: %d %s", w.Code, w.Body)
	}
	logged := false
	rec.mu.Lock()
	for _, r := range rec.recs {
		if strings.Contains(r["msg"].String(), "after HOPS stopped waiting") && r["helper"].String() == f.id {
			logged = true
		}
	}
	rec.mu.Unlock()
	if !logged {
		t.Error("the late list wasn't logged")
	}
	var n int
	if err := g.sdb.QueryRow(`SELECT count(*) FROM helpers WHERE id = ?`, f.id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("helper row: %d %v", n, err)
	}
	if strings.Contains(dumpTablesText(t, g.sdb), "late-one") || strings.Contains(dumpTablesText(t, g.db), "late-one") {
		t.Error("the late list was stored")
	}
	done = g.askActions(f.id)
	if c := f.next(); c.Type != "list" {
		t.Fatalf("command %+v", c)
	}
	fire <- time.Now()
	got = <-done
	if p := actionsProblem(t, got[0].(int), got[1].(map[string]json.RawMessage)); p != words {
		t.Errorf("asked again: %q", p)
	}
}

// dumpTablesText is every text cell of every table in db, joined: to prove a value is stored nowhere.
func dumpTablesText(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		names = append(names, n)
	}
	rows.Close()
	if len(names) == 0 {
		t.Fatal("no tables to read")
	}
	var b strings.Builder
	for _, n := range names {
		rs, err := db.Query(`SELECT * FROM "` + n + `"`)
		if err != nil {
			t.Fatalf("reading %s: %v", n, err)
		}
		cols, _ := rs.Columns()
		for rs.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			rs.Scan(ptrs...)
			for _, v := range vals {
				switch x := v.(type) {
				case string:
					b.WriteString(x)
				case []byte:
					b.Write(x)
				}
				b.WriteByte(' ')
			}
		}
		rs.Close()
	}
	return b.String()
}

// Reached, and its folder holds no scripts: the listing (no actions) with when, never a problem; and reached
// but its folder couldn't be read: the listing with folderError, never a problem. Each said apart from
// "Couldn't reach" by its own fields.
func TestHelperActionsReachedEmptyAndFolderUnreadable(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	f.link(1)
	for name, listing := range map[string]map[string]any{
		"empty":      {"folder": "/home/jo/HOPS actions", "actions": []any{}, "ignored": []any{}},
		"unreadable": {"folder": "/home/jo/HOPS actions", "actions": []any{}, "ignored": []any{}, "folderError": "The HOPS helper couldn't list the folder: permission denied"},
	} {
		done := g.askActions(f.id)
		f.answerList(listing)
		got := <-done
		code, m := got[0].(int), got[1].(map[string]json.RawMessage)
		if code != 200 || answerKeys(m) != "at,listing" {
			t.Fatalf("%s: %d %v", name, code, m)
		}
		var l struct {
			Folder      string `json:"folder"`
			Actions     []any  `json:"actions"`
			FolderError string `json:"folderError"`
		}
		if err := json.Unmarshal(m["listing"], &l); err != nil || l.Actions == nil || len(l.Actions) != 0 || l.Folder == "" ||
			(name == "unreadable") != strings.Contains(l.FolderError, "permission denied") {
			t.Errorf("%s: %s %v", name, m["listing"], err)
		}
	}
}

func TestHelperRenameAndValidation(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	if w := g.admin("PATCH", "/api/helpers/"+f.id, `{"name":"Plex box"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Plex box"`) {
		t.Errorf("rename: %d %s", w.Code, w.Body)
	}
	if w := g.admin("PATCH", "/api/helpers/"+f.id, `{"name":"  "}`); w.Code != 400 {
		t.Errorf("blank: %d", w.Code)
	}
	if w := g.admin("PATCH", "/api/helpers/nope", `{"name":"x"}`); w.Code != 404 {
		t.Errorf("unknown: %d", w.Code)
	}
	if w := g.admin("DELETE", "/api/helpers/nope", ""); w.Code != 404 {
		t.Errorf("remove unknown: %d", w.Code)
	}
}

// putTiles stores, in the tables through the store's own save, the dashboard "home" (one tab "Main") with the
// given tiles: an "sshScript" one as a remote script tile (computer, action, signedInOnly absent = signed-in only,
// showOutput, stopAfterMinutes), anything else as a link tile (name, url). Called again, it replaces home's tiles.
func (g *helperRig) putTiles(tiles ...configdoc.Obj) {
	g.t.Helper()
	items := make([]*store.Item, len(tiles))
	for i, tl := range tiles {
		id, _ := tl["id"].(string)
		name, _ := tl["name"].(string)
		it := &store.Item{ID: id, Name: name, Placement: &store.Placement{X: 4 * (i % 12), Y: 4 * (i / 12)}}
		if tl["type"] == "sshScript" {
			sc := &store.Script{WhenClicked: "run", ShowOutput: tl["showOutput"] != false, SignedInOnly: tl["signedInOnly"] != false}
			sc.Computer, _ = tl["computer"].(string)
			sc.Action, _ = tl["action"].(string)
			if m, ok := tl["stopAfterMinutes"].(float64); ok {
				n := int(m)
				sc.StopAfterMinutes = &n
			}
			it.Kind, it.Script = store.KindScript, sc
		} else {
			url, _ := tl["url"].(string)
			it.Kind, it.Link = store.KindLink, &store.Link{URL: url}
		}
		items[i] = it
	}
	home := &store.Dashboard{ID: "home", Name: "Home", Path: "/home", Tabs: []*store.Tab{{ID: "main", Name: "Main", Items: items}}}
	var base int64
	index, err := store.Index(context.Background(), g.sdb)
	if err != nil {
		g.t.Fatal(err)
	}
	for _, e := range index {
		if e.ID == "home" {
			base = e.Revision
		}
	}
	if _, err := store.SaveDashboard(context.Background(), g.sdb, home, base); err != nil {
		g.t.Fatalf("save home: %v", err)
	}
}

// scriptTile is a remote script tile set to Anyone (signedInOnly false), so the
// run tests can start it signed out; a tile without the field is signed-in only.
func scriptTile(id, computer string) configdoc.Obj {
	return configdoc.Obj{"id": id, "type": "sshScript", "name": "Say hello", "action": "say-hello", "computer": computer, "signedInOnly": false}
}

func (g *helperRig) wantCode(w *httptest.ResponseRecorder, status int, code, message string) {
	g.t.Helper()
	var got struct{ Error, Message string }
	json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != status || got.Error != code || (message != "" && got.Message != message) {
		g.t.Errorf("got %d %s, want %d %s %q", w.Code, w.Body, status, code, message)
	}
}

// putTableTile stores, in the tables, the remote script tile "Back up" (id) on the "Main" tab of the dashboard
// "Home", run on computer.
func (g *helperRig) putTableTile(id, computer string) {
	g.t.Helper()
	for _, q := range []string{
		`INSERT OR IGNORE INTO dashboards (id, name, path, position, revision) VALUES ('d-home', 'Home', '/home-a2', 90, 1)`,
		`INSERT OR IGNORE INTO tabs (id, dashboard_id, position, name) VALUES ('t-main', 'd-home', 0, 'Main')`,
	} {
		if _, err := g.sdb.Exec(q); err != nil {
			g.t.Fatalf("%s: %v", q, err)
		}
	}
	if _, err := g.sdb.Exec(`INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES (?, 'script', 't-main', 0, 0, 0, 'Back up')`, id); err != nil {
		g.t.Fatal(err)
	}
	if _, err := g.sdb.Exec(`INSERT INTO script_tiles (item_id, helper_id, script_name) VALUES (?, ?, 'backup.sh')`, id, computer); err != nil {
		g.t.Fatal(err)
	}
}

// Remove from HOPS (owner ruling 1.8: no Remove anyway): while remote script tiles in the tables run on a computer it
// is refused (409 in-use), naming the tiles, force=1 or not; with none it is removed.
func TestHelperRemoveInUseIsRefusedNamingTheTiles(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	other := g.newHelper()
	g.putTableTile("s1", f.id)
	for _, q := range []string{"", "?force=1"} {
		w := g.admin("DELETE", "/api/helpers/"+f.id+q, "")
		g.wantCode(w, http.StatusConflict, "in-use", "")
		var got struct {
			Message string `json:"message"`
			Tiles   int    `json:"tiles"`
			Uses    []struct {
				Dashboard string `json:"dashboard"`
				Place     string `json:"place"`
			} `json:"uses"`
		}
		json.Unmarshal(w.Body.Bytes(), &got)
		if !strings.Contains(got.Message, `the remote script tile "Back up" in the "Main" tab on the dashboard "Home"`) || got.Tiles != 1 ||
			len(got.Uses) != 1 || got.Uses[0].Dashboard != "Home" || !strings.Contains(got.Uses[0].Place, `"Back up"`) {
			t.Errorf("remove%s: %s", q, w.Body)
		}
	}
	if n := countRows(t, g.sdb, `SELECT count(*) FROM helpers WHERE id = ?`, f.id); n != 1 {
		t.Fatal("a refused remove removed it")
	}
	if w := g.admin("DELETE", "/api/helpers/"+other.id, ""); w.Code != http.StatusNoContent {
		t.Fatalf("unused: %d %s", w.Code, w.Body)
	}
	if _, err := g.sdb.Exec(`DELETE FROM items WHERE id = 's1'`); err != nil {
		t.Fatal(err)
	}
	if w := g.admin("DELETE", "/api/helpers/"+f.id, ""); w.Code != http.StatusNoContent {
		t.Fatalf("once no tile uses it: %d %s", w.Code, w.Body)
	}
}

// A hello is kept in the tables: the list shows its facts and when it said them (factsAt); before any hello,
// the pairing's facts, as of the pairing.
func TestHelperHelloFactsAreListedWithWhen(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	type listed struct {
		ID, OS, Arch, Version, Account string
		Link                           int       `json:"link"`
		PairedAt                       time.Time `json:"pairedAt"`
		FactsAt                        time.Time `json:"factsAt"`
	}
	read := func() listed {
		t.Helper()
		w := g.admin("GET", "/api/helpers", "")
		var l []listed
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || w.Code != 200 || len(l) != 1 {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		return l[0]
	}
	if h := read(); h.Arch != "amd64" || h.Link != 0 || h.FactsAt.IsZero() || !h.FactsAt.Equal(h.PairedAt) {
		t.Fatalf("before any hello: %+v", h)
	}
	before := time.Now().Add(-time.Second)
	if w := f.report(map[string]any{"hello": map[string]any{"version": "3.2.5", "os": "linux", "arch": "arm64", "account": "jo",
		"link": 1, "runs": []string{}}}); w.Code != http.StatusNoContent {
		t.Fatalf("hello: %d %s", w.Code, w.Body)
	}
	if h := read(); h.Arch != "arm64" || h.Version != "3.2.5" || h.Account != "jo" || h.Link != 1 || h.FactsAt.Before(before) {
		t.Fatalf("after the hello: %+v", h)
	}
	if n := countRows(t, g.sdb, `SELECT count(*) FROM helpers WHERE id = ? AND last_hello_at IS NOT NULL AND hello_arch = 'arm64'`, f.id); n != 1 {
		t.Fatal("the hello isn't in the tables")
	}
}

// The tables can't be read: the list says so in words (500), never "no computers yet".
func TestHelperListUnreadableIsSaid(t *testing.T) {
	g := newHelperRig(t)
	g.newHelper()
	if _, err := g.sdb.Exec(`ALTER TABLE helpers RENAME TO helpers_gone`); err != nil {
		t.Fatal(err)
	}
	w := g.admin("GET", "/api/helpers", "")
	g.wantCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't read its list of computers. "+plainerr.ReloadAgain)
}

// Review 3.8 N3: an unsaved "last seen" is sent as UTC with a Z (tenet 13), whatever zone the moment came in.
func TestHelperLastSeenUnsavedIsSentAsUTC(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	if _, err := g.sdb.Exec(`CREATE TRIGGER no_seen BEFORE UPDATE OF last_seen_at ON helpers BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 25, 9, 0, 0, 0, time.FixedZone("UTC+1", 3600))
	g.rt.noteHelperSeen(f.id, at)
	w := g.admin("GET", "/api/helpers", "")
	var list []struct {
		LastSeen        string `json:"lastSeen"`
		LastSeenUnsaved bool   `json:"lastSeenUnsaved"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("list: %s", w.Body)
	}
	if !list[0].LastSeenUnsaved || list[0].LastSeen != "2026-11-25T08:00:00Z" {
		t.Fatalf("got %+v, want lastSeen 2026-11-25T08:00:00Z and lastSeenUnsaved", list[0])
	}
}

// Task 162, L9: a "last seen" HOPS couldn't save is kept in memory and the list says so, never an
// older saved time shown as the latest; once a save works the saved time is shown again.
func TestHelperLastSeenUnsavedIsKeptAndSaid(t *testing.T) {
	g := newHelperRig(t)
	f := g.newHelper()
	saved := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	g.rt.noteHelperSeen(f.id, saved)
	if _, err := g.sdb.Exec(`CREATE TRIGGER no_seen BEFORE UPDATE OF last_seen_at ON helpers BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	later := saved.Add(2 * time.Hour)
	g.rt.noteHelperSeen(f.id, later)
	var list []struct {
		ID              string    `json:"id"`
		LastSeen        time.Time `json:"lastSeen"`
		LastSeenUnsaved bool      `json:"lastSeenUnsaved"`
	}
	read := func() {
		list = nil
		w := g.admin("GET", "/api/helpers", "")
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 1 {
			t.Fatalf("list: %s", w.Body)
		}
	}
	read()
	if !list[0].LastSeen.Equal(later) || !list[0].LastSeenUnsaved {
		t.Fatalf("unsaved: %+v, want %v and lastSeenUnsaved", list[0], later)
	}
	if _, err := g.sdb.Exec(`DROP TRIGGER no_seen`); err != nil {
		t.Fatal(err)
	}
	g.rt.noteHelperSeen(f.id, later.Add(time.Minute))
	read()
	if !list[0].LastSeen.Equal(later.Add(time.Minute)) || list[0].LastSeenUnsaved {
		t.Fatalf("saved again: %+v", list[0])
	}
	// A helper removed while its save was failing leaves nothing behind.
	g.rt.helperSeen.at = map[string]time.Time{f.id: later}
	if w := g.admin("DELETE", "/api/helpers/"+f.id, ""); w.Code >= 300 {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if _, kept := g.rt.helperSeen.at[f.id]; kept {
		t.Fatal("the removed helper's unsaved moment is still kept")
	}
}

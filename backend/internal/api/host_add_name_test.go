package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"html"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 5.A5d (owner, 2026-12-20: "yes - sign in on the refusal page to add the name"): an admin who can reach HOPS
// only by a name it doesn't know yet (Docker behind a proxy container, Listen on "This computer only" behind a
// proxy on a computer with no screen) signs in on the "HOPS didn't open" page to add that name.

// proxyName is the name the tests' admin opens HOPS by through a proxy.
const proxyName = "proxy.example"

// pagePost is the refusal page's form posted by Host host from the tests' LAN address, with form fields.
func pagePost(host string, form url.Values) *http.Request {
	req := httptest.NewRequest("POST", addNamePath, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Host = host
	req.RemoteAddr = "192.0.2.50:41000"
	return req
}

// afterTry is the page the browser shows after a try answered w: it follows the answer to the page's own address,
// with the cookie it was given.
func afterTry(t *testing.T, h http.Handler, w *httptest.ResponseRecorder, from string) *httptest.ResponseRecorder {
	t.Helper()
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != from {
		t.Fatalf("%d to %q, want 303 to %q: %s", w.Code, w.Header().Get("Location"), from, w.Body.String())
	}
	req := asHost("GET", from, proxyName, nil, "", "")
	c := cookieSet(w, addNameCookie)
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("the reason's cookie: %v", w.Result().Cookies())
	}
	req.AddCookie(c)
	page := serve(h, req)
	if page.Code != http.StatusMisdirectedRequest {
		t.Fatalf("the page after a try: %d %s", page.Code, page.Body.String())
	}
	// Said once: the page takes the reason back.
	if !slices.ContainsFunc(page.Result().Cookies(), func(c *http.Cookie) bool { return c.Name == addNameCookie && c.MaxAge < 0 }) {
		t.Errorf("the reason's cookie is kept: %v", page.Result().Cookies())
	}
	return page
}

// Task 5.B1b, S3: a try that adds nothing goes back to the page's own address, whichever page it was, and never to
// another website; a reload there posts nothing and no longer says it.
func TestATryThatAddsNothingKeepsThePagesOwnAddress(t *testing.T) {
	useComputerName(t, testsComputerName)
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	const at = "/lab?tab=media&x=%2F1"
	body := html.UnescapeString(serve(h, asHost("GET", at, proxyName, nil, "", "")).Body.String())
	_, rest, _ := strings.Cut(body, `<form method="post" action="`)
	action, _, ok := strings.Cut(rest, `"`)
	if !ok || !strings.HasPrefix(action, addNamePath+"?") {
		t.Fatalf("the form's action: %q in\n%s", action, body)
	}
	post := func(action string) *httptest.ResponseRecorder {
		req := pagePost(proxyName, passwordForm("wrong"))
		u, err := url.Parse(action)
		if err != nil {
			t.Fatal(err)
		}
		req.URL = u
		return serve(h, req)
	}
	page := afterTry(t, h, post(action), at)
	if !strings.Contains(html.UnescapeString(page.Body.String()), "That password is wrong") {
		t.Errorf("the page doesn't say why:\n%s", page.Body.String())
	}
	if again := serve(h, asHost("GET", at, proxyName, nil, "", "")); strings.Contains(again.Body.String(), `class="bad"`) {
		t.Error("a reload says it again")
	}
	for _, elsewhere := range []string{"//evil.example/", `/\evil.example`, "https://evil.example/", "/api/config", "/a\r\nX: y", ""} {
		w := post(addNamePath + "?" + url.Values{addNameFrom: {elsewhere}}.Encode())
		if w.Header().Get("Location") != "/" {
			t.Errorf("from %q: sent to %q", elsewhere, w.Header().Get("Location"))
		}
	}
	// A cookie HOPS didn't set says nothing.
	for _, v := range []string{"99", "-1", "Call this number"} {
		req := asHost("GET", "/", proxyName, nil, "", "")
		req.AddCookie(&http.Cookie{Name: addNameCookie, Value: v})
		if w := serve(h, req); strings.Contains(w.Body.String(), `class="bad"`) {
			t.Errorf("a made-up cookie %q shows a problem", v)
		}
	}
}

func passwordForm(pw string) url.Values { return url.Values{"password": {pw}} }

// sessionCount is how many sign-ins the test HOPS holds.
func sessionCount(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM sessions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// cookieSet is the cookie a response set by that name with a value (not one it cleared), or nil.
func cookieSet(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name && c.Value != "" && c.MaxAge >= 0 {
			return c
		}
	}
	return nil
}

func wrongLogin(h http.Handler) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"password": "wrong"})
	return serve(h, asHost("POST", "/api/auth/login", "192.0.2.10:8080", body, "", ""))
}

// The page offers the form: the name shown large, the warning, a password box and one button naming the name.
func TestTheRefusalPageOffersToSignInAndAddTheName(t *testing.T) {
	useComputerName(t, testsComputerName)
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	w := serve(h, asHost("GET", "/", proxyName, nil, "", ""))
	body := w.Body.String()
	if w.Code != http.StatusMisdirectedRequest {
		t.Fatalf("%d %s", w.Code, body)
	}
	steps, form, found := strings.Cut(body, `<form method="post" action="`+addNamePath+`">`)
	if !found {
		t.Fatalf("no form posting to %s:\n%s", addNamePath, body)
	}
	if !strings.Contains(steps, "Open <code>"+proxyName+"</code> again.") {
		t.Errorf("the form isn't below the steps:\n%s", body)
	}
	for _, want := range []string{
		`<p class="name">` + proxyName + `</p>`,
		"Only add this if it's your own name for HOPS, for example your reverse proxy's. If you didn't type this name, or don't know it, close this page.",
	} {
		if !strings.Contains(steps, want) {
			t.Errorf("the page lacks %q:\n%s", want, body)
		}
	}
	for _, want := range []string{`name="password" type="password"`, `<button type="submit">Add ` + proxyName + ` and open HOPS</button>`} {
		if !strings.Contains(form, want) {
			t.Errorf("the form lacks %q:\n%s", want, form)
		}
	}
	if strings.Count(body, "<button") != 1 || strings.Contains(form, `name="name"`) {
		t.Errorf("want one button and no name field:\n%s", form)
	}
}

// The right password adds the name (at once, no restart), takes it off Names HOPS turned away, signs the admin in
// with the normal sign-in's cookies, and sends the browser to / on the same name; one info line is logged.
func TestTheRightPasswordAddsTheNameAndSignsIn(t *testing.T) {
	useComputerName(t, testsComputerName)
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	var mu sync.Mutex
	var lines []slog.Record
	old := slog.Default()
	slog.SetDefault(slog.New(handlerFunc(func(rec slog.Record) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, rec)
	})))
	t.Cleanup(func() { slog.SetDefault(old) })

	serve(h, asHost("GET", "/", proxyName, nil, "", "")) // turned away once: listed
	if away := r.hosts.TurnedAway(); len(away) != 1 || away[0].Name != proxyName {
		t.Fatalf("turned away: %+v", away)
	}
	before := sessionCount(t, db)
	w := serve(h, pagePost(proxyName+":8443", passwordForm(testAdminPassword)))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("%d %q %s, want 303 to /", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	if got := r.settings.HostNames(); !slices.Equal(got, []string{proxyName}) {
		t.Fatalf("Other names for HOPS: %v", got)
	}
	r.hosts.mu.Lock()
	kept := slices.ContainsFunc(r.hosts.away, func(a store.TurnedAwayName) bool { return a.Name == proxyName })
	r.hosts.mu.Unlock()
	if kept {
		t.Error("still under Names HOPS turned away")
	}
	if n := sessionCount(t, db); n != before+1 {
		t.Fatalf("sessions %d, want %d", n, before+1)
	}
	session, csrf := cookieSet(w, "hops_session"), cookieSet(w, "hops_csrf")
	if session == nil || csrf == nil || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookies: %v", w.Result().Cookies())
	}
	// Signed in by that name, at once.
	check := asHost("GET", "/api/auth/check", proxyName, nil, "", "")
	check.Header.Del("Authorization")
	check.AddCookie(session)
	cw := serve(h, check)
	if cw.Code != http.StatusOK || !strings.Contains(cw.Body.String(), `"authenticated":true`) {
		t.Fatalf("auth check by %s: %d %s", proxyName, cw.Code, cw.Body.String())
	}
	if code := serve(h, asHost("GET", "/api/config", proxyName, nil, "", "")).Code; code != http.StatusOK {
		t.Fatalf("/api/config by %s: %d", proxyName, code)
	}
	mu.Lock()
	defer mu.Unlock()
	n := 0
	for _, l := range lines {
		if strings.Contains(l.Message, "from the page") {
			n++
			if l.Level != slog.LevelInfo {
				t.Errorf("logged at %v", l.Level)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d log lines about the name added from the page, want 1", n)
	}
}

// A wrong password is refused in the sign-in's own words and counted; nothing is added and no one is signed in.
func TestAWrongPasswordOnThePageAddsNothing(t *testing.T) {
	useComputerName(t, testsComputerName)
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	before := sessionCount(t, db)
	w := serve(h, pagePost(proxyName, passwordForm("wrong")))
	if cookieSet(w, "hops_session") != nil {
		t.Fatal("a wrong password signed in")
	}
	w = afterTry(t, h, w, "/")
	if !strings.Contains(w.Body.String(), `<p class="bad" role="alert">That password is wrong, so you aren&#39;t signed in. Check it and try again.</p>`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `action="`+addNamePath+`"`) {
		t.Error("the form isn't offered again")
	}
	if len(r.settings.HostNames()) != 0 || sessionCount(t, db) != before || cookieSet(w, "hops_session") != nil {
		t.Fatalf("a wrong password changed something: names %v", r.settings.HostNames())
	}
	if code := serve(h, asHost("GET", "/api/config", proxyName, nil, "", "")).Code; code != http.StatusMisdirectedRequest {
		t.Errorf("by %s after a wrong password: %d", proxyName, code)
	}
	// Counted: 19 more wrong tries at the normal sign-in use up the limit of 20.
	for i := 0; i < 19; i++ {
		if c := wrongLogin(h).Code; c != http.StatusUnauthorized {
			t.Fatalf("sign-in %d: %d", i+1, c)
		}
	}
	if w := wrongLogin(h); w.Code != http.StatusTooManyRequests {
		t.Fatalf("the page's wrong try wasn't counted: %d %s", w.Code, w.Body.String())
	}
}

// The limit is the normal sign-in's, its counts shared both ways, its words the same; while it holds, even the
// right password adds nothing.
func TestThePageSharesTheSignInLimit(t *testing.T) {
	useComputerName(t, testsComputerName)
	t.Run("sign-in, then the page", func(t *testing.T) {
		r, h, db := setupTestRouterInDir(t, t.TempDir())
		var tooMany string
		for i := 0; i < 21; i++ {
			w := wrongLogin(h)
			if i == 20 {
				if w.Code != http.StatusTooManyRequests {
					t.Fatalf("the sign-in's limit: %d", w.Code)
				}
				tooMany = errorWords(t, w)
			}
		}
		before := sessionCount(t, db)
		w := serve(h, pagePost(proxyName, passwordForm(testAdminPassword)))
		w = afterTry(t, h, w, "/")
		if !strings.Contains(w.Body.String(), `<p class="bad" role="alert">`+tooMany+`</p>`) {
			t.Fatalf("%d %s\nwant %q", w.Code, w.Body.String(), tooMany)
		}
		if len(r.settings.HostNames()) != 0 || sessionCount(t, db) != before {
			t.Fatal("added or signed in past the limit")
		}
	})
	t.Run("the page, then sign-in", func(t *testing.T) {
		_, h, _ := setupTestRouterInDir(t, t.TempDir())
		for i := 0; i < 20; i++ {
			if b := afterTry(t, h, serve(h, pagePost(proxyName, passwordForm("wrong"))), "/").Body.String(); !strings.Contains(b, "That password is wrong") {
				t.Fatalf("page try %d: %s", i+1, b)
			}
		}
		if b := afterTry(t, h, serve(h, pagePost(proxyName, passwordForm("wrong"))), "/").Body.String(); !strings.Contains(b, "Too many") {
			t.Fatalf("the page's own 21st try: %s", b)
		}
		if w := wrongLogin(h); w.Code != http.StatusTooManyRequests {
			t.Fatalf("the sign-in after 20 wrong tries on the page: %d %s", w.Code, w.Body.String())
		}
	})
}

// The name added is the request's own Host, never anything the form sends.
func TestThePageAddsOnlyTheRequestsOwnName(t *testing.T) {
	useComputerName(t, testsComputerName)
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	form := url.Values{"password": {testAdminPassword}, "name": {"evil.example"}, "host": {"evil.example"}, "names": {"other.example"}}
	req := pagePost("PROXY.Example.", form)
	req.URL.RawQuery = "name=evil.example"
	w := serve(h, req)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if got := r.settings.HostNames(); !slices.Equal(got, []string{proxyName}) {
		t.Fatalf("Other names for HOPS: %v, want only %s", got, proxyName)
	}
}

// By a name HOPS knows, the path is the normal router's: nothing is added and no one is signed in.
func TestAKnownNamePostingToTheAddNamePathAddsNothing(t *testing.T) {
	useComputerName(t, testsComputerName)
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	before := sessionCount(t, db)
	for _, host := range []string{"192.0.2.10:8080", testsComputerName, "localhost"} {
		w := serve(h, pagePost(host, url.Values{"password": {testAdminPassword}, "name": {proxyName}}))
		if w.Code == http.StatusSeeOther || w.Code < 400 {
			t.Errorf("by %s: %d %s", host, w.Code, w.Body.String())
		}
	}
	if len(r.settings.HostNames()) != 0 || sessionCount(t, db) != before {
		t.Fatalf("a known name's post changed something: %v", r.settings.HostNames())
	}
	// Only POST: anything else by the unknown name is the refusal itself.
	for _, m := range []string{"GET", "PUT"} {
		req := pagePost(proxyName, passwordForm(testAdminPassword))
		req.Method = m
		if w := serve(h, req); w.Code != http.StatusMisdirectedRequest {
			t.Errorf("%s by %s: %d", m, proxyName, w.Code)
		}
	}
	if len(r.settings.HostNames()) != 0 {
		t.Fatal("added by a method other than POST")
	}
}

// A HOPS whose admin still has the fresh install's password, which everyone knows, never offers the form, and the
// endpoint refuses: nothing is added, no one is signed in, and the password is left as it was.
func TestNoPasswordYetNoFormAndNothingAdded(t *testing.T) {
	useComputerName(t, testsComputerName)
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	if err := store.SetAdmin(context.Background(), db, store.Admin{Username: auth.FreshAdminName, PasswordHash: auth.FreshAdminHash, MustChangePassword: true}); err != nil {
		t.Fatal(err)
	}
	w := serve(h, asHost("GET", "/", proxyName, nil, "", ""))
	body := html.UnescapeString(w.Body.String())
	if strings.Contains(body, "<form") || strings.Contains(body, `type="password"`) {
		t.Fatalf("a form on a HOPS with no password yet:\n%s", body)
	}
	if !strings.Contains(body, "This HOPS still has its first password, so this page can't add the name. Open HOPS by its address first (step 1), sign in and choose a password of your own. Then open this page again.") {
		t.Errorf("the page doesn't say what to do:\n%s", body)
	}
	before := sessionCount(t, db)
	w = serve(h, pagePost(proxyName, passwordForm("admin")))
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "<form") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(r.settings.HostNames()) != 0 || sessionCount(t, db) != before || cookieSet(w, "hops_session") != nil {
		t.Fatal("something was added or signed in")
	}
	a, err := store.ReadAdmin(context.Background(), db)
	if err != nil || a.PasswordHash != auth.FreshAdminHash || !a.MustChangePassword {
		t.Fatalf("the admin changed: %+v %v", a, err)
	}
	// The refusal used none of the limit: 20 wrong sign-ins are still each answered as wrong.
	for i := 0; i < 20; i++ {
		if c := wrongLogin(h).Code; c != http.StatusUnauthorized {
			t.Fatalf("sign-in %d: %d", i+1, c)
		}
	}
}

// A save that fails adds nothing and signs no one in, and the page says so in plain words with what to do.
func TestAFailedSaveOnThePageAddsNothingAndSignsNoOneIn(t *testing.T) {
	useComputerName(t, testsComputerName)
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	refuseWrites(t, r, "host_names")
	before := sessionCount(t, db)
	w := serve(h, pagePost(proxyName, passwordForm(testAdminPassword)))
	if cookieSet(w, "hops_session") != nil {
		t.Fatal("a failed save signed in")
	}
	w = afterTry(t, h, w, "/")
	body := html.UnescapeString(w.Body.String())
	if !strings.Contains(body, "<h1>HOPS didn't open</h1>") {
		t.Fatalf("%d %s", w.Code, body)
	}
	if !strings.Contains(body, `<p class="bad" role="alert">Couldn't add `+proxyName+". Nothing was added and you aren't signed in. Try again;") {
		t.Errorf("not the plain words:\n%s", body)
	}
	main, _, _ := strings.Cut(body, "<details>")
	for _, internal := range []string{"database is locked", "host_names", "sqlite", "RAISE"} {
		if strings.Contains(main, internal) {
			t.Errorf("%q on the page", internal)
		}
	}
	if len(r.settings.HostNames()) != 0 || sessionCount(t, db) != before || cookieSet(w, "hops_session") != nil {
		t.Fatalf("after a failed save: names %v, sessions %d (was %d)", r.settings.HostNames(), sessionCount(t, db), before)
	}
}

// The page's policy lets its form post to the page's own name, and lets no page frame it
// (TestTheRefusalPageCantBeFramed).
func TestTheRefusalPagesFormPostsOnlyToItself(t *testing.T) {
	want := "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
	if unknownNameCSP != want {
		t.Fatalf("policy %q, want %q", unknownNameCSP, want)
	}
	useComputerName(t, testsComputerName)
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	if csp := serve(h, asHost("GET", "/", proxyName, nil, "", "")).Header().Get("Content-Security-Policy"); csp != want {
		t.Errorf("served policy %q", csp)
	}
}

// The body is the password only, under a small limit: a longer one is refused in the sign-in's words and adds
// nothing.
func TestThePagesBodyIsSmall(t *testing.T) {
	useComputerName(t, testsComputerName)
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	w := serve(h, pagePost(proxyName, passwordForm(strings.Repeat("a", int(addNameBodyCap)))))
	w = afterTry(t, h, w, "/")
	if !strings.Contains(w.Body.String(), "The sign-in details are too long.") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(r.settings.HostNames()) != 0 {
		t.Fatal("added")
	}
}

// Safe mode offers no form (it never changes HOPS's data): its refusal page says to open HOPS by its address, and
// a post to the path is turned away like any other request.
func TestSafeModesRefusalPageOffersNoForm(t *testing.T) {
	useComputerName(t, "pi-hops")
	called := 0
	front := NewHostCheck(func() []string { return nil }, "").Front(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called++ }))
	w := serve(front, asHost("GET", "/", proxyName, nil, "", ""))
	body := html.UnescapeString(w.Body.String())
	if w.Code != http.StatusMisdirectedRequest || strings.Contains(body, "<form") {
		t.Fatalf("%d %s", w.Code, body)
	}
	if !strings.Contains(body, "HOPS can't start right now, so this page can't add the name. Open HOPS by its address (step 1) to see why.") {
		t.Errorf("safe mode's words:\n%s", body)
	}
	w = serve(front, pagePost(proxyName, passwordForm(testAdminPassword)))
	if w.Code != http.StatusMisdirectedRequest || called != 0 || cookieSet(w, "hops_session") != nil {
		t.Fatalf("post in safe mode: %d, ran %d", w.Code, called)
	}
}

// A HOPS whose upgrade failed changes nothing until it is fixed: the page offers no form, says where to go, and
// the endpoint refuses.
func TestAFailedUpgradeOffersNoFormAndAddsNothing(t *testing.T) {
	useComputerName(t, testsComputerName)
	r, h, db := setupTestRouterCfg(t, "", &UpgradeOutcome{Failed: true, Plain: "The upgrade failed."}, nil, t.TempDir(), nil, nil)
	body := html.UnescapeString(serve(h, asHost("GET", "/", proxyName, nil, "", "")).Body.String())
	if strings.Contains(body, "<form") || !strings.Contains(body, "HOPS couldn't finish its upgrade, so this page can't add the name now. Open HOPS by its address (step 1) and sign in to see what to do.") {
		t.Fatalf("the page:\n%s", body)
	}
	before := sessionCount(t, db)
	w := serve(h, pagePost(proxyName, passwordForm(testAdminPassword)))
	if w.Code != http.StatusForbidden || len(r.settings.HostNames()) != 0 || sessionCount(t, db) != before {
		t.Fatalf("%d, names %v", w.Code, r.settings.HostNames())
	}
}

// The "HOPS didn't open" page can't be framed by anyone (frame-ancestors 'none', X-Frame-Options DENY): on a
// rebinding name, 'self' is the other website's own origin, which could frame the page and overlay its sign-in.
// Every other page keeps 'self' and SAMEORIGIN.
func TestTheRefusalPageCantBeFramed(t *testing.T) {
	useComputerName(t, testsComputerName)
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	unframed := func(what string, w *httptest.ResponseRecorder) {
		t.Helper()
		csp := w.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, "frame-ancestors 'self'") ||
			w.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: CSP %q, X-Frame-Options %q; want frame-ancestors 'none' and DENY", what, csp, w.Header().Get("X-Frame-Options"))
		}
	}
	unframed("the page", serve(h, asHost("GET", "/", proxyName, nil, "", "")))
	unframed("a wrong password", afterTry(t, h, serve(h, pagePost(proxyName, passwordForm("wrong"))), "/"))
	safe := NewHostCheck(func() []string { return nil }, "").Front(http.NotFoundHandler())
	unframed("safe mode's page", serve(safe, asHost("GET", "/", proxyName, nil, "", "")))
	// A normal page, by a name HOPS knows, is unchanged.
	w := serve(h, asHost("GET", "/", "192.0.2.10:8080", nil, "", ""))
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'self'") || w.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Errorf("a normal page: CSP %q, X-Frame-Options %q; want frame-ancestors 'self' and SAMEORIGIN", csp, w.Header().Get("X-Frame-Options"))
	}
}

package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/weaversgrainthorpe/HOPS/internal/packedfs"
)

// The regression
// guard for every future route. Every pattern registered through Router.handle
// must be classified below, with a reason. The test fails when
//
//   - a registered route is not classified (add it to routeClasses),
//   - a classified route is no longer registered (remove or fix the row),
//   - a protected route answers an anonymous request with anything but 401,
//     for any method,
//   - a state-changing method on a protected route is accepted with a session
//     but no CSRF token, a mismatched token, or a header with no CSRF cookie
//     (must be 403),
//   - a public route answers an anonymous state-changing request with success
//     (it must be classified csrfExempt, with a reason, to do that),
//   - a helper route (bearer credential, no cookies) is opened by a browser
//     session, or isn't one of csrf.go's helperRoutes.

type routeClass int

const (
	// classPublic: reachable without a session. Read-only: GET (and HEAD).
	classPublic routeClass = iota
	// classProtected: wrapped by Router.protected (admin session + CSRF on
	// state-changing methods) for every method.
	classProtected
	// classCSRFExempt: reachable without a session AND accepts a
	// state-changing method without a CSRF token.
	classCSRFExempt
	// classHelper: the HOPS helper's own routes (csrf.go helperRoutes): no
	// session and no cookies; a one-time code (pair) or the helper's
	// credential in Authorization authorises them, so they are exempt from
	// CSRF. A browser session alone never opens one.
	classHelper
)

type routeRule struct {
	class  routeClass
	reason string
	// protectedMethods: for a public route that also accepts admin-only
	// methods (split at registration by Router.publicRead, which sends them
	// through Router.protected), the methods that must behave as protected:
	// 401 anonymous, 403 without CSRF.
	protectedMethods []string
}

var routeClasses = map[string]routeRule{
	// ---- public ----
	"/api/health":                {class: classPublic, reason: "liveness probe for the container/monitoring; no data"},
	"/api/version":               {class: classPublic, reason: "build version shown on the login page and in the footer"},
	"/api/licences":              {class: classPublic, reason: "About's download of the licences of what HOPS is built from: fixed text built into HOPS, GET only"},
	"/api/version/latest":        {class: classPublic, reason: "the latest HOPS on GitHub for About HOPS (version numbers only, from HOPS's memory; GitHub is asked only by POST Check now); POST (Check now) goes through protected via publicRead", protectedMethods: []string{"POST"}},
	"/api/config":                {class: classPublic, reason: "dashboards are public to view (SECURITY.md); serves dashboard content only, GET only"},
	"/api/config/dashboard/":     {class: classPublic, reason: "one dashboard of the public config, same visibility as GET /api/config; GET only"},
	"/api/status/":               {class: classPublic, reason: "tile status dots for viewers on public dashboards; keyed by random entry ids"},
	"/api/status":                {class: classPublic, reason: "the same status dots, many tiles in one GET (the page's poll); keyed by random entry ids; statusBatchesPerMinute per client"},
	"/api/auth/check":            {class: classPublic, reason: "tells the SPA whether the caller holds a session; reveals nothing else"},
	"/api/icon-categories":       {class: classProtected, reason: "the icon library's categories (admin screens only; Task 93: icon names can be tile names)"},
	"/api/icons":                 {class: classProtected, reason: "the icon library (admin screens only; Task 93: a found icon is named after its tile); tiles load their pictures from /pictures/ and the built-in icon routes"},
	"/api/icons/dashboard/":      {class: classPublic, reason: "bundled dashboard-icons set rendered in tiles (sandboxing CSP)"},
	"/api/icons/iconify/":        {class: classPublic, reason: "built-in icon set data (Material Design, Simple Icons, Font Awesome; JSON, no names) drawn in tiles"},
	"/api/backgrounds":           {class: classProtected, reason: "the picture library (admin screens only, Task 93); dashboards load their pictures from /pictures/ and /presets/"},
	"/presets/":                  {class: classPublic, reason: "bundled preset background images"},
	"/pictures/":                 {class: classPublic, reason: "the admin's own icons and backgrounds by fingerprint, rendered on dashboards (sandboxing CSP)"},
	"/pictures":                  {class: classPublic, reason: "the page, as at \"/\", for a dashboard whose address is /pictures"},
	"/":                          {class: classPublic, reason: "the embedded SPA shell and its static assets"},
	"/api/helpers/install.sh":    {class: classPublic, reason: "the Linux install script an Add a computer line pipes to sh: GET/HEAD only, and only with an unused pairing code under an hour old or an update key HOPS signed (401 otherwise; helper_install_test.go)"},
	"/api/helpers/install.ps1":   {class: classPublic, reason: "the Windows install script an Add a computer line runs: GET/HEAD only, same code or update key as install.sh"},
	"/api/helpers/uninstall.ps1": {class: classPublic, reason: "the Windows uninstall script: GET/HEAD only, fixed text with no secret and nothing from the request, only runs the helper program already on that computer, in a PowerShell the person opened as administrator; rate-limited like the install scripts"},
	"/api/helpers/download/":     {class: classPublic, reason: "the HOPS helper downloads the install scripts fetch: GET/HEAD only, with an admin session, an unused pairing code under an hour old, or an update key (401 otherwise)"},

	// ---- csrf-exempt ----
	"/api/auth/login": {class: classCSRFExempt, reason: "no session exists yet, so there is no CSRF token to double-submit; rate-limited"},
	"/api/runs":       {class: classCSRFExempt, reason: "anyone who can see a remote script tile may run it (signed-in-only tiles need a session); runs are asked for by tile id only; POSTs must be JSON, a signed-in caller's need the CSRF token; 30 new runs/min per client"},
	"/api/runs/":      {class: classCSRFExempt, reason: "follow (GET events) or stop (POST, JSON only; CSRF token when signed in) a tile's run; a signed-in-only tile's run refuses signed-out callers; GET tile / computers read whether a tile's computer is connected (a signed-in-only tile is absent for signed-out callers)"},

	// ---- helper (bearer credential, no cookies) ----
	"/api/helpers/pair":   {class: classHelper, reason: "a helper exchanges a one-time pairing code (minted by the admin, 1 hour, single use) for its credential; rate-limited"},
	"/api/helpers/link":   {class: classHelper, reason: "a paired helper's command stream; its credential only"},
	"/api/helpers/report": {class: classHelper, reason: "a paired helper's hello, actions and run output; its credential only"},
	"/api/helpers/unpair": {class: classHelper, reason: "a paired helper removes itself (a failed first install); its credential only, and only the helper it names"},

	// ---- protected ----
	"/api/dashboards":                   {class: classProtected, reason: "dashboard create/list (admin)"},
	"/api/dashboards/":                  {class: classProtected, reason: "dashboard read/save/delete and tile operations (admin)"},
	"/api/auth/logout":                  {class: classProtected, reason: "ends the admin session"},
	"/api/auth/change-password":         {class: classProtected, reason: "changes the admin password"},
	"/api/config/export":                {class: classProtected, reason: "exports the full config (admin)"},
	"/api/config/import":                {class: classProtected, reason: "replaces the config (admin)"},
	"/api/config/reset":                 {class: classProtected, reason: "wipes the config (admin)"},
	"/api/notices/":                     {class: classProtected, reason: "dismisses one-time admin notices; GET …/report downloads an upgrade's or a restore's report"},
	"/api/backups":                      {class: classProtected, reason: "list/create backups (admin)"},
	"/api/backups/":                     {class: classProtected, reason: "download/restore/delete/upload/cleanup backups (admin)"},
	"/api/settings":                     {class: classProtected, reason: "lists app settings (admin)"},
	"/api/about":                        {class: classProtected, reason: "data folder for the About window (admin)"},
	"/api/upload-limits":                {class: classProtected, reason: "upload size limits for the admin UI"},
	"/api/settings/":                    {class: classProtected, reason: "updates one app setting (admin)"},
	"/api/host-name-check":              {class: classProtected, reason: "checks one entry of Other names for HOPS as Save would (admin, nothing stored)"},
	"/api/restart-probe.png":            {class: classPublic, reason: "a 1×1 picture only when HOPS started under another boot id than ?not= (the boot id /api/health already shows): proves a new start answers on a new port; read-only, nothing secret"},
	"/api/also-affected":                {class: classProtected, reason: "who else a restart, restore or factory reset reaches (other sign-ins, edits in progress), admin"},
	"/api/restart":                      {class: classProtected, reason: "restarts HOPS to apply the settings marked Applies after restart (admin)"},
	"/api/logs":                         {class: classProtected, reason: "recent server log lines (admin; may hold internal addresses)"},
	"/api/syslog/test":                  {class: classProtected, reason: "sends one test line to the saved syslog server (admin)"},
	"/api/dead-links":                   {class: classProtected, reason: "dead-link report: tile names, paths and addresses that keep failing (admin)"},
	"/api/dead-links/check-all":         {class: classProtected, reason: "one-off probe of every link tile's address: starts outbound requests and lists tile names, paths and addresses (admin)"},
	"/api/discovery/scan":               {class: classProtected, reason: "the latest discovery scan: read, start, clear (admin)"},
	"/api/discovery/scan/cancel":        {class: classProtected, reason: "cancels the latest discovery scan (admin)"},
	"/api/discovery/scan/file":          {class: classProtected, reason: "starts a check of the addresses in a file as the latest discovery scan (admin)"},
	"/api/discovery/scan/diagnostics":   {class: classProtected, reason: "the latest discovery scan's diagnostics: read (admin)"},
	"/api/discovery/scan/results/":      {class: classProtected, reason: "ticks, ignores, files or edits one result of the latest discovery scan; serves its held page icon (admin)"},
	"/api/discovery/scan/add":           {class: classProtected, reason: "adds results of the latest discovery scan as tiles on a dashboard (admin)"},
	"/api/discovery/detectors":          {class: classProtected, reason: "discovery detectors from the tables: list/add (admin)"},
	"/api/discovery/detectors/":         {class: classProtected, reason: "one discovery detector: edit/on-off/delete/reset/keep mine; reset all (admin)"},
	"/api/discovery/categories":         {class: classProtected, reason: "discovery categories: list/add (admin)"},
	"/api/discovery/categories/":        {class: classProtected, reason: "discovery category rename/icon/delete (admin)"},
	"/api/discovery/suggest-cidr":       {class: classProtected, reason: "reveals the server's network layout (admin)"},
	"/api/lookup":                       {class: classProtected, reason: "fetches an admin-typed address from the server (outbound request; SSRF policy in discovery.LookupURL) (admin)"},
	"/api/frame-check":                  {class: classProtected, reason: "asks an admin-typed address whether it opens Inside HOPS (outbound request through the status checker's guarded probe) (admin)"},
	"/api/icon-categories/":             {class: classProtected, reason: "icon category writes (admin)"},
	"/api/icons/upload":                 {class: classProtected, reason: "uploads an icon (admin)"},
	"/api/icons/replace-picture/":       {class: classProtected, reason: "gives one of your icons a new picture (admin)"},
	"/api/backgrounds/replace-picture/": {class: classProtected, reason: "gives one of your backgrounds a new picture (admin)"},
	"/api/icons/found":                  {class: classProtected, reason: "saves a page's own icon to the icon library (admin)"},
	"/api/pictures/removed":             {class: classProtected, reason: "the list of pictures HOPS removed because it couldn't copy them in (admin)"},
	"/api/pictures/removed/":            {class: classProtected, reason: "delete one list of removed pictures (admin)"},
	"/api/icons/from-address":           {class: classProtected, reason: "fetches a picture from a pasted address and adds it to the icon library (admin)"},
	"/api/icons/usage":                  {class: classProtected, reason: "where each icon is used (admin)"},
	"/api/icons/":                       {class: classProtected, reason: "icon update/delete (admin)"},
	"/api/backgrounds/usage":            {class: classProtected, reason: "where each background picture is used, and upload sizes (admin)"},
	"/api/backgrounds/from-address":     {class: classProtected, reason: "fetches a picture from a pasted address and adds it to Your backgrounds (admin)"},
	"/api/backgrounds/categories":       {class: classProtected, reason: "background categories (admin)"},
	"/api/backgrounds/categories/":      {class: classProtected, reason: "background category writes (admin)"},
	"/api/backgrounds/":                 {class: classProtected, reason: "background update/delete (admin)"},
	"/api/helpers":                      {class: classProtected, reason: "the computers paired with the HOPS helper (admin)"},
	"/api/helpers/":                     {class: classProtected, reason: "rename/remove a computer, its actions, pairing codes (admin)"},
}

// sentinelProbes are concrete sub-paths (sentinels and item routes) that must
// stay protected even though they match a trailing-slash pattern. Shared with
// TestSmokeUnauthenticatedRoutesReject so there is one list, not two.
var sentinelProbes = [][2]string{
	{"GET", "/api/auth/logout"},
	{"GET", "/api/auth/change-password"},
	{"GET", "/api/config/export"},
	{"GET", "/api/backups"},
	{"GET", "/api/backups/cleanup"},
	{"GET", "/api/backups/upload"},
	{"GET", "/api/backups/hops-backup-2026-01-01_00-00-00_manual.db"},
	{"GET", "/api/settings"},
	{"GET", "/api/host-name-check?name=hops.example.lan"},
	{"GET", "/api/about"},
	{"GET", "/api/logs"},
	{"POST", "/api/syslog/test"},
	{"GET", "/api/dead-links"},
	{"GET", "/api/dead-links/check-all?id=x"},
	{"POST", "/api/dead-links/check-all"},
	{"POST", "/api/frame-check"},
	{"GET", "/api/icons/usage"},
	{"GET", "/api/backgrounds/usage"},
	{"GET", "/api/discovery/scan"},
	{"POST", "/api/discovery/scan"},
	{"DELETE", "/api/discovery/scan"},
	{"POST", "/api/discovery/scan/cancel"},
	{"POST", "/api/discovery/scan/file"},
	{"GET", "/api/discovery/scan/diagnostics"},
	{"PATCH", "/api/discovery/scan/results/1"},
	{"GET", "/api/discovery/scan/results/1/page-icon"},
	{"POST", "/api/discovery/scan/add"},
	{"GET", "/api/discovery/detectors"},
	{"POST", "/api/discovery/detectors"},
	{"PUT", "/api/discovery/detectors/yours:1"},
	{"PATCH", "/api/discovery/detectors/yours:1"},
	{"DELETE", "/api/discovery/detectors/core%2Fplex"},
	{"POST", "/api/discovery/detectors/core%2Fplex/keep"},
	{"POST", "/api/discovery/detectors/reset-bundled"},
	{"GET", "/api/discovery/categories"},
	{"DELETE", "/api/discovery/categories/some-category"},
	{"GET", "/api/notices/layered-status-checks-v4/dismiss"},
	{"DELETE", "/api/backups/pending-restore"},
	{"POST", "/api/backups/upload"},
	{"POST", "/api/backups/cleanup"},
	{"DELETE", "/api/backups/hops-backup-2026-01-01_00-00-00_manual.db"},
	{"PATCH", "/api/backups/hops-backup-2026-01-01_00-00-00_manual.db"},
	{"POST", "/api/backups/hops-backup-2026-01-01_00-00-00Z_manual.db.gz"},
	{"PATCH", "/api/backups/hops-backup-2026-01-01_00-00-00Z_manual.db.gz"},
	{"GET", "/api/backups/hops-backup-2026-01-01_00-00-00Z_manual.db.gz"},
	{"POST", "/api/icons/upload"},
	{"PUT", "/api/icons/replace-picture/yours:1"},
	{"PUT", "/api/backgrounds/replace-picture/yours:1"},
	{"POST", "/api/icons/found"},
	{"POST", "/api/icons/from-address"},
	{"POST", "/api/backgrounds/from-address"},
	{"GET", "/api/pictures/removed"},
	{"DELETE", "/api/pictures/removed/1"},
	{"PUT", "/api/icons/some-icon"},
	{"DELETE", "/api/icons/some-icon"},
	{"POST", "/api/icon-categories"},
	{"PUT", "/api/icon-categories/some-cat"},
	{"DELETE", "/api/icon-categories/some-cat"},
	{"POST", "/api/helpers/codes"},
	{"GET", "/api/helpers/some-id/actions"},
	{"PATCH", "/api/helpers/some-id"},
	{"DELETE", "/api/helpers/some-id"},
}

var allMethods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"}

func isStateChanging(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// concretePath turns a mux pattern into a request path that it matches.
func concretePath(pattern string) string {
	if pattern != "/" && strings.HasSuffix(pattern, "/") {
		return pattern + "audit-probe"
	}
	return pattern
}

func TestRouteAudit(t *testing.T) {
	rt, h, _ := setupTestRouterInDir(t, t.TempDir())
	session, csrf := loginTestUserWithCSRF(t, h)

	registered := map[string]bool{}
	for _, p := range rt.routes {
		if registered[p] {
			t.Errorf("route %q is registered twice", p)
		}
		registered[p] = true
	}

	var unclassified, stale []string
	for p := range registered {
		if _, ok := routeClasses[p]; !ok {
			unclassified = append(unclassified, p)
		}
	}
	for p := range routeClasses {
		if !registered[p] {
			stale = append(stale, p)
		}
	}
	sort.Strings(unclassified)
	sort.Strings(stale)
	if len(unclassified) > 0 {
		t.Errorf("registered but NOT classified in routeClasses (decide public / protected / csrf-exempt, with a reason): %v", unclassified)
	}
	if len(stale) > 0 {
		t.Errorf("classified in routeClasses but no longer registered (remove or fix the row): %v", stale)
	}

	serve := func(method, path string, withSession, withCSRF bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(""))
		if withSession {
			c := "hops_session=" + session
			if withCSRF {
				c += "; hops_csrf=" + csrf
				req.Header.Set("X-CSRF-Token", csrf)
			}
			req.Header.Set("Cookie", c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	// checkProtected: 401 anonymously, 403 with session but no CSRF token
	// (state-changing methods only).
	checkProtected := func(t *testing.T, label, method, path string) {
		if w := serve(method, path, false, false); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %s %s without a session returned %d, want 401", label, method, path, w.Code)
		}
		if isStateChanging(method) {
			if w := serve(method, path, true, false); w.Code != http.StatusForbidden {
				t.Errorf("%s: %s %s with a session but NO CSRF token returned %d, want 403", label, method, path, w.Code)
			}
			// A token that doesn't match the cookie (or a header with no
			// cookie) is refused too, not just a missing one.
			req := httptest.NewRequest(method, path, strings.NewReader(""))
			req.Header.Set("Cookie", "hops_session="+session+"; hops_csrf="+csrf)
			req.Header.Set("X-CSRF-Token", csrf+"x")
			if w := httptest.NewRecorder(); func() int { h.ServeHTTP(w, req); return w.Code }() != http.StatusForbidden {
				t.Errorf("%s: %s %s with a MISMATCHED CSRF token returned %d, want 403", label, method, path, w.Code)
			}
			req = httptest.NewRequest(method, path, strings.NewReader(""))
			req.Header.Set("Cookie", "hops_session="+session)
			req.Header.Set("X-CSRF-Token", csrf)
			if w := httptest.NewRecorder(); func() int { h.ServeHTTP(w, req); return w.Code }() != http.StatusForbidden {
				t.Errorf("%s: %s %s with a CSRF header but no CSRF cookie returned %d, want 403", label, method, path, w.Code)
			}
		}
	}

	counts := map[routeClass]int{}
	for p := range registered {
		rule, ok := routeClasses[p]
		if !ok {
			continue
		}
		counts[rule.class]++
		if strings.TrimSpace(rule.reason) == "" {
			t.Errorf("route %q has no reason", p)
		}
		path := concretePath(p)
		// The probe path must resolve to this very pattern, or the route is
		// shadowed and the checks below would test something else.
		if _, got := rt.mux.Handler(httptest.NewRequest("GET", path, nil)); got != p && !strings.HasPrefix(got, "GET ") {
			t.Errorf("route %q is shadowed: %s resolves to %q", p, path, got)
			continue
		}
		switch rule.class {
		case classHelper:
			if !helperRoutes[p] {
				t.Errorf("helper route %q isn't in csrf.go's helperRoutes", p)
			}
			// Neither no credential nor a full browser session (cookie and
			// CSRF token) ever opens a helper route.
			for _, m := range allMethods {
				if w := serve(m, path, false, false); w.Code < 400 {
					t.Errorf("helper %s: anonymous %s returned %d", p, m, w.Code)
				}
				if w := serve(m, path, true, true); w.Code < 400 {
					t.Errorf("helper %s: %s with a browser session returned %d; only the helper's credential may open it", p, m, w.Code)
				}
			}
		case classProtected:
			for _, m := range allMethods {
				checkProtected(t, "protected "+p, m, path)
			}
		case classPublic, classCSRFExempt:
			for _, m := range rule.protectedMethods {
				checkProtected(t, "public "+p+" admin method", m, path)
			}
			if rule.class == classPublic && strings.HasPrefix(p, "/api/") {
				// Public API routes are read-only: an anonymous state-changing
				// request must not succeed (the others only serve static files).
				admin := map[string]bool{}
				for _, m := range rule.protectedMethods {
					admin[m] = true
				}
				for _, m := range allMethods {
					if !isStateChanging(m) || admin[m] {
						continue
					}
					if w := serve(m, path, false, false); w.Code < 400 {
						t.Errorf("public %s: anonymous %s returned %d; a public route must be read-only (or classify it csrf-exempt with a reason)", p, m, w.Code)
					}
				}
			}
		}
	}

	// Concrete sentinel/item paths stay protected and resolve to a protected
	// pattern.
	for _, pr := range sentinelProbes {
		_, pat := rt.mux.Handler(httptest.NewRequest(pr[0], pr[1], nil))
		r, ok := routeClasses[pat]
		splitGuarded := false
		for _, m := range r.protectedMethods {
			splitGuarded = splitGuarded || m == pr[0]
		}
		if !ok || (r.class != classProtected && !splitGuarded) {
			t.Errorf("probe %s %s resolves to %q, which is not a protected route", pr[0], pr[1], pat)
			continue
		}
		if w := serve(pr[0], pr[1], false, false); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s anonymous request returned %d, expected 401", pr[0], pr[1], w.Code)
		}
	}

	t.Log(fmt.Sprintf("routes: %d public, %d protected, %d csrf-exempt, %d helper",
		counts[classPublic], counts[classProtected], counts[classCSRFExempt], counts[classHelper]))
}

// TestRoutesRegisterThroughHandle keeps the audit honest: a route added with
// r.mux.HandleFunc/Handle directly would bypass the registry, and so the audit.
func TestRoutesRegisterThroughHandle(t *testing.T) {
	re := regexp.MustCompile(`\bmux\.(HandleFunc|Handle)\(`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if re.MatchString(line) && !(f == "router.go" && strings.Contains(line, "r.mux.HandleFunc(pattern, h)")) {
				t.Errorf("%s:%d registers a route directly on the mux; use r.handle so the route audit sees it: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// Recognising apps by their icon was removed (3.2): its routes are not
// registered, and the router answers 404 for them, signed in or not, rather
// than anything that reads as a working endpoint.
func TestRemovedIconRecognitionRoutes(t *testing.T) {
	rt, h, _ := setupTestRouterInDir(t, t.TempDir())
	session, csrf := loginTestUserWithCSRF(t, h)
	gone := []string{"/api/discovery/fingerprints", "/api/discovery/fingerprints/", "/api/discovery/site-icon"}
	for _, p := range rt.routes {
		for _, g := range gone {
			if p == g {
				t.Errorf("removed route %q is still registered", p)
			}
		}
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/discovery/fingerprints"},
		{"POST", "/api/discovery/fingerprints"},
		{"GET", "/api/discovery/fingerprints/12345"},
		{"POST", "/api/discovery/fingerprints/import"},
		{"GET", "/api/discovery/fingerprints/export"},
		{"GET", "/api/discovery/fingerprints/12345/site-icon"},
		{"POST", "/api/discovery/site-icon"},
		{"GET", "/api/discovery/detectors/user/mine/site-icons/123"},
		{"GET", "/api/discovery/detectors/core/plex/site-icons/123"},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader("{}"))
		req.Header.Set("Cookie", "hops_session="+session+"; hops_csrf="+csrf)
		req.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d %s, want 404", c.method, c.path, w.Code, w.Body.String())
		}
	}
}

// Addresses removed in 3.2 (Task 179) and in phase 3.7b (b18: Discovery's old scans, Diagnostics and Sites from a
// file routes, now on /api/discovery/scan) answer as any address HOPS doesn't have: they are not registered, and
// no detector is read on its own (404); on addresses that still answer something else, the removed method is
// refused as every other wrong method is (405). No stub says "gone".
func TestRemovedOldAddresses(t *testing.T) {
	rt, h, _ := setupTestRouterInDir(t, t.TempDir())
	session, csrf := loginTestUserWithCSRF(t, h)
	for _, p := range rt.routes {
		switch strings.TrimSuffix(p, "/") {
		case "/api/discovery/file-sites/check", "/api/discovery/file-sites", "/api/discovery/scans", "/api/discovery/diagnostics":
			t.Errorf("removed route %q is still registered", p)
		}
	}
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"POST", "/api/discovery/file-sites/check", http.StatusNotFound},
		{"POST", "/api/discovery/file-sites", http.StatusNotFound},
		{"GET", "/api/discovery/scans", http.StatusNotFound},
		{"POST", "/api/discovery/scans", http.StatusNotFound},
		{"GET", "/api/discovery/scans/s1", http.StatusNotFound},
		{"POST", "/api/discovery/scans/s1/promote", http.StatusNotFound},
		{"PATCH", "/api/discovery/scans/s1/results/r1", http.StatusNotFound},
		{"GET", "/api/discovery/diagnostics", http.StatusNotFound},
		{"GET", "/api/discovery/detectors/core/plex", http.StatusNotFound},
		{"PUT", "/api/dashboards/d1/settings", http.StatusMethodNotAllowed},
		{"POST", "/api/icons", http.StatusMethodNotAllowed},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(`{"overrides":{},"revision":1,"id":"x","name":"X","icon":"mdi:home","categoryId":"mine"}`))
		req.Header.Set("Cookie", "hops_session="+session+"; hops_csrf="+csrf)
		req.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != c.want || !strings.Contains(w.Body.String(), `"error"`) {
			t.Errorf("%s %s: %d %s, want %d", c.method, c.path, w.Code, w.Body.String(), c.want)
		}
	}
}

// Through the router: an /api/ address no route claims is a JSON 404, and a
// deep link to a page (not under /api/) still gets the web page with a 200.
func TestUnclaimedAPIIs404AndDeepLinksGetThePage(t *testing.T) {
	// The router serves the embedded UI build, which a clean checkout (and CI) does
	// not have: give it a stub page, so this test never depends on `npm run build`.
	realSPA := spaFS
	spaFS = packedfs.New(fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><body>stub</body></html>")}})
	t.Cleanup(func() { spaFS = realSPA })
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	for _, p := range []string{"/api/nope", "/api/discovery/nope/deeper"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != http.StatusNotFound || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Errorf("GET %s: %d %q, want a JSON 404", p, w.Code, w.Header().Get("Content-Type"))
		}
		if !strings.Contains(w.Body.String(), `"error"`) {
			t.Errorf("GET %s: body %q", p, w.Body.String())
		}
	}
	for _, p := range []string{"/settings/discovery", "/settings/discovery/detectors"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != http.StatusOK || !strings.Contains(strings.ToLower(w.Body.String()), "<!doctype html>") {
			t.Errorf("GET %s: %d, want the web page (200)", p, w.Code)
		}
	}
}

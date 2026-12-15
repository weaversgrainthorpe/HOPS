package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	_ "image/gif"
	_ "image/jpeg"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/converters"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
	_ "golang.org/x/image/webp"
)

const bearerPrefix = "Bearer "

// extractSessionID extracts the session ID from the request.
// Checks the HttpOnly cookie first, then falls back to the Authorization header.
func extractSessionID(req *http.Request) string {
	if cookie, err := req.Cookie("hops_session"); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	sessionID := req.Header.Get("Authorization")
	if strings.HasPrefix(sessionID, bearerPrefix) {
		return sessionID[len(bearerPrefix):]
	}
	return sessionID
}

// handleGetVersion returns version information
func (r *Router) handleGetVersion(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// The top-bar dot polls this: it also says whether HOPS can read its database, so the dot is never
	// green "online" while every action fails (Task 162, M2). No error text: this route is public.
	writeJSON(w, map[string]interface{}{
		"version":  version.String(),
		"major":    version.Major,
		"minor":    version.Minor,
		"patch":    version.Patch,
		"database": r.databaseState(req.Context()),
	})
}

// databaseReadTimeout bounds databaseState's read (a variable so tests can shorten it).
var databaseReadTimeout = 3 * time.Second

// databaseState says whether HOPS can read its database (hops.db, the store's tables) now: a real read (the
// schema's first page), not only a ping, which an open SQLite handle passes
// even when the file can't be read. {"connected": true} when it could;
// {"connected": false} when the read failed; {"connected": false, "busy":
// true} when it ran out of time, which mostly means the one database
// connection is busy (a backup's VACUUM INTO, a save), not that the database
// is unreadable: the page counts those separately (Task 162 fix round, M2).
func (r *Router) databaseState(parent context.Context) map[string]interface{} {
	if r.storeDB == nil {
		slog.Warn("HOPS has no database open", "component", "api")
		return map[string]interface{}{"connected": false}
	}
	ctx, cancel := context.WithTimeout(parent, databaseReadTimeout)
	defer cancel()
	var n int
	err := r.storeDB.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&n)
	switch {
	case err == nil:
		return map[string]interface{}{"connected": true}
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		slog.Info("HOPS's database didn't answer in time (busy)", "component", "api", "waited", databaseReadTimeout)
		return map[string]interface{}{"connected": false, "busy": true}
	default:
		slog.Warn("HOPS couldn't read its database", "component", "api", "error", err)
		return map[string]interface{}{"connected": false}
	}
}

// handleGetAbout serves GET /api/about (admin-only): what the About window
// shows beyond the version, which is the data folder. It is never public:
// a folder path says something about the server.
func (r *Router) handleGetAbout(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dir := r.config.DataDir
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	writeJSON(w, map[string]interface{}{"dataDir": dir})
}

// handleGetHealth returns application health status
func (r *Router) handleGetHealth(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	db := r.databaseState(req.Context())
	// "ok" only when the read worked; a read that ran out of time is "busy"
	// (it says nothing either way, so never "ok"); a real error is "degraded".
	// One read per answer: a monitor polling this sees each state as it is
	// (Task 162 follow-up).
	status := "degraded"
	switch {
	case db["connected"] == true:
		status = "ok"
	case db["busy"] == true:
		status = "busy"
	}

	writeJSON(w, map[string]interface{}{
		"status":   status,
		"version":  version.String(),
		"uptime":   time.Since(r.startTime).Seconds(),
		"bootId":   r.bootID,
		"database": db,
	})
}

// handleConfig serves GET /api/config (public). There is no whole-config
// write: dashboards are written one at a time (PUT/POST/DELETE
// /api/dashboards...), and import and restore have their own endpoints.
func (r *Router) handleConfig(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.handleGetConfig(w, req)
}

// handleGetConfig returns the stored v3 document as {schemaVersion,
// dashboards, notices?}. It is public (dashboards are public,
// SECURITY.md, except Admin only ones, which only a signed-in admin is sent:
// admin_only.go), so it carries the dashboards' own content and nothing else
// from the stored document. Every dashboard's revision must be readable: a
// client saves against it, so an unreadable one is a visible 500, never a
// silent 0.
func (r *Router) handleGetConfig(w http.ResponseWriter, req *http.Request) {
	if r.storeDB != nil {
		r.handleGetConfigFromTables(w, req)
		return
	}
	stored, view, signedIn, ok := r.loadPublicView(w, req)
	if !ok {
		return
	}
	r.attachNotices(w, stored, view, signedIn)
	if q, has := req.URL.Query()["dashboard"]; has {
		shapeIndexPlusOne(view, q[0])
	}
	writeJSON(w, view)
}

// loadPublicView is the one pipeline behind every public config read
// (GET /api/config, its ?dashboard= form, and GET /api/config/dashboard/{id}):
// the migration guard, the stored document, a readable revision on every
// dashboard, and publicDoc's public shape (the signed-out view unless the
// caller is fully signed in). Every answer varies by session (Vary: Cookie);
// an admin's is private. On failure it has already written the error
// (without internal text for a signed-out caller) and returns ok=false. A
// sign-in that couldn't be checked is that failure (503), never the
// signed-out view (Task 162, H2).
func (r *Router) loadPublicView(w http.ResponseWriter, req *http.Request) (stored configdoc.Obj, view map[string]interface{}, signedIn bool, ok bool) {
	w.Header().Add("Vary", "Cookie")
	signedIn, err := r.adminState(req)
	if err != nil {
		writeSessionStoreError(w, err)
		return nil, nil, false, false
	}
	if signedIn {
		w.Header().Set("Cache-Control", "private")
	}
	if !r.migrationGuard(w, req) {
		return nil, nil, false, false
	}
	stored, err = configdoc.Load(r.db)
	if err != nil {
		writeAPIError(w, publicLoadErr(err, signedIn))
		return nil, nil, false, false
	}
	// A viewer's read checks only the dashboards it is sent (visibleDoc), and its failure names none:
	// an Admin only dashboard's id never reaches it, not even in an error (Task 93).
	for id, d := range storedDashboards(visibleDoc(stored, signedIn)) {
		if _, rerr := storedRevision(id, d); rerr != nil {
			if !signedIn {
				rerr = publicLoadErr(errors.New(rerr.Error()), false)
			}
			writeAPIError(w, rerr)
			return nil, nil, false, false
		}
	}
	return stored, r.publicDoc(stored, signedIn), signedIn, true
}

// adminNoticeParts are what an admin's config read carries beside the dashboards: the port a saved change waits
// to move to, and the one-time notices. (No notice says that HOPS 2's mixed-up ids were told apart at the upgrade:
// nothing a person keeps or shares holds them, so nothing of the admin's changed; the log keeps the line. Review 3.6c
// list r4, R4-1.)
type adminNoticeParts struct {
	RestartPortWaiting *int     `json:"restartPortWaiting,omitempty"`
	Notices            []notice `json:"notices,omitempty"`
}

// attachNotices adds the notices to a config view (the old document's read), as noticeParts.
func (r *Router) attachNotices(w http.ResponseWriter, stored configdoc.Obj, view map[string]interface{}, signedIn bool) {
	p := r.noticeParts(w, stored, signedIn)
	if p.RestartPortWaiting != nil {
		view["restartPortWaiting"] = *p.RestartPortWaiting
	}
	if p.Notices != nil {
		view["notices"] = p.Notices
	}
}

// noticeParts is what a config read carries beside the dashboards, for a signed-in admin only (a signed-out
// caller, or a session that still owes a password change, gets none); it marks the response no-store when it
// carries admin-only notices.
func (r *Router) noticeParts(w http.ResponseWriter, stored configdoc.Obj, signedIn bool) adminNoticeParts {
	var out adminNoticeParts
	if !signedIn {
		return out
	}
	// The port a saved change waits to move to (0: none), read when the app's page loads: the only new
	// port that page's picture rule lets Restart HOPS check (csp.go img-src; restartHops.ts).
	port := r.restartPortWaiting()
	out.RestartPortWaiting = &port
	// One-time notices (notices.go), only when any;
	// backup problems first, and only for a signed-in admin (backup_notices.go).
	adminNotices := r.backupNotices(signedIn)
	if n, ok := r.trustedListNotice(); ok {
		adminNotices = append(adminNotices, n)
	}
	if n, ok := r.timeZoneNotice(); ok {
		adminNotices = append(adminNotices, n)
	}
	if n, ok := r.settingsUnusableNotice(); ok {
		adminNotices = append(adminNotices, n)
	}
	adminNotices = append(adminNotices, r.statusNotices(time.Now())...)
	if n, ok := r.syslogNotice(time.Now()); ok {
		adminNotices = append(adminNotices, n)
	}
	if len(adminNotices) > 0 {
		// Admin-only content: never stored by the service worker (which
		// skips no-store responses). loadPublicView set Vary: Cookie.
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Add("Vary", "Authorization")
	}
	if ns := append(adminNotices, r.currentNotices(stored)...); len(ns) > 0 {
		out.Notices = ns
	}
	return out
}

// handleConfigDashboard serves GET /api/config/dashboard/{id} (public): one
// dashboard in full, from the same pipeline and with the same visibility as
// GET /api/config. {id} is a dashboard id, never a path: the client asks by id,
// and a path can equal another dashboard's id. Unknown or empty: a JSON 404.
func (r *Router) handleConfigDashboard(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.storeDB != nil {
		r.handleConfigDashboardFromTables(w, req)
		return
	}
	_, view, _, ok := r.loadPublicView(w, req)
	if !ok {
		return
	}
	d := findDashboardByID(view, strings.TrimPrefix(req.URL.Path, "/api/config/dashboard/"))
	if d == nil {
		writeJSONError(w, "Dashboard not found", http.StatusNotFound)
		return
	}
	resp := map[string]interface{}{"dashboard": d, "revision": d["revision"], "configRevision": configRevision(view)}
	if v, ok := view["signedOutView"]; ok {
		resp["signedOutView"] = v
	}
	writeJSON(w, resp)
}

// handleLogin signs in HOPS's one admin with its password (the only thing the sign-in asks for), with rate limiting
func (r *Router) handleLogin(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// The sign-in limit counts failed sign-ins per client: the place taken
	// here is given back when the sign-in succeeds (Refund below).
	clientIP := r.clientIP(req)
	if !r.rateLimiter.Allow(clientIP) {
		writeJSONError(w, "Too many sign-in attempts. Wait a minute, then try again.", http.StatusTooManyRequests)
		return
	}

	var credentials struct {
		Password string `json:"password"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, loginBodyCap)).Decode(&credentials); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeJSONError(w, "The sign-in details are too long.", http.StatusRequestEntityTooLarge)
			return
		}
		writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	lifetimeHours := r.settings.Int(settings.KeyAuthSessionLifetimeHours)
	// The session the client presented (if any) is ended by the login, so a
	// pre-login session id never survives it (no session fixation).
	result, err := r.authService.LoginReplacing(credentials.Password, lifetimeHours, extractSessionID(req))
	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeJSONError(w, auth.WrongPasswordText, http.StatusUnauthorized)
		return
	}
	if err != nil {
		slog.Error("login failed", "component", "auth", "error", err)
		writeJSONError(w, "Sign-in failed: HOPS couldn't record your sign-in. Try again; "+plainerr.IfItKeepsHappeningWithLogFile+".", http.StatusInternalServerError)
		return
	}

	// Signed in: only failed sign-ins count toward the limit.
	r.rateLimiter.Refund(clientIP)

	if !r.setSessionCookies(w, req, result.SessionID, lifetimeHours) {
		return
	}

	// The session id travels only in the HttpOnly cookie: it is never put in
	// a response body, where script could read it.
	writeJSON(w, map[string]interface{}{
		"mustChangePassword": result.MustChangePassword,
	})
}

// setSessionCookies sets the HttpOnly session cookie and a fresh CSRF cookie
// paired with it (login and password-change rotation). On failure it has
// written the error response and returns false.
func (r *Router) setSessionCookies(w http.ResponseWriter, req *http.Request, sessionID string, lifetimeHours int) bool {
	secure := r.isSecureRequest(req)
	maxAge := lifetimeHours * 3600
	csrfToken, err := r.csrfTokenFor(sessionID)
	if err != nil {
		slog.Error("issue CSRF token", "component", "auth", "error", err)
		writeJSONError(w, plainFailureNext("HOPS couldn't finish setting up this page, so changes would be refused", err, plainerr.ReloadAgain), http.StatusInternalServerError)
		return false
	}
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- reviewed: session cookie HttpOnly+SameSite, Secure follows request scheme behind proxy; CSRF cookie is JS-readable by design (double-submit)
		Name:     "hops_session",
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
	setCSRFCookie(w, csrfToken, secure, maxAge)
	return true
}

// clientIP extracts the client IP address used for rate limiting.
//
// X-Forwarded-For / X-Real-IP are honoured ONLY when the direct connection
// comes from a configured trusted proxy (config.TrustedProxies). Otherwise
// the direct connection address is used — a client that is not behind a
// trusted proxy cannot spoof those headers to get a fresh rate-limit bucket
// per request and brute-force the login.
func (r *Router) clientIP(req *http.Request) string {
	return ClientIPBehind(req, r.trustedProxies)
}

// ClientIPBehind is the client address the sign-in's limit counts by, behind the trusted proxies (clientIP): the
// one rule, shared with the safe-mode page's sign-in.
func ClientIPBehind(req *http.Request, trusted []*net.IPNet) string {
	isTrusted := func(ip string) bool { return ipIn(ip, trusted) }
	remoteIP := remoteAddrIP(req.RemoteAddr)

	if isTrusted(remoteIP) {
		// Walk X-Forwarded-For from the right: each trusted proxy appends the
		// address it received from, so the rightmost entry that is NOT a
		// trusted proxy is the real client. The leftmost entries are whatever
		// the client itself sent and must not pick the rate-limit bucket.
		if xff := req.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				ip := strings.TrimSpace(parts[i])
				if net.ParseIP(ip) == nil {
					break // malformed: fall back to X-Real-IP / the proxy
				}
				if !isTrusted(ip) {
					return ip
				}
			}
		}
		if xri := strings.TrimSpace(req.Header.Get("X-Real-IP")); net.ParseIP(xri) != nil {
			return xri
		}
	}

	return remoteIP
}

// remoteAddrIP strips the port from a "host:port" RemoteAddr.
func remoteAddrIP(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}

// isTrustedProxy reports whether ip falls within any configured
// trusted-proxy CIDR range.
func (r *Router) isTrustedProxy(ip string) bool {
	return ipIn(ip, r.trustedProxies)
}

// ipIn: ip is in one of networks.
func ipIn(ip string, networks []*net.IPNet) bool {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false
	}
	for _, network := range networks {
		if network.Contains(parsed) {
			return true
		}
	}
	return false
}

// sessionCookieMaxAge returns the cookie MaxAge (in seconds) derived from the
// auth.session_lifetime_hours admin setting. New sessions and CSRF cookies
// use this value; existing cookies keep their original expiry until they're
// re-issued (on next login or via /api/auth/check).
func (r *Router) sessionCookieMaxAge() int {
	return r.settings.Int(settings.KeyAuthSessionLifetimeHours) * 3600
}

// isSecureRequest reports whether the request reached HOPS over HTTPS —
// either directly (req.TLS) or via a trusted reverse proxy that set
// X-Forwarded-Proto: https. Used to decide whether to mark cookies Secure;
// doing so unconditionally would break plain-HTTP LAN deployments by making
// the browser withhold the cookie.
func (r *Router) isSecureRequest(req *http.Request) bool {
	if req.TLS != nil {
		return true
	}
	if r.isTrustedProxy(remoteAddrIP(req.RemoteAddr)) {
		if strings.EqualFold(req.Header.Get("X-Forwarded-Proto"), "https") {
			return true
		}
	}
	return false
}

// handleLogout logs out a user
func (r *Router) handleLogout(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	sessionID := extractSessionID(req)
	logoutErr := r.authService.Logout(sessionID)
	// A signed-out editor holds no edit lease (edit_lease.go).
	r.leases.dropSession(sessionID)

	secure := r.isSecureRequest(req)
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- reviewed: session cookie HttpOnly+SameSite, Secure follows request scheme behind proxy; CSRF cookie is JS-readable by design (double-submit)
		Name:     "hops_session",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1, // Delete cookie
	})
	clearCSRFCookie(w, secure)

	// The cookies are cleared either way, but if the server-side session could
	// not be ended it is still valid until it expires: say so, never "logged out".
	if logoutErr != nil {
		slog.Error("logout: could not end the session", "component", "auth", "error", logoutErr)
		writeJSONError(w, "Signed out in this browser, but HOPS didn't confirm it, so your sign-in may still work elsewhere until it runs out. To be sure, change the password (Settings › Password).", http.StatusInternalServerError)
		return
	}
	writeJSONSuccess(w)
}

// handleAuthCheck returns whether the current session is valid.
// If the session is valid but no CSRF cookie exists (e.g. after a server
// restart or upgrade), a fresh one is issued so the SPA can make mutations.
func (r *Router) handleAuthCheck(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	sessionID := extractSessionID(req)
	authenticated := false
	mustChangePassword := false
	if sessionID != "" {
		userID, err := r.authService.ValidateSession(sessionID)
		if errors.Is(err, auth.ErrSessionStore) {
			// Couldn't check: neither signed in nor signed out (Task 162, H2).
			writeSessionStoreError(w, err)
			return
		}
		if err == nil {
			authenticated = true
			mustChange, err := r.authService.MustChangePassword(userID)
			switch {
			case errors.Is(err, auth.ErrSessionStore):
				// Never "no password change owed" on a failed read: every
				// protected route would then refuse with no reason.
				writeSessionStoreError(w, err)
				return
			case err != nil:
				// The session's user is gone: signed out, as authMiddleware
				// and adminState treat it.
				authenticated = false
			default:
				mustChangePassword = mustChange
			}

		}
		if authenticated {
			// Ensure the authenticated client holds this session's CSRF
			// token. If the cookie is missing or is not the token bound to
			// this session (the browser cleared it, it pre-dates session
			// binding, or another site planted one), issue the right one.
			token, terr := r.csrfTokenFor(sessionID)
			if terr != nil {
				slog.Error("auth check: could not issue CSRF token", "component", "auth", "error", terr)
				writeJSONError(w, plainFailureNext("Signed in, but HOPS couldn't finish setting up this page, so changes would be refused", terr, plainerr.ReloadAgain), http.StatusInternalServerError)
				return
			}
			if cookie, err := req.Cookie(csrfCookieName); err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(token)) != 1 {
				setCSRFCookie(w, token, r.isSecureRequest(req), r.sessionCookieMaxAge())
			}
		}
	}

	out := map[string]any{
		"authenticated":      authenticated,
		"mustChangePassword": mustChangePassword,
	}
	writeJSON(w, out)
}

// handleChangePassword changes a user's password
func (r *Router) handleChangePassword(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var data struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, loginBodyCap)).Decode(&data); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeJSONError(w, "The password details are too long.", http.StatusRequestEntityTooLarge)
			return
		}
		writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	// Get userID from session (simplified - would normally come from context)
	sessionID := extractSessionID(req)
	userID, err := r.authService.ValidateSession(sessionID)
	if errors.Is(err, auth.ErrSessionStore) {
		writeSessionStoreError(w, err)
		return
	}
	if err != nil {
		writeJSONError(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	// Every session of the user ends, the caller's included; the caller gets
	// a fresh (rotated) session, so a session stolen before the change stops
	// working and the old id is dead too.
	lifetimeHours := r.settings.Int(settings.KeyAuthSessionLifetimeHours)
	newSessionID, err := r.authService.ChangePassword(userID, data.OldPassword, data.NewPassword, lifetimeHours)
	switch {
	case errors.Is(err, auth.ErrInvalidCurrentPassword), errors.Is(err, auth.ErrPasswordTooShort),
		errors.Is(err, auth.ErrPasswordTooLong), errors.Is(err, auth.ErrPasswordUnchanged):
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	case err != nil:
		slog.Error("password change failed", "component", "auth", "error", err)
		writeJSONError(w, plainFailureNext("The password wasn't changed", err, plainerr.TryAgain), http.StatusInternalServerError)
		return
	}

	// The change ended every other sign-in: their edit leases end too, and the
	// caller's own move to its new session (edit_lease.go).
	r.leases.rekeySession(sessionID, newSessionID)
	if !r.setSessionCookies(w, req, newSessionID, lifetimeHours) {
		return
	}
	writeJSONSuccess(w)
}

// bundledAsset reports whether urlPath names a picture packaged inside HOPS
// (a dashboard icon or a background preset), and whether this build has it.
// Such a picture is never exported as an asset or restored from one: every
// HOPS serves it from its own binary.
func bundledAsset(urlPath string) (bundled, present bool) {
	filename := path.Base(urlPath)
	switch {
	case strings.HasPrefix(urlPath, "/api/icons/dashboard/"):
		_, err := fs.Stat(assets.DashboardIcons, "dashboard-icons/"+filename)
		return true, err == nil && "/api/icons/dashboard/"+filename == urlPath
	case strings.HasPrefix(urlPath, "/presets/"):
		_, ok := assets.PresetFile(filename)
		return true, ok && "/presets/"+filename == urlPath
	}
	return false, false
}

// userAssetKindName splits an imported asset path into its kind ("icons" or
// "backgrounds") and file name. Bundled assets (dashboard icons, presets) and
// anything with more path after the kind ("/icons/a/b.png",
// "/backgrounds/../x") return ok=false; the name itself is checked by the caller.
func userAssetKindName(urlPath string) (kind, name string, ok bool) {
	for _, k := range []string{"icons", "backgrounds"} {
		if rest, found := strings.CutPrefix(urlPath, "/"+k+"/"); found {
			return k, rest, true
		}
	}
	return "", "", false
}

// MissingAssetsHeader carries an export's missing pictures to the page that
// asked for the download: a URL-escaped JSON array of exportMissing.
const MissingAssetsHeader = "X-HOPS-Missing-Assets"

// ImportWarningHeader carries, URL-escaped, why an export couldn't be
// imported back as it is (too big for the import limits). The download can't
// say so itself, so the page reads the header.
const ImportWarningHeader = "X-HOPS-Import-Warning"

// moveWithBackups is the way to move a setup of any size between HOPS installs.
const moveWithBackups = "To move a setup this big to another HOPS, use Settings › Backups: download a backup here and upload it there."

// tooBigNext is what to do about a file refused as more than HOPS can import, of any kind (a Homer, Dashy or Heimdall
// file as well as a HOPS export), wherever it is caught: one ending for one refusal (review 3.6c list r16, R16-1;
// tenet 12, R29 4 + 7).
const tooBigNext = "To bring in a file this big, split it into smaller files and import each one; to move a whole HOPS setup to another HOPS, use Settings › Backups: download a backup here and upload it there."

// tooBigNextFor is what to do about the limit err (wrapping converters.ErrImportTooLarge) is over: the one place that
// chooses the ending (review 3.6c list r17, R17-1; R29 4 + 7). A file too big in size takes tooBigNext; splitting is no
// help for a file nested too deep, a Heimdall app in too many tags or Heimdall's own database, so each says its own.
func tooBigNextFor(err error) string {
	switch converters.TooBigKindOf(err) {
	case converters.TooBigDepth:
		return "A dashboard file is never nested this deep, so this one may be damaged or not a dashboard file: check that you chose the right file, or export it again and import the new file."
	case converters.TooBigAppTags:
		return "To bring it in, take that app out of the tags it doesn't need in Heimdall, then import Heimdall's file again."
	case converters.TooBigHeimdallRows:
		return "To bring it in, delete the apps and tags you no longer use in Heimdall, then copy app.sqlite again and import the copy."
	case converters.TooBigHeimdallTagLinks:
		return "To bring it in, take apps out of the tags they don't need in Heimdall, then copy app.sqlite again and import the copy."
	}
	return tooBigNext
}

// tooBigRefusal is the import's refusal of a file over the import's limits (err wraps converters.ErrImportTooLarge),
// wherever it is caught, Heimdall's database included.
func tooBigRefusal(err error) string {
	return "Not imported: " + err.Error() + ". Nothing was imported. " + tooBigNextFor(err)
}

// setImportWarning sets ImportWarningHeader when data is over the import
// limits. The limits stay as they are: importing 101 dashboards of 1,000
// tiles took 358 MB of memory on a 512 MB Pi-class machine.
func (r *Router) setImportWarning(w http.ResponseWriter, data []byte) {
	var why string
	if limit := r.settings.Int(uploadImport.key); limit > 0 && len(data) > limit {
		why = fmt.Sprintf("This export is %s, bigger than the largest file HOPS imports (%s, set in Settings › Global settings › Uploads).",
			formatMB(int64(len(data))), formatMB(int64(limit)))
	} else if len(data) > 2*converters.MaxImportNodes { // a smaller file can't hold that many entries
		if err := converters.CheckImportLimits(data); err != nil {
			why = "This export can't be imported back into HOPS as it is: " + strings.TrimPrefix(err.Error(), converters.ErrImportTooLarge.Error()+": ") + "."
		}
	}
	if why != "" {
		w.Header().Set(ImportWarningHeader, url.PathEscape(why+" "+moveWithBackups))
	}
}

// handleExportConfig is GET /api/config/export: one dashboard (dashboardId=<id>) or every dashboard
// (scope=dashboards) as the export file, JSON only, made from the tables (exportFromTables). A running HOPS always
// has the tables open; a router without them (only a test builds one) answers a plain 500, never a panic.
func (r *Router) handleExportConfig(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !r.migrationGuard(w, req) {
		return
	}
	if f := req.URL.Query().Get("format"); f != "" && f != "json" {
		writeDevRefusal(w, "HOPS exports JSON only: leave out format, or use format=json", http.StatusBadRequest)
		return
	}
	if r.storeDB == nil {
		slog.Error("export: asked of a router without its tables", "component", "export")
		writeJSONError(w, scanNoTablesWords("Couldn't export the dashboards"), http.StatusInternalServerError)
		return
	}
	r.exportFromTables(w, req)
}

// exportNoDashboardsText refuses Export all when there are no dashboards: a file with nothing in it would pass for
// a good export (R2: success with zero is suspect).
const exportNoDashboardsText = "Couldn't export: there are no dashboards yet, so there is nothing to export. " +
	"To make one, click New dashboard on Settings › Dashboards."

// exportMissing is one picture of yours an export from the tables uses but couldn't carry, as MissingAssetsHeader
// sends it: its list ("icons" or "backgrounds"), its name, and why (plain words).
type exportMissing struct {
	List   string `json:"list"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// exportFromTables answers the export from the tables (store.ExportFile, design §4.4).
func (r *Router) exportFromTables(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	dashboardID, scope := q.Get("dashboardId"), q.Get("scope")
	all := scope == "dashboards" && dashboardID == ""
	if !all && (scope != "" || dashboardID == "") {
		writeDevRefusal(w, "Export one dashboard (dashboardId=<id>) or every dashboard (scope=dashboards)", http.StatusBadRequest)
		return
	}
	exported, err := store.ExportFile(req.Context(), r.storeDB, r.pictureStore(), store.ExportScope{DashboardID: dashboardID}, time.Now())
	if err != nil {
		var failure *store.Failure
		switch {
		case errors.Is(err, store.ErrNoDashboard) && errors.As(err, &failure):
			writeJSONError(w, sentence(failure.Plain()), http.StatusNotFound)
		case errors.As(err, &failure):
			slog.Error("export: the file couldn't be made", "component", "export", "detail", failure.Detail())
			writeJSONError(w, sentence(failure.Plain()), http.StatusInternalServerError)
		default:
			writeJSONError(w, plainFailure("Couldn't export the dashboards", err), http.StatusInternalServerError)
		}
		return
	}
	if len(exported.File.Dashboards) == 0 {
		writeJSONError(w, exportNoDashboardsText, http.StatusConflict)
		return
	}
	what, fallback := "all dashboards", "" // the file's name: the one namer, hopstime.DownloadName (owner 2026-12-05)
	if !all {
		what, fallback = exported.File.Dashboards[0].Name, "dashboard"
	}
	if len(exported.Missing) > 0 {
		// The download itself can't show a warning: the page reads this header.
		list := make([]exportMissing, len(exported.Missing))
		for i, m := range exported.Missing {
			slog.Warn("export: a picture of yours couldn't be put in the file", "component", "export", "list", m.List,
				"name", m.Name, "picture", m.Picture, "reason", m.Reason)
			list[i] = exportMissing{List: m.List, Name: m.Name, Reason: m.Reason}
		}
		if b, err := json.Marshal(list); err == nil {
			w.Header().Set(MissingAssetsHeader, url.PathEscape(string(b)))
		}
	}
	data, err := json.MarshalIndent(exported.File, "", "  ")
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "HOPS couldn't write the export file", plainerr.TryAgain, err)
		return
	}
	r.writeExport(w, data, what, fallback)
}

// writeExport sends data as the export file's download, saying first when HOPS couldn't import it back as it is.
func (r *Router) writeExport(w http.ResponseWriter, data []byte, what, fallback string) {
	w.Header().Set("Content-Type", "application/json")
	r.setImportWarning(w, data)
	w.Header().Set("Content-Disposition", `attachment; filename="`+hopstime.DownloadName(what, "json", time.Now(), false, fallback)+`"`)
	allowLongTransfer(w, int64(len(data)))
	w.Write(data) // #nosec G104 -- response write: a client that hung up cannot be told, nothing to recover
}

// handleResetConfig is POST /api/config/reset, the factory reset on the tables (handleResetTables). A router
// without the tables (only a test builds one) answers a plain 500, never a panic.
func (r *Router) handleResetConfig(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// A start-up that failed or was refused (HOPS didn't change the data) never offers a reset as its way out, so a
	// reset is refused too, as export and import are: it would delete every dashboard HOPS refused to change.
	if !r.migrationGuard(w, req) {
		return
	}
	if r.storeDB == nil {
		slog.Error("factory reset: asked of a router without its tables", "component", "api")
		writeJSONError(w, scanNoTablesWords("Couldn't do the factory reset"), http.StatusInternalServerError)
		return
	}
	r.handleResetTables(w, req) // the tables hold the dashboards (reset_tables.go)
}

// verifyProblems flattens a *VerifyError into one line.
func verifyProblems(err error) string {
	var ve *configdoc.VerifyError
	if errors.As(err, &ve) {
		return strings.Join(ve.Problems, "; ")
	}
	return err.Error()
}

// dashboardLabel is a dashboard's name as the admin sees it, for a message.
func dashboardLabel(d configdoc.Obj) string {
	n, _ := d["name"].(string)
	// Never its inner id: the reader never had it (Ruling R29).
	return untitled(n)
}

// untitled is name, or "Untitled" when it is blank: the one word for a thing with no name in what a reader sees, the
// upgrade list's (store's nameOr, quotedName), never its inner id or "(no name)" (review 3.6c list r13, R13-4).
func untitled(name string) string {
	return configdoc.Untitled(name)
}

// handleImportConfig is POST /api/config/import (and its preview): a HOPS export, a HOPS 2 file, or a Homer, Dashy or
// Heimdall file, imported into the tables in one transaction (importOnTables, import_tables.go). A router without the
// tables (only a test builds one) answers a plain 500, never a panic, after the checks every import gets first (HOPS
// starting, the upload limit, a backup or archive named as such).
func (r *Router) handleImportConfig(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !r.migrationGuard(w, req) {
		return
	}

	// Cap the upload at the upload.max_bytes_import admin setting; an
	// oversize file is refused naming the limit and its size.
	file, fileHeader, ok := r.readLimitedUpload(w, req, uploadImport)
	if !ok {
		return
	}
	defer file.Close()
	// The file's name, for the list of pictures an import removed (Task 195): its last part, bounded.
	importFileName := ""
	if fileHeader != nil {
		importFileName = trunc(strings.TrimSpace(filepath.Base(strings.ReplaceAll(fileHeader.Filename, `\`, "/"))), 120)
		if importFileName == "." || importFileName == "/" {
			importFileName = ""
		}
	}

	// Check if auto-match icons is requested
	autoMatchIcons := req.FormValue("autoMatchIcons") == "true"

	// Read entire file into memory
	fileData, err := io.ReadAll(file)
	if err != nil {
		writeJSONError(w, "HOPS couldn't read the uploaded file. Try again.", http.StatusInternalServerError)
		return
	}

	// A backup or other archive is named as such, never "unknown format".
	if why := notADashboardFile(fileData); why != "" {
		writeJSONError(w, "Not imported: "+why, http.StatusBadRequest)
		return
	}
	if r.storeDB == nil {
		slog.Error("import: asked of a router without its tables", "component", "import")
		writeJSONError(w, scanNoTablesWords("Couldn't import the file"), http.StatusInternalServerError)
		return
	}
	r.importOnTables(w, req, fileData, importFileName, autoMatchIcons) // the tables hold the dashboards (import_tables.go)
}

// picturesAddedWords is the import result's one sentence for the pictures it added from the file, and where each kind
// is now (the UI's place words, iconManage UPLOADS_PLACE and BACKGROUND_UPLOADS_PLACE; review 3.6c list r10, R10-6),
// with its own subject (r11, R11-8). "" for none. Kept here, beside the commit callback that says it: the wording guard (W1) reads this file.
func picturesAddedWords(icons, backgrounds int) string {
	if icons+backgrounds == 0 {
		return ""
	}
	var parts []string
	if icons > 0 {
		parts = append(parts, counted.Words(icons, "icon", "icons")+", to Uploads in Settings › Icons")
	}
	if backgrounds > 0 {
		parts = append(parts, counted.Words(backgrounds, "background", "backgrounds")+", to Uploads in Settings › Backgrounds")
	}
	return "The import also added " + counted.Words(icons+backgrounds, "picture", "pictures") + " from the file: " + strings.Join(parts, ", and ")
}

// writeJSONSuccess writes a standard {"success": true} response for mutations
func writeJSONSuccess(w http.ResponseWriter) {
	writeJSON(w, map[string]bool{"success": true})
}

// writeJSON writes a JSON response
func writeJSON(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		slog.Error("failed to encode JSON response", "error", err)
	}
}

// writeJSONError writes a JSON error response with consistent format
func writeJSONError(w http.ResponseWriter, message string, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	if err := json.NewEncoder(w).Encode(map[string]interface{}{
		"error":  message,
		"status": statusCode,
	}); err != nil {
		slog.Error("failed to encode error response", "error", err)
	}
}

// BackgroundImage represents a background image with metadata
type BackgroundImage struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Category string `json:"category"`
	Source   string `json:"source"` // "preset" or "uploaded"
}

// BackgroundCategory represents a user-defined category
type BackgroundCategory struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
}

// BackgroundData stores all background metadata
type BackgroundData struct {
	Categories []BackgroundCategory `json:"categories"`
	Images     []BackgroundImage    `json:"images"`
}

// The built-in background categories (they can't be renamed or deleted; loadBackgroundData merges
// any missing from the stored file back in): the twelve every built-in background is in, written once
// in assets.BuiltInBackgroundCategories, then Uploads. Uploads is where an upload goes when no
// category is given, and where the background picker always uploads (Task 90); its icon is the icon
// Uploads category's (database/icon_seeds.go).
var defaultCategories = builtInBackgroundCategories()

func builtInBackgroundCategories() []BackgroundCategory {
	out := make([]BackgroundCategory, 0, len(assets.BuiltInBackgroundCategories)+1)
	for _, c := range append(append([]assets.BuiltInBackgroundCategory(nil), assets.BuiltInBackgroundCategories...), assets.UploadsBackgroundCategory) {
		out = append(out, BackgroundCategory{ID: c.ID, Name: c.Name, Icon: c.Icon})
	}
	return out
}

// getBackgroundDataPath returns the path to the backgrounds metadata file
func (r *Router) getBackgroundDataPath() string {
	return filepath.Join(r.config.DataDir, "backgrounds.json")
}

// loadBackgroundData loads background metadata from file
func (r *Router) loadBackgroundData() (*BackgroundData, error) {
	dataPath := r.getBackgroundDataPath()

	data, err := os.ReadFile(dataPath) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if os.IsNotExist(err) {
		// Return default data with preset categories
		// A copy: a change to the list must never change the shared defaults.
		return &BackgroundData{
			Categories: append([]BackgroundCategory(nil), defaultCategories...),
			Images:     []BackgroundImage{},
		}, nil
	}
	if err != nil {
		return nil, err
	}

	var bgData BackgroundData
	if err := json.Unmarshal(data, &bgData); err != nil {
		return nil, err
	}
	mergeBuiltinBackgroundCategories(&bgData)

	return &bgData, nil
}

// saveBackgroundData saves background metadata to file, atomically: it is written to a temporary
// file beside it, synced, then renamed over it, so a crash or a full disk never leaves a cut-off
// backgrounds.json (which would lose every picture's record). Callers hold r.bgMu from their
// loadBackgroundData to this save, so two changes never overwrite each other.
func (r *Router) saveBackgroundData(data *BackgroundData) error {
	dataPath := r.getBackgroundDataPath()

	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(dataPath), "backgrounds-*.json.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(jsonData); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil { // #nosec G302 -- non-secret public metadata, served to the browser anyway
		return err
	}
	if err := os.Rename(tmpName, dataPath); err != nil {
		return err
	}
	ok = true
	return nil
}

// storeBackgroundLocked records a background in the old code's backgrounds.json for a caller that already holds
// r.bgMu (saveAddressBackground: its "already one of Your backgrounds" check and the store are one step).
func (r *Router) storeBackgroundLocked(dir, id, filename string, data []byte, name, category string) (BackgroundImage, int, string, error) {
	destPath := filepath.Join(dir, filename)
	if err := os.WriteFile(destPath, data, 0644); err != nil { // #nosec G306 -- non-secret public asset/metadata (icon, background, port hint); served to the browser anyway
		_ = os.Remove(destPath)
		return BackgroundImage{}, http.StatusInternalServerError, "Couldn't save the file", err
	}
	img := BackgroundImage{ID: id, Name: name, URL: "/backgrounds/" + filename, Category: category, Source: "uploaded"}

	bgData, err := r.loadBackgroundData()
	if err == nil && backgroundCategoryIndex(bgData, category) < 0 {
		if rerr := os.Remove(destPath); rerr != nil {
			slog.Warn("background upload: could not remove the file after refusing its category", "component", "backgrounds", "path", destPath, "error", rerr)
		}
		return BackgroundImage{}, http.StatusBadRequest, "That category doesn't exist. Reload the page and choose another.", nil
	}
	if err == nil {
		bgData.Images = append(bgData.Images, img)
		err = r.saveBackgroundData(bgData)
	}
	if err != nil {
		slog.Warn("background upload: could not record the background", "component", "backgrounds", "error", err)
		if rerr := os.Remove(destPath); rerr != nil {
			slog.Warn("background upload: could not remove the file after a failed save", "component", "backgrounds", "path", destPath, "error", rerr)
		}
		return BackgroundImage{}, http.StatusInternalServerError, plainFailure("Couldn't add the background to Settings › Backgrounds", err), nil
	}
	return img, 0, "", nil
}

// reservedPath reports whether p's first segment is one HOPS itself serves.
func reservedPath(p string) bool {
	return reservedDashboardSegments[strings.ToLower(strings.SplitN(strings.TrimLeft(p, "/"), "/", 2)[0])]
}

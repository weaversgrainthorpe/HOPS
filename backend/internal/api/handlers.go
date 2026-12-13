package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	_ "image/gif"
	_ "image/jpeg"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/converters"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	statuspkg "github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"gopkg.in/yaml.v3"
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

// databaseState says whether HOPS can read its database now: a real read (the
// schema's first page), not only a ping, which an open SQLite handle passes
// even when the file can't be read. {"connected": true} when it could;
// {"connected": false} when the read failed; {"connected": false, "busy":
// true} when it ran out of time, which mostly means the one database
// connection is busy (a backup's VACUUM INTO, a save), not that the database
// is unreadable: the page counts those separately (Task 162 fix round, M2).
func (r *Router) databaseState(parent context.Context) map[string]interface{} {
	ctx, cancel := context.WithTimeout(parent, databaseReadTimeout)
	defer cancel()
	var n int
	err := r.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&n)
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
	if n, ok := r.iconLeftoverNotice(); ok {
		adminNotices = append(adminNotices, n)
	}
	if n, ok := r.trustedListNotice(); ok {
		adminNotices = append(adminNotices, n)
	}
	if n, ok := r.iconAdoptNotice(); ok {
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

	// The first sign-in after the 3.2 upgrade: its sign-in notice is done.
	if err := database.ClearSignInNotice(r.db); err != nil {
		slog.Warn("could not record that the 3.2 sign-in notice was seen; it may show once more", "component", "auth", "error", err)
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
	// Once, after the 3.2 upgrade signed everyone out: the sign-in dialog
	// says why, until the first sign-in.
	if !authenticated {
		if pending, err := database.SignInNoticePending(r.db); err != nil {
			slog.Warn("auth check: could not read whether to explain the 3.2 sign-out", "component", "auth", "error", err)
		} else if pending {
			out["signInNotice"] = database.SignInNoticeText
		}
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

// handleGetStatus returns status check results
func (r *Router) handleGetStatus(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// The detail differs signed in and out: never cached or shared.
	sessionDependent(w)

	// Extract entry ID from URL path
	entryID := req.URL.Path[len("/api/status/"):]
	if entryID == "" {
		writeDevRefusal(w, "Entry ID required", http.StatusBadRequest)
		return
	}

	// Checks switched off for the tile: say so explicitly rather than
	// "unknown", so the badge shows "checks off", not "something's wrong".
	// On/off follows the same rule as the checker (the tile On and every
	// gate above it Enabled) and the response names what decided it
	// (source, sourceId): the tile, or the outermost Disabled gate. The config must be readable to know that; if it
	// isn't, say so instead of guessing.
	doc, err := configdoc.Load(r.db)
	if err != nil {
		slog.Error("status lookup: cannot load config", "component", "api", "error", err)
		writeJSONError(w, plainFailureNext("HOPS can't read its dashboards right now", err, plainerr.ReloadAgain), http.StatusServiceUnavailable)
		return
	}
	admin, err := r.adminState(req)
	if err != nil {
		writeSessionStoreError(w, err)
		return
	}
	// An admin-only dashboard's tiles are unknown to a viewer (admin_only.go; the tables decide once they hold it).
	if doc, err = r.viewerDoc(req.Context(), doc, admin); err != nil {
		slog.Error("status lookup: cannot read the dashboards", "component", "api", "error", err)
		writeJSONError(w, plainFailureNext("HOPS can't read its dashboards right now", err, plainerr.ReloadAgain), http.StatusServiceUnavailable)
		return
	}
	result, err := r.statusOf(doc, entryID, admin)
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "HOPS couldn't read the last status check", plainerr.ReloadAgain, err)
		return
	}
	writeJSON(w, result)
}

// MaxStatusBatch bounds one batch read (GET /api/status?id=…&id=…); the client
// splits a longer list.
const MaxStatusBatch = 200

// statusBatchesPerMinute: batch status reads one client may make per minute
// (final review M7). The route is public and each read loads the whole
// config, so an anonymous loop is held back. A dashboard page polls every
// 30 s, one request per ~80 tiles, plus one read when a tab's tiles are shown:
// a few a minute. 300 leaves room for many open pages behind one address (a
// proxy HOPS doesn't trust, a household behind one router) and fast tab
// switching.
const statusBatchesPerMinute = 300

// statusBatchRefused is what a client over statusBatchesPerMinute is told; the
// page shows it on each status dot it couldn't update.
const statusBatchRefused = "Too many status checks from here in the last minute, so the status dots aren't up to date. They update again within a minute."

// handleGetStatusBatch returns many tiles' status in one request
// (GET /api/status?id=a&id=b): the config is read ONCE for all of them (Pi
// Zero: the page's poll was one whole-config read per tile). Each id's answer
// is exactly what GET /api/status/{id} gives, under "statuses". A failure for
// one id fails the request (never a partial answer posing as complete).
func (r *Router) handleGetStatusBatch(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sessionDependent(w)
	if !r.statusLimiter.Allow(r.clientIP(req)) {
		w.Header().Set("Retry-After", "60")
		writeJSONError(w, statusBatchRefused, http.StatusTooManyRequests)
		return
	}
	var ids []string
	seen := map[string]bool{}
	for _, id := range req.URL.Query()["id"] {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		writeDevRefusal(w, "Entry IDs required (id=a&id=b)", http.StatusBadRequest)
		return
	}
	if len(ids) > MaxStatusBatch {
		writeJSONError(w, fmt.Sprintf("Too many entry IDs: at most %d a request", MaxStatusBatch), http.StatusBadRequest)
		return
	}
	doc, err := configdoc.Load(r.db)
	if err != nil {
		slog.Error("status lookup: cannot load config", "component", "api", "error", err)
		writeJSONError(w, plainFailureNext("HOPS can't read its dashboards right now", err, plainerr.ReloadAgain), http.StatusServiceUnavailable)
		return
	}
	admin, err := r.adminState(req)
	if err != nil {
		writeSessionStoreError(w, err)
		return
	}
	// An admin-only dashboard's tiles are unknown to a viewer (admin_only.go; the tables decide once they hold it).
	if doc, err = r.viewerDoc(req.Context(), doc, admin); err != nil {
		slog.Error("status lookup: cannot read the dashboards", "component", "api", "error", err)
		writeJSONError(w, plainFailureNext("HOPS can't read its dashboards right now", err, plainerr.ReloadAgain), http.StatusServiceUnavailable)
		return
	}
	out := make(map[string]map[string]interface{}, len(ids))
	for _, id := range ids {
		res, err := r.statusOf(doc, id, admin)
		if err != nil {
			writePlainErrorNext(w, http.StatusInternalServerError, "HOPS couldn't read the last status check", plainerr.ReloadAgain, err)
			return
		}
		out[id] = res
	}
	writeJSON(w, map[string]interface{}{"statuses": out})
}

// statusOf is one tile's status answer, from a config already loaded (the
// caller's view: visibleDoc): off
// ("disabled", with what decided it), no result yet ("unknown"), or the cached
// result, its detail trimmed for a signed-out viewer.
func (r *Router) statusOf(doc configdoc.Obj, entryID string, admin bool) (map[string]interface{}, error) {
	// The tile's resolved settings (global values when the tile isn't in
	// the config). intervalMinutes lets the UI judge staleness against the
	// real probe interval rather than a guessed default.
	dash, tab, folders, tile, found := configdoc.FindTileWithAncestors(doc, entryID)
	eff := configdoc.Resolve(r.settings, dash)
	on, source, sourceID := configdoc.EffectiveStatusChecks(r.settings, dash, tab, folders, tile)
	if found && !on {
		return map[string]interface{}{"status": "disabled", "source": string(source), "sourceId": sourceID}, nil
	}
	// doc is the caller's view (visibleDoc). A tile a viewer can't see (on an admin-only dashboard, or
	// on none) gets the answer of a tile with no result yet: a result kept for it is never read, so an
	// admin-only tile's status can't reach a viewer, and its answer is the same as for a made-up id.
	if !found && !admin {
		return map[string]interface{}{
			"status":          "unknown",
			"intervalMinutes": eff.StatusCheckIntervalMinutes,
			"source":          string(source),
			"sourceId":        sourceID,
		}, nil
	}

	// The look-only preview (dev builds): its status checks don't run, so the copy's stored result is never shown.
	if words := lookOnlyStatus(r.config); words != "" {
		return map[string]interface{}{
			"status":          "unknown",
			"detail":          words,
			"intervalMinutes": eff.StatusCheckIntervalMinutes,
			"source":          string(source),
			"sourceId":        sourceID,
		}, nil
	}

	var status string
	var responseTime sql.NullInt64
	var lastChecked, detail string

	err := r.db.QueryRow(
		"SELECT status, response_time, last_checked, detail FROM status_cache WHERE entry_id = ?",
		entryID,
	).Scan(&status, &responseTime, &lastChecked, &detail)

	if err == sql.ErrNoRows {
		// No cached status
		return map[string]interface{}{
			"status":          "unknown",
			"intervalMinutes": eff.StatusCheckIntervalMinutes,
			"source":          string(source),
			"sourceId":        sourceID,
		}, nil
	}
	if err != nil {
		return nil, err
	}

	result := map[string]interface{}{
		"status":          status,
		"lastChecked":     hopstime.SentText(lastChecked), // either stored form, sent as UTC "…Z" (I5; tenet 13)
		"intervalMinutes": eff.StatusCheckIntervalMinutes,
		"source":          string(source),
		"sourceId":        sourceID,
	}
	if responseTime.Valid {
		result["responseTime"] = responseTime.Int64
	}
	if detail != "" {
		// /api/status/ is public: only an admin sees the raw reason, which can
		// carry addresses and URLs.
		if !admin {
			detail = statuspkg.PublicDetail(detail)
		}
		if detail != "" {
			result["detail"] = detail
		}
	}
	return result, nil
}

// EmbeddedAsset represents a file embedded in an export for portability
type EmbeddedAsset struct {
	ContentType string `json:"contentType"`
	Data        string `json:"data"` // base64-encoded
}

// isLocalAssetRef returns true if the URL is a local file path that should be embedded in exports.
func isLocalAssetRef(url string) bool {
	if url == "" {
		return false
	}
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		return false
	}
	return strings.HasPrefix(url, "/")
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

// errNotUpload: an asset path that is not a user-uploaded icon or background
// (a root-relative link to somewhere else); it is left as a reference only.
var errNotUpload = errors.New("not an uploaded icon or background")

// readAsset reads the bytes of a user upload (icon or background) referenced
// by URL path, from disk under dataDir. Bundled pictures are not read here
// (bundledAsset). Any other path returns errNotUpload.
func readAsset(urlPath string, dataDir string) ([]byte, string, error) {
	filename := filepath.Base(urlPath)
	var kind string
	switch {
	case strings.HasPrefix(urlPath, "/icons/"):
		kind = "icons"
	case strings.HasPrefix(urlPath, "/backgrounds/"):
		kind = "backgrounds"
	default:
		return nil, "", errNotUpload
	}
	path := filepath.Join(dataDir, kind, filename)
	data, err := os.ReadFile(path) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return nil, "", err
	}
	return data, contentTypeFromPath(path), nil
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

// contentTypeFromPath infers MIME type from file extension.
func contentTypeFromPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

// forEachPictureRef calls fn for each picture the dashboards hold, with where it is held (store.PictureUse, each place
// named as stored, Hidden when it is held there but not shown: configdoc.IconHidden, configdoc.BackgroundHidden): each
// dashboard's and tab's background, each tab's icon, and each folder's, tile's and note's icon and background, in the
// order they are on the dashboards; a slideshow's pictures one call each (a picture twice in one slideshow, once).
// Every reference is passed, local or not, shown or not. The export (collectLocalAssetRefs, and so embedAssets and
// assetsOnlyFor), the import's picture lines (pictureUses, unlistedPictures) and the preview's (picturesTheFileLacks)
// all take it, so they can never disagree (review 3.6c list r12, R12-1). Other walks read the same places for their
// own answers: Settings' usage (iconUsageByURL, backgroundUsageWith, also the import's outside-picture copy), the
// import's counts (countImport) and the store's outside pictures (outsideInDocument);
// TestEveryWalkOfPicturesFindsTheSamePlaces holds the usage walks to the same set of pictures (r13, R13-9).
func forEachPictureRef(dashboards []configdoc.Obj, fn func(ref string, use store.PictureUse)) {
	background := func(v any, at store.Place) {
		b, _ := v.(configdoc.Obj)
		hidden := configdoc.BackgroundHidden(b)
		switch b["type"] {
		case "image":
			if s, ok := b["value"].(string); ok {
				fn(s, store.PictureUse{Place: at, Background: true, Hidden: hidden})
			}
		case "slideshow":
			images, _ := b["images"].([]any)
			once := map[string]bool{}
			for _, img := range images {
				if s, ok := img.(string); ok && !once[s] {
					once[s] = true
					fn(s, store.PictureUse{Place: at, Background: true, Slideshow: len(images) > 1, Hidden: hidden})
				}
			}
		}
	}
	icon := func(o configdoc.Obj, tile bool, at store.Place) {
		if s, ok := o["iconUrl"].(string); ok {
			fn(s, store.PictureUse{Place: at, Hidden: configdoc.IconHidden(o, tile)})
		}
	}
	for _, d := range dashboards {
		dash := dashboardLabel(d)
		background(d["background"], store.Place{Kind: store.PlaceDashboard, Dashboard: dash})
		tabs, _ := d["tabs"].([]any)
		for _, t := range tabs {
			tab, _ := t.(configdoc.Obj)
			if tab == nil {
				continue
			}
			tabName, _ := tab["name"].(string)
			at := store.Place{Kind: store.PlaceTab, Dashboard: dash, Tab: tabName}
			icon(tab, false, at)
			background(tab["background"], at)
		}
		configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, tab configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
			at := store.Place{Kind: configdoc.ItemKindOf(n), Dashboard: dash}
			at.Name, _ = n["name"].(string)
			at.Tab, _ = tab["name"].(string)
			if len(path) > 0 {
				at.Folder, _ = path[len(path)-1]["name"].(string)
			}
			icon(n, n["kind"] != "folder" && n["type"] != "note", at)
			background(n["background"], at)
			return true
		})
	}
}

// collectLocalAssetRefs returns every local file URL path the config's
// dashboards use (forEachPictureRef's, plus the icons of a HOPS 2 file's
// groups and entries), each once: what an export embeds.
func collectLocalAssetRefs(cfg map[string]interface{}) []string {
	refs := make(map[string]bool)
	raw, _ := cfg["dashboards"].([]interface{})
	var dashboards []configdoc.Obj
	for _, d := range raw {
		if dm, ok := d.(configdoc.Obj); ok {
			dashboards = append(dashboards, dm)
		}
	}
	forEachPictureRef(dashboards, func(ref string, _ store.PictureUse) {
		if isLocalAssetRef(ref) {
			refs[ref] = true
		}
	})
	// A HOPS 2 file's groups and entries (a HOPS 3 dashboard has none).
	for _, dashboard := range dashboards {
		tabs, _ := dashboard["tabs"].([]interface{})
		for _, t := range tabs {
			tab, _ := t.(configdoc.Obj)
			groups, _ := tab["groups"].([]interface{})
			for _, g := range groups {
				group, ok := g.(configdoc.Obj)
				if !ok {
					continue
				}
				if iconURL, ok := group["iconUrl"].(string); ok && isLocalAssetRef(iconURL) {
					refs[iconURL] = true
				}
				entries, _ := group["entries"].([]interface{})
				for _, e := range entries {
					entry, ok := e.(configdoc.Obj)
					if !ok {
						continue
					}
					if iconURL, ok := entry["iconUrl"].(string); ok && isLocalAssetRef(iconURL) {
						refs[iconURL] = true
					}
				}
			}
		}
	}

	result := make([]string, 0, len(refs))
	for ref := range refs {
		result = append(result, ref)
	}
	return result
}

// MissingAsset is an uploaded picture the config refers to that an export
// could not read, so it is not in the file. The export lists these under
// config.missingAssets, the response carries them in MissingAssetsHeader, and
// an import of the file reports each one as not restored.
type MissingAsset struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// MissingAssetsHeader carries an export's missing assets to the page that
// asked for the download: a URL-escaped JSON array of MissingAsset.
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

// missingAssetsKey is the config key listing an export's missing assets.
const missingAssetsKey = "missingAssets"

// embedAssets reads local files referenced in the config and adds them as base64 data
// to the cfg["assets"] map. It returns the number embedded and every uploaded
// picture that could not be read (also listed in cfg["missingAssets"]), so the
// export says what it left out instead of only logging it.
func (r *Router) embedAssets(cfg map[string]interface{}) (int, []MissingAsset) {
	refs := collectLocalAssetRefs(cfg)
	sort.Strings(refs)
	embedded := make(map[string]EmbeddedAsset)
	var missing []MissingAsset
	for _, urlPath := range refs {
		if bundled, _ := bundledAsset(urlPath); bundled {
			continue // packaged in every HOPS; never an asset of the export
		}
		data, contentType, err := readAsset(urlPath, r.config.DataDir)
		if errors.Is(err, errNotUpload) {
			continue // a link elsewhere, not a file HOPS holds
		}
		if err != nil {
			reason := "could not be read"
			if errors.Is(err, fs.ErrNotExist) {
				reason = "the file is missing from the data folder"
			}
			slog.Warn("could not read asset for export; listed as missing in the file", "component", "export", "path", urlPath, "error", err)
			missing = append(missing, MissingAsset{Path: urlPath, Reason: reason})
			continue
		}
		embedded[urlPath] = EmbeddedAsset{
			ContentType: contentType,
			Data:        base64.StdEncoding.EncodeToString(data),
		}
	}

	if len(embedded) > 0 {
		cfg["assets"] = embedded
	}
	if len(missing) > 0 {
		cfg[missingAssetsKey] = missing
	}
	return len(embedded), missing
}

// fileMissingList is the file's own list of the pictures the exporting HOPS couldn't include (config.missingAssets),
// each with a path; damaged when the list isn't a list or an entry has no path (said, never ignored). One reading, for
// the import (missingFromExport) and the preview (picturesTheFileLacks).
func fileMissingList(importedConfig map[string]interface{}) (entries []MissingAsset, damaged bool) {
	raw, has := importedConfig[missingAssetsKey]
	if !has || raw == nil {
		return nil, false
	}
	list, ok := raw.([]interface{})
	if !ok {
		return nil, true
	}
	for _, item := range list {
		m, _ := item.(map[string]interface{})
		p, _ := m["path"].(string)
		reason, _ := m["reason"].(string)
		if p == "" {
			damaged = true
			continue
		}
		entries = append(entries, MissingAsset{Path: p, Reason: reason})
	}
	return entries, damaged
}

// fileAssets is the file's pictures (config.assets) by address; unreadable when it is there but not an object. One
// reading, for the import (restoreAssetsTracked) and the preview (picturesTheFileLacks).
func fileAssets(importedConfig map[string]interface{}) (assets map[string]interface{}, unreadable bool) {
	raw, has := importedConfig["assets"]
	if !has {
		return nil, false
	}
	assets, ok := raw.(map[string]interface{})
	return assets, !ok
}

// missingFromExport lists the pictures the exporting HOPS could not read
// (config.missingAssets) as not restored, unless this HOPS already has the
// file, each saying where the dashboards used it; one nothing imported uses is
// in unused (review 3.6c list r11, R11-2). Anything malformed in the list is
// said too (listDamaged), never ignored.
func (r *Router) missingFromExport(importedConfig map[string]interface{}, dashboards []configdoc.Obj) (out pictureLines) {
	entries, damaged := fileMissingList(importedConfig)
	if damaged {
		slog.Warn("import: the file's list of missing pictures is not a list, or an entry has no path", "component", "import")
		out.listDamaged = true
	}
	for _, e := range entries {
		if r.alreadyHere(e.Path) {
			continue
		}
		// The exporting HOPS's reason is for the log; the admin is told it isn't in the file (review 3.6c list r10, R10-7).
		slog.Warn("import: a picture the file lists as missing", "component", "import", "path", e.Path, "reason", e.Reason)
		out.asset(e.Path, assetNotInFile, pictureUses(dashboards, e.Path))
	}
	return out
}

// alreadyHere: p is an uploaded icon or background this HOPS already holds, so a file that lacks it lacks nothing.
func (r *Router) alreadyHere(p string) bool {
	if kind, name, ok := userAssetKindName(p); ok && database.ValidImageName(name) {
		if _, err := os.Stat(filepath.Join(r.config.DataDir, kind, name)); err == nil {
			return true
		}
	}
	return false
}

// unlistedPictures are the pictures the dashboards use that the file neither carries (assets) nor lists as missing,
// and that this HOPS hasn't got, each once, in the order the dashboards hold them (review 3.6c list r13, R13-2): a
// built-in one this version of HOPS doesn't include (a file from a HOPS whose built-in sets have more never carries
// one), and an uploaded one (a hand-edited or damaged file). The uploaded ones only when the file's pictures could be
// read and its list isn't damaged: otherwise its whole-file line already says so. One walk (forEachPictureRef), for
// the import and the preview.
func (r *Router) unlistedPictures(importedConfig map[string]interface{}, dashboards []configdoc.Obj) (builtIn, uploaded []string) {
	assets, unreadable := fileAssets(importedConfig)
	entries, damaged := fileMissingList(importedConfig)
	listed := map[string]bool{}
	for _, e := range entries {
		listed[e.Path] = true
	}
	seen := map[string]bool{}
	forEachPictureRef(dashboards, func(ref string, _ store.PictureUse) {
		if seen[ref] || !isLocalAssetRef(ref) || listed[ref] {
			return
		}
		seen[ref] = true
		if _, carried := assets[ref]; carried {
			return
		}
		if bundled, present := bundledAsset(ref); bundled {
			if !present {
				builtIn = append(builtIn, ref)
			}
			return
		}
		if _, _, ok := userAssetKindName(ref); ok && !unreadable && !damaged && !r.alreadyHere(ref) {
			uploaded = append(uploaded, ref)
		}
	})
	return builtIn, uploaded
}

// previewPictures is what the preview says, from the file alone, about the pictures the import will say it couldn't
// add (review 3.6c list r12, R12-9; r13, R13-1, R13-2): the file's pictures as a whole can't be read (unreadable), or
// its list of the pictures it couldn't include is damaged (listDamaged), each said by itself; the pictures the
// dashboards use that aren't in the file (notInFile: listed as missing, or in neither list), and the built-in ones this
// version of HOPS doesn't include (builtIn), each by file name, once, in name order.
type previewPictures struct {
	unreadable, listDamaged bool
	notInFile, builtIn      []string
}

// picturesTheFileLacks reads the file for the preview with the import's own readings (fileAssets, fileMissingList,
// unlistedPictures, alreadyHere, bundledAsset) and its one walk, counting only the pictures something imported shows,
// as the import's Check these does. A copy in the file that is damaged is found only as it imports.
func (r *Router) picturesTheFileLacks(importedConfig map[string]interface{}, dashboards []configdoc.Obj) (out previewPictures) {
	// Only a picture something imported shows: one held only where it doesn't show is under the import's Nothing to do,
	// so the preview leaves it out too (review 3.6c list r14, R14-4).
	used := map[string]bool{}
	forEachPictureRef(dashboards, func(ref string, use store.PictureUse) {
		if !use.Hidden {
			used[ref] = true
		}
	})
	add := func(list []string, p string) []string {
		if name := path.Base(p); !slices.Contains(list, name) {
			list = append(list, name)
		}
		return list
	}
	assets, unreadable := fileAssets(importedConfig)
	entries, damaged := fileMissingList(importedConfig)
	out.unreadable, out.listDamaged = unreadable, damaged
	for _, e := range entries {
		if used[e.Path] && !r.alreadyHere(e.Path) {
			out.notInFile = add(out.notInFile, e.Path)
		}
	}
	for p := range assets {
		if bundled, present := bundledAsset(p); bundled && !present && used[p] {
			out.builtIn = add(out.builtIn, p)
		}
	}
	builtIn, uploaded := r.unlistedPictures(importedConfig, dashboards)
	for _, p := range builtIn {
		if used[p] {
			out.builtIn = add(out.builtIn, p)
		}
	}
	for _, p := range uploaded {
		if used[p] {
			out.notInFile = add(out.notInFile, p)
		}
	}
	sort.Strings(out.notInFile)
	sort.Strings(out.builtIn)
	return out
}

// restoreAssetsTracked extracts embedded assets from an imported config and
// writes them to disk, returning how many it restored and what it couldn't
// (pictureLines): each picture the dashboards used, saying where (Check
// these), each nothing imported uses (Nothing to do), and the file's pictures
// as a whole (review 3.6c list r11, R11-2; r12, R12-3), then each picture the
// dashboards use that the file neither carries nor lists (unlistedPictures;
// r13, R13-2). dashboards are the imported ones, named as stored. It appends each file it writes to *written
// (when given), so an import that doesn't commit can remove them.
func (r *Router) restoreAssetsTracked(importedConfig map[string]interface{}, dashboards []configdoc.Obj, written *[]string) (restored int, lines pictureLines) {
	lines = r.missingFromExport(importedConfig, dashboards)
	assetsMap, unreadable := fileAssets(importedConfig) // unreadable: assetsMap is nil, so none is restored
	if unreadable {
		slog.Warn("import: the file's pictures are not an object, so none were restored", "component", "import")
		lines.unreadable = true
	}

	// One line per picture, in plain words; the raw reason is in the log (review 3.6c list r10, R10-7).
	fail := func(urlPath, reason string, err error) {
		slog.Warn("failed to restore asset", "component", "import", "path", urlPath, "reason", reason, "error", err)
		lines.asset(urlPath, reason, pictureUses(dashboards, urlPath))
	}
	keys := make([]string, 0, len(assetsMap))
	for k := range assetsMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, urlPath := range keys {
		// A packaged picture (an older export may carry one) is already here: not a
		// failure. One this version doesn't ship is, since the reference won't show.
		if bundled, present := bundledAsset(urlPath); bundled {
			if !present {
				// Nothing to upload: where it was used, and how to choose another (review 3.6c list r11, R11-1).
				slog.Warn("failed to restore asset", "component", "import", "path", urlPath, "reason", "a built-in picture this version doesn't include")
				lines.builtIn(urlPath, pictureUses(dashboards, urlPath))
			}
			continue
		}
		assetMap, ok := assetsMap[urlPath].(map[string]interface{})
		if !ok {
			fail(urlPath, assetDamaged, nil)
			continue
		}
		dataStr, _ := assetMap["data"].(string)
		if dataStr == "" {
			fail(urlPath, assetDamaged, nil)
			continue
		}

		kind, name, ok := userAssetKindName(urlPath)
		if !ok {
			fail(urlPath, assetBadName, nil)
			continue
		}
		// The same checks as a normal upload of its kind:
		// a safe name, an allowed type, the size cap, the header and
		// dimension check, the type matching the name, an icon PNG
		// re-encoded. Anything refused is listed, never written.
		if !database.ValidImageName(name) {
			fail(urlPath, assetBadName, nil)
			continue
		}
		if !database.AllowedImageExt(kind, strings.ToLower(filepath.Ext(name))) {
			fail(urlPath, assetWrongKind, nil)
			continue
		}
		diskPath := filepath.Join(r.config.DataDir, kind, name)

		// Skip if file already exists
		if _, err := os.Stat(diskPath); err == nil {
			slog.Debug("asset already exists, skipping", "component", "import", "path", diskPath)
			continue
		}

		// Pictures inside an import have their own limit (archivedPictureLimit),
		// not the one-at-a-time upload settings; one over it is named in the list.
		limit := r.archivedPictureLimit(kind)
		tooBig := assetTooBig(limit, kind)
		if int64(base64.StdEncoding.DecodedLen(len(dataStr))) > limit+2 {
			fail(urlPath, tooBig, nil)
			continue
		}
		fileData, err := base64.StdEncoding.DecodeString(dataStr)
		if err != nil {
			slog.Warn("import: asset base64 unreadable", "component", "import", "path", urlPath, "error", err)
			fail(urlPath, assetDamaged, nil)
			continue
		}
		if int64(len(fileData)) > limit {
			fail(urlPath, tooBig, nil)
			continue
		}
		fileData, err = processArchiveImage(kind, name, fileData)
		if err != nil {
			fail(urlPath, pictureCheckWords(err), err)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(diskPath), 0755); err != nil { // #nosec G301 -- data dir for non-secret files (icons, backgrounds); HOPS is the only service user, accepted in triage
			fail(urlPath, assetNotSaved, err)
			continue
		}
		if err := os.WriteFile(diskPath, fileData, 0644); err != nil { // #nosec G306 -- non-secret public asset/metadata (icon, background, port hint); served to the browser anyway
			fail(urlPath, assetNotSaved, err)
			continue
		}

		restored++
		if written != nil {
			*written = append(*written, diskPath)
		}
		slog.Debug("restored asset", "component", "import", "url", urlPath, "path", diskPath)
	}
	// After the file's own pictures: those the dashboards use that the file neither carries nor lists, and this HOPS
	// hasn't got (review 3.6c list r13, R13-2).
	builtIn, uploaded := r.unlistedPictures(importedConfig, dashboards)
	for _, p := range builtIn {
		slog.Warn("import: a built-in picture the dashboards use that this version doesn't include", "component", "import", "path", p)
		lines.builtIn(p, pictureUses(dashboards, p))
	}
	for _, p := range uploaded {
		slog.Warn("import: a picture the dashboards use that the file neither carries nor lists", "component", "import", "path", p)
		lines.asset(p, assetNotInFile, pictureUses(dashboards, p))
	}
	return restored, lines
}

// handleExportConfig is GET /api/config/export: one dashboard (dashboardId=<id>) or every dashboard
// (scope=dashboards) as the export file, JSON only. Once the tables hold the dashboards (always, after start-up)
// the file is made from them (exportFromTables, phase 3.9 b2); exportFromOldCopy serves a router with no tables,
// which only the old code's tests build (it goes with them, phase 3.9 b12).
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
	if r.storeDB != nil {
		r.exportFromTables(w, req)
		return
	}
	r.exportFromOldCopy(w, req)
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

// exportFromOldCopy exports the old copy inside the v3 export envelope, for a router with no tables (the old
// code's tests). The envelope has no top-level "dashboards" key on purpose, so an older (v2.x) HOPS rejects the
// file instead of misreading v3 data as v2. With neither dashboardId nor scope it is the whole document.
func (r *Router) exportFromOldCopy(w http.ResponseWriter, req *http.Request) {
	cfg, err := configdoc.Load(r.db)
	if err != nil {
		slog.Error("export: stored config unreadable", "component", "export", "error", err)
		writeJSONError(w, plainFailure("HOPS couldn't read your saved dashboards, so nothing was exported", err), http.StatusInternalServerError)
		return
	}
	stored := cfg // the whole document; cfg may be narrowed to one dashboard below

	dashboardId := req.URL.Query().Get("dashboardId")
	what, fallback := "config", "" // the file's name: the one namer, hopstime.DownloadName (owner 2026-12-05)
	exportType := "full"

	// scope=dashboards is Export all: every dashboard and nothing else (no
	// theme or settings), so it is plainly not a backup of the app.
	switch scope := req.URL.Query().Get("scope"); {
	case scope == "dashboards" && dashboardId == "":
		list, _ := cfg["dashboards"].([]any)
		if list == nil {
			list = []any{} // an empty list, which import refuses as "no dashboards", never null
		}
		cfg = configdoc.Obj{"dashboards": list}
		exportType = "dashboards"
		what = "all dashboards"
	case scope != "":
		writeDevRefusal(w, "Unknown export scope "+strconv.Quote(scope)+": use scope=dashboards (without dashboardId) for Export all", http.StatusBadRequest)
		return
	}

	// If a specific dashboard is requested, filter the config
	if dashboardId != "" {
		target, ok := storedDashboards(cfg)[dashboardId]
		if !ok {
			writeJSONError(w, "Dashboard not found", http.StatusNotFound)
			return
		}
		cfg = configdoc.Obj{"dashboards": []interface{}{target}}
		exportType = "single-dashboard"
		name, _ := target["name"].(string)
		what, fallback = name, "dashboard"
	}

	// The layout-form marker travels in config.layoutVersion (also for a
	// single-dashboard export), so an import can refuse any other form. A
	// stored document at another version would be mislabelled, so refuse
	// (start-up already blocks one; this never stamps a guess).
	if lerr := configdoc.CheckLayoutVersion(stored); lerr != nil {
		slog.Error("export: stored config is not in this build's layout form", "component", "export", "error", lerr)
		writeJSONError(w, plainFailureNext("HOPS couldn't read your saved dashboards (they are in a form this version of HOPS doesn't use), so nothing was exported", lerr, plainerr.ReloadAgain), http.StatusInternalServerError)
		return
	}
	cfg[configdoc.LayoutVersionKey] = configdoc.LayoutVersion

	// Embed local asset files (icons, backgrounds) as base64 for portability
	assetCount, missing := r.embedAssets(cfg)
	if assetCount > 0 {
		slog.Info("embedded assets in export", "component", "export", "count", assetCount)
	}
	if len(missing) > 0 {
		// The download itself can't show a warning: the page reads this header.
		if b, err := json.Marshal(missing); err == nil {
			w.Header().Set(MissingAssetsHeader, url.PathEscape(string(b)))
		}
	}

	envelope := map[string]interface{}{
		"format":        "hops-export",
		"schemaVersion": configdoc.SchemaVersion,
		"exportedAt":    hopstime.Stamp(time.Now()), // UTC with a Z (tenet 13)
		"exportType":    exportType,
		"config":        cfg,
	}
	exportData, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "HOPS couldn't write the export file", plainerr.TryAgain, err)
		return
	}
	r.writeExport(w, exportData, what, fallback)
}

// handleResetConfig resets the configuration to factory defaults
func (r *Router) handleResetConfig(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.oldDocWriteRefused(w) {
		return // the new tables hold the dashboards: a reset of the old copy would never show
	}
	// It replaces every dashboard: refused while any is being edited.
	if le := r.anyEditLeaseRefusal("Nothing was reset: ", leaseTokenOf(req)); le != nil {
		writeAPIError(w, le)
		return
	}

	// A safety backup first; without one the reset is refused (nothing is
	// changed), never done regardless.
	damagedCopy := false
	if r.backupManager != nil {
		kept, err := r.backupManager.CreateBackupWithDB(r.db, database.FactoryResetReason)
		if err != nil {
			slog.Error("factory reset refused: pre-factory-reset backup failed", "component", "backup", "error", err)
			writeJSONError(w, plainFailure("Couldn't take a safety backup first, so nothing was reset", err), http.StatusInternalServerError)
			return
		}
		// A damaged database was kept aside as it is (Task 169): its keys and
		// sign-ins are the live ones, so they are replaced, but only once the
		// reset has succeeded, so a refused reset changes nothing (re-review R2).
		damagedCopy = database.IsDamagedCopy(kept)
	}

	// The Sample must pass the same checks as a save, or nothing is reset.
	if err := sampleSaveProblem(r.settings); err != nil {
		slog.Error("factory reset refused: the built-in Sample fails the save checks", "component", "api", "error", err)
		writeJSONError(w, factoryResetSampleRefusal, http.StatusInternalServerError)
		return
	}

	if err := database.ResetConfig(r.db); err != nil {
		slog.Error("factory reset failed; stored config left untouched", "component", "api", "error", err)
		writeJSONError(w, plainFailure("Factory reset didn't run (nothing was changed)", err), http.StatusInternalServerError)
		return
	}

	if damagedCopy {
		// The answer says it, so the page shows it before anything else: the
		// admin is signed out by it (re-review R2).
		var answer map[string]interface{}
		if err := json.Unmarshal([]byte(database.SampleConfig), &answer); err != nil {
			answer = map[string]interface{}{}
		}
		answer["resetWarning"] = r.renewKeysAfterDamagedCopy()
		writeJSON(w, answer)
		return
	}

	// Return the new default config
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(database.SampleConfig)) // #nosec G104 -- response write: a client that hung up cannot be told, nothing to recover
}

// IconMatch holds the result of an icon lookup
type IconMatch struct {
	Icon     string
	ImageURL string
	Color    string
}

// Brand aliases - maps sub-brands or alternative names to their parent/canonical icon
var brandAliases = map[string]string{
	// TP-Link family
	"deco":   "tp-link",
	"tapo":   "tp-link",
	"kasa":   "tp-link",
	"omada":  "tp-link",
	"archer": "tp-link",
	"tplink": "tp-link",

	// qBittorrent's own nickname ("qBit Manage")
	"qbit": "qbittorrent",

	// Ubiquiti family
	"ubnt":       "ubiquiti",
	"edgemax":    "ubiquiti",
	"edgerouter": "ubiquiti",
	"amplifi":    "ubiquiti",

	// Netgear family
	"orbi":      "netgear",
	"nighthawk": "netgear",

	// Google family
	"nest":       "google-home",
	"chromecast": "google-chrome",

	// Amazon family
	"echo":   "alexa",
	"ring":   "amazon",
	"kindle": "amazon",
	"firetv": "amazon",

	// Home Assistant
	"hass":          "home-assistant",
	"hassio":        "home-assistant",
	"homeassistant": "home-assistant",

	// Smart displays/clocks (Ulanzi runs AWTRIX/ESPHome)
	"ulanzi": "esphome",
	"awtrix": "esphome",

	// Pi-hole / AdGuard
	"pihole":  "pi-hole",
	"adguard": "adguard-home",

	// NAS brands
	"dsm":       "synology",
	"freenas":   "truenas-core",
	"truenas":   "truenas-scale",
	"xpenology": "synology",

	// Virtualization
	"pve":     "proxmox",
	"esxi":    "vmware-esxi",
	"vcenter": "vmware",
	"vsphere": "vmware",

	// Container orchestration
	"k8s":      "kubernetes",
	"kubectl":  "kubernetes",
	"microk8s": "kubernetes",
	"swarm":    "docker",

	// Networking/Firewall
	"fortigate": "fortinet",

	// VPN
	"wg": "wireguard",

	// Password managers
	"keepass": "keepassxc",

	// Reverse proxy
	"npm": "nginx-proxy-manager",

	// Monitoring
	"influx": "influxdb",

	// Cloudflare
	"cloudflared": "cloudflare",

	// Databases
	"postgres": "postgresql",
	"mongo":    "mongodb",
}

// iconRecord holds a pre-loaded icon from the database for in-memory matching
type iconRecord struct {
	Name       string // lowercase
	ID         string // lowercase
	Normalized string // lowercase with spaces/hyphens/underscores removed
	Icon       string
	ImageURL   string
	Color      string
	HasImage   bool // true if image_url is non-empty (prioritized in matching)
}

// loadAllIcons loads all icons from the database into memory for batch matching
func (r *Router) loadAllIcons() ([]iconRecord, error) {
	rows, err := r.db.Query(`SELECT id, name, icon, COALESCE(image_url, ''), COALESCE(color, '') FROM icons`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var icons []iconRecord
	for rows.Next() {
		var id, name, icon, imageURL, color string
		if err := rows.Scan(&id, &name, &icon, &imageURL, &color); err != nil {
			return nil, err
		}
		lowerName := strings.ToLower(name)
		lowerID := strings.ToLower(id)
		normalized := strings.ReplaceAll(lowerName, " ", "")
		normalized = strings.ReplaceAll(normalized, "-", "")
		normalized = strings.ReplaceAll(normalized, "_", "")
		icons = append(icons, iconRecord{
			Name:       lowerName,
			ID:         lowerID,
			Normalized: normalized,
			Icon:       icon,
			ImageURL:   imageURL,
			Color:      color,
			HasImage:   imageURL != "",
		})
	}
	return icons, rows.Err()
}

// bestMatch returns the icon preferring those with image_url (dashboard SVGs)
func bestMatch(candidates []iconRecord) (IconMatch, bool) {
	if len(candidates) == 0 {
		return IconMatch{}, false
	}
	// Prefer icons with image_url
	for _, c := range candidates {
		if c.HasImage {
			return IconMatch{Icon: c.Icon, ImageURL: c.ImageURL, Color: c.Color}, true
		}
	}
	c := candidates[0]
	if c.Icon != "" || c.ImageURL != "" {
		return IconMatch{Icon: c.Icon, ImageURL: c.ImageURL, Color: c.Color}, true
	}
	return IconMatch{}, false
}

// applyIconMatching matches icons for the tiles of the given (v3) dashboards.
// Pre-loads all icons once to avoid N+1 database queries.
func (r *Router) applyIconMatching(dashboards []configdoc.Obj) (int, error) {
	icons, err := r.loadAllIcons()
	if err != nil {
		slog.Error("failed to load icons for matching", "component", "icons", "error", err)
		return 0, err
	}
	list := make([]any, len(dashboards))
	for i, d := range dashboards {
		list[i] = d
	}
	idx := newIconIndex(icons)
	matchCount := 0
	configdoc.Walk(configdoc.Obj{"dashboards": list}, func(_, _ configdoc.Obj, _ []configdoc.Obj, entry configdoc.Obj) bool {
		// Only tiles that open something: a note is drawn with no icon unless one is chosen for it
		// (Entry.svelte noteIcon), so it never gets one by its heading's words.
		if entry["kind"] != "tile" || entry["type"] == "note" {
			return true
		}
		// Skip tiles that already have a non-plain icon.
		existingIcon, _ := entry["icon"].(string)
		existingIconUrl, _ := entry["iconUrl"].(string)
		if existingIconUrl != "" || (existingIcon != "" && existingIcon != "mdi:application" && existingIcon != "mdi:link" && !strings.HasPrefix(existingIcon, "mdi:help")) {
			return true
		}
		name, _ := entry["name"].(string)
		if match, found := idx.match(name); found {
			// Prefer image_url (local SVG) over iconify icon
			if match.ImageURL != "" {
				entry["iconUrl"] = match.ImageURL
				entry["icon"] = "" // Clear iconify reference
			} else if match.Icon != "" {
				entry["icon"] = match.Icon
			}
			matchCount++
		}
		return true
	})
	return matchCount, nil
}

const importUnreadableMsg = "HOPS couldn't read your current dashboards, so nothing was imported (nothing was overwritten). " + plainerr.ReloadAgain

// decodeEnvelopeConfig decodes a v3 export envelope (JSON or YAML) and
// returns its "config" object.
func decodeEnvelopeConfig(data []byte) (configdoc.Obj, error) {
	var env struct {
		Config configdoc.Obj `json:"config"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		var generic interface{}
		if yerr := yaml.Unmarshal(data, &generic); yerr != nil {
			return nil, fmt.Errorf("could not parse the export file: %w", yerr)
		}
		// Task 144 review I8: the decoded YAML is used as it is (numbers made float64, as JSON
		// reads them), never written out as JSON and read back: that copied the whole file twice,
		// and json.Marshal wrote each '<', '>' and '&' as 6 bytes, so a 38 MB file of them cost
		// about 1 GB. Anything the direct way can't be sure reads exactly as JSON would (another
		// spelling of "config", a value JSON has no form for) takes the round trip, without HTML
		// escaping, so it is read (or refused) exactly as before.
		if cfg, ok, err := yamlEnvelopeConfig(generic); ok {
			return cfg, err
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if jerr := enc.Encode(generic); jerr != nil {
			return nil, fmt.Errorf("could not read the export file: %w", jerr)
		}
		generic = nil
		env.Config = nil
		if jerr := json.Unmarshal(b.Bytes(), &env); jerr != nil {
			return nil, fmt.Errorf("could not read the export file: %w", jerr)
		}
	}
	if env.Config == nil {
		return nil, fmt.Errorf("the export file has no \"config\" object")
	}
	return env.Config, nil
}

// yamlEnvelopeConfig is a decoded YAML export's "config" object, made what a JSON round trip makes
// of it in place (ints become float64), with ok false when that can't be done exactly: the top
// level isn't a map, "config" is missing, spelled another way (JSON's key match ignores case) or
// not an object, or a value has no exact JSON form (NaN, an infinity, a map with keys that aren't
// strings, text that isn't UTF-8). decodeEnvelopeConfig then takes the round trip.
func yamlEnvelopeConfig(generic any) (configdoc.Obj, bool, error) {
	top, isMap := generic.(map[string]any)
	if !isMap {
		return nil, false, nil
	}
	for k := range top {
		if k != "config" && strings.EqualFold(k, "config") {
			return nil, false, nil
		}
	}
	v, present := top["config"]
	if !present {
		return nil, false, nil
	}
	// The whole file, not only "config": the round trip refuses a file with any value JSON can't
	// write, so this does too (by leaving it to the round trip).
	if !asJSONValues(top) {
		return nil, false, nil
	}
	if v == nil {
		return nil, true, fmt.Errorf("the export file has no \"config\" object")
	}
	cfg, isObj := top["config"].(map[string]any)
	if !isObj {
		return nil, false, nil
	}
	return cfg, true, nil
}

// asJSONValues turns, in place, the ints yaml.v3 decodes into the float64 JSON reads; false when a
// value has no exact JSON form (the map may then be partly converted: the caller re-reads it).
func asJSONValues(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			if !utf8.ValidString(k) {
				return false
			}
			n, ok := jsonNumber(c)
			if !ok {
				return false
			}
			if n != nil {
				x[k] = *n
			} else if !asJSONValues(c) {
				return false
			}
		}
	case []any:
		for i, c := range x {
			n, ok := jsonNumber(c)
			if !ok {
				return false
			}
			if n != nil {
				x[i] = *n
			} else if !asJSONValues(c) {
				return false
			}
		}
	case nil, bool:
	case string:
		return utf8.ValidString(x)
	default:
		return false
	}
	return true
}

// jsonNumber is a YAML number as the float64 JSON reads it (nil, true for a value that isn't a
// number), or false for one JSON can't write (NaN, an infinity).
func jsonNumber(v any) (*float64, bool) {
	var f float64
	switch x := v.(type) {
	case int:
		f = float64(x)
	case int64:
		f = float64(x)
	case uint64:
		f = float64(x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, false
		}
		f = x
	default:
		return nil, true
	}
	return &f, true
}

// collectIDs returns every node id (dashboards, tabs, folders, tiles) in doc.
func collectIDs(doc configdoc.Obj) map[string]bool {
	used := map[string]bool{}
	note := func(o configdoc.Obj) {
		if id, ok := o["id"].(string); ok && id != "" {
			used[id] = true
		}
	}
	for _, d := range storedDashboards(doc) {
		note(d)
		tabs, _ := d["tabs"].([]any)
		for _, t := range tabs {
			if tm, ok := t.(configdoc.Obj); ok {
				note(tm)
			}
		}
	}
	configdoc.Walk(doc, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		note(n)
		return true
	})
	return used
}

// makeIDsUnique renames, with a numeric suffix, every id in dashboard d that is
// already in used (or repeats within d), and records all of d's ids in used.
// Ids are unique across the whole document, so a re-import must not collide.
// It returns how many ids it renamed.
func makeIDsUnique(d configdoc.Obj, used map[string]bool) int {
	renamed := 0
	uniq := func(o configdoc.Obj) {
		id, ok := o["id"].(string)
		if !ok || id == "" {
			return // the final structural check reports it
		}
		cand := id
		for n := 1; used[cand]; n++ {
			cand = fmt.Sprintf("%s-%d", id, n)
		}
		if cand != id {
			renamed++
		}
		o["id"] = cand
		used[cand] = true
	}
	uniq(d)
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		if tm, ok := t.(configdoc.Obj); ok {
			uniq(tm)
		}
	}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		uniq(n)
		return true
	})
	return renamed
}

// verifyProblems flattens a *VerifyError into one line.
func verifyProblems(err error) string {
	var ve *configdoc.VerifyError
	if errors.As(err, &ve) {
		return strings.Join(ve.Problems, "; ")
	}
	return err.Error()
}

// factoryResetSampleRefusal is Factory reset's refusal when the built-in Sample fails HOPS's own check.
// It asks for a report with where the cause is (review R24-4): checkSample logged it.
const factoryResetSampleRefusal = "Factory reset didn't run (nothing was changed): HOPS's starting Sample dashboard is damaged in this version. Please report it" + plainerr.ReportWithLogs + "."

// Test seam (tenet 2: nil, and doing nothing, unless a test sets it): importMigrationCheckForTest stands in for HOPS's
// own check of a HOPS 2 dashboard's conversion at import (VerifyMigrationFull), so a test can make it fail.
var importMigrationCheckForTest func(before, after configdoc.Obj) error

// mergeCheckRefusal is the import's refusal when every dashboard, with the imported ones added, fails HOPS's own check:
// each dashboard passed on its own, so this is a fault in HOPS. The problems (ids, places) go to the log (review 3.6c
// list r17, R17-2; R29, R4).
func mergeCheckRefusal(err error) *apiError {
	slog.Warn("import refused: the dashboards with these added fail HOPS's own check", "component", "import", "problems", verifyProblems(err))
	return newAPIError(http.StatusBadRequest, "Not imported: HOPS's own check of your dashboards with these added found something HOPS can't put right. This is a fault in HOPS, not in your file: please report it in "+plainerr.ReportWhere+". "+plainerr.LogsHaveReason+". Nothing was imported.")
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

// handleImportConfig imports configuration from YAML/JSON (supports HOPS v2
// and v3 exports, Homer, Dashy and Heimdall). Imported dashboards are appended
// to the stored v3 document in one transaction.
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

	// Depth and size caps (and YAML alias bombs) first, with the reason. The file is read once here: the format
	// detection and the Homer and Dashy converters decode from that read (review 3.6c list r16, R16-5).
	importFile, err := converters.ReadImport(fileData)
	if err != nil {
		slog.Warn("import refused: document limits", "component", "import", "error", err)
		writeJSONError(w, tooBigRefusal(err), http.StatusBadRequest)
		return
	}

	// Detect the format
	format, err := importFile.Format()
	if err != nil {
		slog.Warn("import: format detection failed", "component", "import", "error", err)
		// Say what is wrong when it is known: an empty file, an export of
		// another HOPS export version, or JSON that is cut off or broken.
		if why := unreadableFileProblem(fileData); why != "" {
			writeJSONError(w, "Not imported: "+why, http.StatusBadRequest)
			return
		}
		// Not readable at all, PowerShell lines around it, read but not a dashboard file, or empty:
		// each says so plainly.
		var fe *converters.FormatError
		if errors.As(err, &fe) {
			writeJSONError(w, "Not imported: "+fe.Error()+" Nothing was imported.", http.StatusBadRequest)
			return
		}
		writeJSONError(w, "HOPS can't tell what kind of file this is. Choose a HOPS export, or a Homer, Dashy or Heimdall file. Nothing was imported.", http.StatusBadRequest)
		return
	}

	var importedConfig configdoc.Obj // top level of the imported data (theme, settings, assets)
	var notCarried []string          // what another dashboard's file had that HOPS couldn't bring in (Check these)
	// What another dashboard's file had that HOPS didn't bring in and that needs nothing from the admin, as its converter
	// flagged it where it worded the note (under Nothing to do; review 3.6c list r15, R15-1).
	var notCarriedNothing []string
	var convNotes []converters.Note

	if format == "hops-v3" {
		if why := exportTypeProblem(fileData); why != "" {
			writeJSONError(w, "Not imported: "+why, http.StatusBadRequest)
			return
		}
		importedConfig, err = decodeEnvelopeConfig(fileData)
		if err != nil {
			slog.Warn("import: v3 export unreadable", "component", "import", "error", err)
			writeJSONError(w, "This HOPS export can't be imported: it is damaged or incomplete. Export it again and import the new file. Nothing was imported.", http.StatusBadRequest)
			return
		}
	} else {
		var configJSON []byte
		switch format {
		case "hops":
			configJSON = fileData
		case "homer":
			configJSON, convNotes, err = importFile.Homer()
			if err != nil {
				slog.Warn("import: Homer conversion failed", "component", "import", "error", err)
				if fe := (*converters.FormatError)(nil); errors.As(err, &fe) {
					writeJSONError(w, "Not imported: "+fe.Error()+" Nothing was imported.", http.StatusBadRequest)
					return
				}
				if errors.Is(err, converters.ErrImportTooLarge) {
					writeJSONError(w, tooBigRefusal(err), http.StatusBadRequest)
					return
				}
				writeJSONError(w, "This Homer file couldn't be read: it may be damaged, or not Homer's config.yml. Nothing was imported.", http.StatusBadRequest)
				return
			}
		case "dashy":
			configJSON, convNotes, err = importFile.Dashy()
			if err != nil {
				slog.Warn("import: Dashy conversion failed", "component", "import", "error", err)
				if fe := (*converters.FormatError)(nil); errors.As(err, &fe) {
					writeJSONError(w, "Not imported: "+fe.Error()+" Nothing was imported.", http.StatusBadRequest)
					return
				}
				if errors.Is(err, converters.ErrImportTooLarge) {
					writeJSONError(w, tooBigRefusal(err), http.StatusBadRequest)
					return
				}
				writeJSONError(w, "This Dashy file couldn't be read: it may be damaged, or not Dashy's conf.yml. Nothing was imported.", http.StatusBadRequest)
				return
			}
		case "heimdall-sqlite":
			configJSON, convNotes, err = converters.ConvertFromHeimdallSQLite(fileData)
			if err != nil {
				slog.Warn("import: Heimdall database unreadable", "component", "import", "error", err)
				if errors.Is(err, converters.ErrImportTooLarge) {
					writeJSONError(w, tooBigRefusal(err), http.StatusBadRequest)
					return
				}
				writeJSONError(w, "Not imported: "+heimdallDatabaseProblem(err)+" Nothing was imported.", http.StatusBadRequest)
				return
			}
		case "heimdall":
			configJSON, convNotes, err = converters.ConvertFromHeimdall(fileData)
			if err != nil {
				slog.Warn("import: Heimdall conversion failed", "component", "import", "error", err)
				if fe := (*converters.FormatError)(nil); errors.As(err, &fe) {
					writeJSONError(w, "Not imported: "+fe.Error()+" Nothing was imported.", http.StatusBadRequest)
					return
				}
				if errors.Is(err, converters.ErrImportTooLarge) {
					writeJSONError(w, tooBigRefusal(err), http.StatusBadRequest)
					return
				}
				writeJSONError(w, "This Heimdall file couldn't be read: it may be damaged, or not Heimdall's export file. Nothing was imported.", http.StatusBadRequest)
				return
			}
		default:
			writeJSONError(w, "HOPS can't import this kind of file. Choose a HOPS export, or a Homer, Dashy or Heimdall file. Nothing was imported.", http.StatusBadRequest)
			return
		}
		notCarried, notCarriedNothing = splitConverterNotes(convNotes)
		if err := json.Unmarshal(configJSON, &importedConfig); err != nil {
			slog.Warn("import: converted file unreadable", "component", "import", "format", format, "error", err)
			writeJSONError(w, plainFailureNext("The file was read, but HOPS couldn't turn it into dashboards. Nothing was imported", err, plainerr.TryAgain), http.StatusBadRequest)
			return
		}
	}

	// HOPS 2's app-wide settings have no HOPS 3 equivalent: each one that is
	// not at its default is listed with the things not carried over.
	// The preview words them before any choice; the import words them again once the choices are made (v2Lines).
	v2Globals := configdoc.V2GlobalsNotCarried(importedConfig)
	// HOPS 2's settings are kept apart by what they are: worded again once the admin's choices are known (review 3.6c
	// list r4, R4-9).
	// The preview lists those that need something first and those that need nothing last, ordered by need as the
	// result is (review 3.6c list r11, R11-3).
	v2Lines, v2NothingLines := v2GlobalLinesByNeed(v2Globals, store.V2SettingsFrom{Imported: true})

	rawDashboards, ok := importedConfig["dashboards"].([]interface{})
	if !ok {
		writeJSONError(w, noDashboardsRefusal, http.StatusBadRequest)
		return
	}

	// A v3 export is imported in this build's layout form. A 3.0/3.1 export
	// (layoutVersion 2) is upgraded dashboard by dashboard below, before any
	// other check: the checks are this build's, and 3.1 could hold what they
	// refuse (several open sibling folders inside a folder, a folder with no
	// display), which the upgrade closes. Any other layoutVersion (a newer
	// HOPS's, or none: a pre-release export) is refused, naming both.
	upgradeLayout := false
	if format == "hops-v3" {
		n, ok := configdoc.LayoutVersionOf(importedConfig)
		if ok && n > configdoc.LayoutVersion {
			writeJSONError(w, fmt.Sprintf("Not imported: this export was made by a newer HOPS. Update HOPS, then import it again (the file is at layout version %d; this HOPS reads layout version %d).", n, configdoc.LayoutVersion), http.StatusBadRequest)
			return
		}
		upgradeLayout = ok && n == configdoc.UpgradesFromLayoutVersion
		if lerr := configdoc.CheckLayoutVersion(importedConfig); lerr != nil && !upgradeLayout {
			writeJSONError(w, "Not imported: this HOPS export is from a version this HOPS can't read ("+lerr.Error()+"). Import an export made by this HOPS version, or by HOPS 2, instead.", http.StatusBadRequest)
			return
		}
	}

	// Bring every imported dashboard to the v3 shape.
	var imported []configdoc.Obj
	var sizeChanges []importedSizes   // tiles whose unknown size became Medium
	var grownFolders []importedGrowth // folders stored below their minimum, enlarged (never silent)
	// Per imported dashboard, the fields HOPS doesn't recognise: imported as
	// they are (nothing is dropped), but named in the preview and the result.
	var unknown [][]configdoc.UnknownField
	// Tiles (and away addresses) left out because HOPS can't open their address (Task 151).
	var badTiles, badAway []addressLeftOut
	// A HOPS file (its ids and keys are the file's own), not one converted from another dashboard.
	ownFile := format == "hops" || format == "hops-v3"
	for i, raw := range rawDashboards {
		d, ok := raw.(configdoc.Obj)
		if !ok {
			// Never a partial import: one bad entry refuses the whole file.
			writeJSONError(w, fmt.Sprintf("Not imported: the file's dashboard number %d isn't a dashboard. Nothing was imported.", i+1), http.StatusBadRequest)
			return
		}
		// An index entry is never content, in any format: the converters keep
		// keys they don't know, and stored it would be served as a dashboard.
		if _, has := d["partial"]; has {
			msg := "Not imported: a dashboard in this file is incomplete (only its place in the list was saved). Export it again from Settings › Dashboards."
			if n, _ := d["name"].(string); strings.TrimSpace(n) != "" {
				msg = fmt.Sprintf("Not imported: %q is incomplete in this file (only its name was saved). Export it again from Settings › Dashboards.", n)
			}
			writeJSONError(w, msg, http.StatusBadRequest)
			return
		}
		if p, ok := d["path"].(string); ok {
			// A reserved first segment is not refused on import: the dashboard is moved to the
			// next free path when it is merged, and the result says so.
			if why := dashboardPathProblem(p); why != "" && !reservedPath(p) {
				writeJSONError(w, fmt.Sprintf("Not imported: the dashboard %q has an address HOPS can't use: %s", dashboardLabel(d), why), http.StatusBadRequest)
				return
			}
		}
		if format == "hops-v3" {
			// Size limits first, as a save does, so a huge tree is refused before it is walked.
			if msg := configdoc.BoundsProblem(d); msg != "" {
				writeJSONError(w, fmt.Sprintf("Not imported: the dashboard %q: %s", dashboardLabel(d), msg), http.StatusBadRequest)
				return
			}
			// A 3.0/3.1 dashboard is then converted exactly to this build's
			// layout (every tab placement doubled, folders inside folders
			// closed), and the result checked against the original.
			if upgradeLayout {
				up, uerr := configdoc.UpgradeDashboardLayout(d)
				if uerr == nil {
					uerr = configdoc.VerifyLayoutUpgrade(
						configdoc.Obj{configdoc.LayoutVersionKey: configdoc.UpgradesFromLayoutVersion, "dashboards": []any{d}},
						configdoc.Obj{configdoc.LayoutVersionKey: configdoc.LayoutVersion, "dashboards": []any{up}},
					)
				}
				if uerr != nil {
					writeJSONError(w, fmt.Sprintf("Not imported: the dashboard %q couldn't be brought up to date for this HOPS: %s. Nothing was imported.", dashboardLabel(d), importCheckProblem(dashboardLabel(d), uerr, true)), http.StatusBadRequest)
					return
				}
				d = up
			}
			// Response-only keys (e.g. the computed `display`) are never
			// dashboard content: drop them, as a PUT does.
			for k := range transientDashboardKeys {
				delete(d, k)
			}
			// New to this install: revision restarts at 1; settings are kept.
			d["revision"] = 1
			// A tile whose address HOPS can't open is left out on its own and listed; an away
			// address HOPS can't open is left out of its tile.
			bt, ba, left := leaveOutBadTilesV3(d)
			if msg := noTileLeft(dashboardLabel(d), bt, left); msg != "" {
				writeJSONError(w, msg, http.StatusBadRequest)
				return
			}
			badTiles, badAway = append(badTiles, bt...), append(badAway, ba...)
			// A folder stored below its minimum is enlarged (neighbours pushed
			// aside) and listed in the result, never imported squashed.
			if g := configdoc.GrowFolderMinimums(d); len(g) > 0 {
				grownFolders = append(grownFolders, importedGrowth{dash: d, grown: g})
			}
			if verr := configdoc.VerifyImportedDashboard(d); verr != nil {
				writeJSONError(w, fmt.Sprintf("Not imported: the dashboard %q is damaged in this file: %s. Nothing was imported.", dashboardLabel(d), importCheckProblem(dashboardLabel(d), verr, ownFile)), http.StatusBadRequest)
				return
			}
			imported = append(imported, d)
			unknown = append(unknown, configdoc.UnknownFields(d))
			continue
		}
		// A tile whose address HOPS can't open is left out on its own and listed (a converter has
		// already done this for its own items).
		bt, ba, left := leaveOutBadTilesV2(d)
		if msg := noTileLeft(dashboardLabel(d), bt, left); msg != "" {
			writeJSONError(w, msg, http.StatusBadRequest)
			return
		}
		badTiles, badAway = append(badTiles, bt...), append(badAway, ba...)
		v3, sizes, err := configdoc.ConvertDashboardV2Full(d)
		if err != nil {
			writeJSONError(w, fmt.Sprintf("Not imported: the dashboard %q couldn't be brought into HOPS: %s. Nothing was imported.", dashboardLabel(d), importCheckProblem(dashboardLabel(d), err, ownFile)), http.StatusBadRequest)
			return
		}
		if g := configdoc.GrowFolderMinimums(v3); len(g) > 0 { // the converter's backstop
			grownFolders = append(grownFolders, importedGrowth{dash: v3, grown: g})
		}
		// The converter ends with the layout upgrade (UpgradeLayout), so its
		// output is in this build's layout form and is checked as part of a
		// marked document.
		// A tile size HOPS does not recognise became Medium: the
		// verifier accepts exactly those reported changes.
		before := configdoc.Obj{"dashboards": []any{d}}
		after := configdoc.Obj{"schemaVersion": configdoc.SchemaVersion, configdoc.LayoutVersionKey: configdoc.LayoutVersion, "dashboards": []any{v3}}
		var verr error
		if importMigrationCheckForTest != nil {
			verr = importMigrationCheckForTest(before, after)
		} else {
			verr = configdoc.VerifyMigrationFull(before, after, nil, sizes)
		}
		if verr != nil {
			// HOPS's own conversion failed its check: HOPS's fault, never the file's (review 3.6c list r18, R18-5).
			writeJSONError(w, fmt.Sprintf("Not imported: the dashboard %q didn't come through unchanged: %s. Nothing was imported.", dashboardLabel(d), importCheckProblem(dashboardLabel(d), verr, false)), http.StatusBadRequest)
			return
		}
		imported = append(imported, v3)
		// The converters keep keys they don't know: those are named too.
		unknown = append(unknown, configdoc.UnknownFields(v3))
		if len(sizes) > 0 {
			// Where each tile is, found now, before the merge may give a tile a new id.
			sizeChanges = append(sizeChanges, importedSizes{dash: v3, changes: sizes, places: tilePlaces(v3)})
		}
	}
	notCarried = append(notCarried, addressLines(badTiles, badAway, len(rawDashboards))...)
	// Task 166: every import's ONE shared step: no password or key in any address, no icon name from a
	// set HOPS doesn't include; each place listed by name. Before the preview, and before any copy.
	notCarried = append(notCarried, cleanImported(imported).lines(len(imported))...)
	// A dashboard the editor could never save (too deep, too many items or
	// tabs) is refused now, not after the user has started editing it. The
	// v3 ones were checked above; this covers the converted formats.
	for _, d := range imported {
		if msg := configdoc.BoundsProblem(d); msg != "" {
			writeJSONError(w, fmt.Sprintf("Not imported: the dashboard %q: %s", dashboardLabel(d), msg), http.StatusBadRequest)
			return
		}
		// The name limits of a save too.
		if ne := nameBoundsError(d); ne != nil {
			writeJSONError(w, fmt.Sprintf("Not imported: the dashboard %q: %s. Nothing was imported.", dashboardLabel(d), ne.Error()), http.StatusBadRequest)
			return
		}
		if de := descriptionBoundsError(d, nil); de != nil {
			writeJSONError(w, fmt.Sprintf("Not imported: the dashboard %q: %s. Nothing was imported.", dashboardLabel(d), de.Error()), http.StatusBadRequest)
			return
		}
		// An outside picture, in any form, is never a refusal here: the import copies it in once or
		// removes and lists it (Task 195).
		outside := newOutsideFound()
		findOutsideInDoc(configdoc.Obj{"dashboards": []any{d}}, outside)
		kept := map[string]bool{}
		for u := range outside.Icons {
			kept[u] = true
		}
		if ie := iconURLBoundsError(d, kept); ie != nil {
			writeJSONError(w, fmt.Sprintf("Not imported: the dashboard %q: %s. Nothing was imported.", dashboardLabel(d), ie.Error()), http.StatusBadRequest)
			return
		}
	}
	if len(imported) == 0 {
		writeJSONError(w, noDashboardsRefusal, http.StatusBadRequest)
		return
	}

	// preview=true checks the file and lists its dashboards, each with the
	// stored one of the same name if any, and writes nothing: the admin then
	// chooses per dashboard and imports with those choices.
	if req.FormValue("preview") == "true" {
		cur, lerr := configdoc.Load(r.db)
		if lerr != nil {
			slog.Error("import preview: stored config unreadable", "component", "import", "error", lerr)
			writeJSONError(w, importUnreadableMsg, http.StatusInternalServerError)
			return
		}
		rows := importRows(cur, imported)
		for i := range rows {
			rows[i].UnknownFields = unknownFieldsText(unknown[i], false)
		}
		previewAddresses(cur, imported, rows)
		// What the import will copy into HOPS from other sites (Task 155 fix round 1, I3): said now,
		// so a slower import is expected.
		copyBg, copyIcons := importOutsideCounts(imported)
		for i := range rows {
			if i < len(imported) {
				rows[i].CopyBackgrounds, rows[i].CopyIcons = importOutsideCounts(imported[i : i+1])
			}
		}
		// The dry run: the same reading, conversion and checks as the import above, and the same
		// counts (countImport), with nothing written.
		writeJSON(w, map[string]interface{}{
			"preview":    true,
			"kind":       importKinds[format],
			"counts":     countImport(imported),
			"dashboards": rows,
			"notCarried": importLines{v2: v2Lines, other: notCarried, pictures: r.picturesTheFileLacks(importedConfig, imported).lines(), nothing: notCarriedNothing, v2Nothing: v2NothingLines}.preview(),
			"copyIn":     map[string]int{"backgrounds": copyBg, "icons": copyIcons},
		})
		return
	}
	choices, ce := parseImportChoices(req.FormValue("choices"), len(imported))
	if ce != nil {
		writeAPIError(w, ce)
		return
	}
	var targets []string
	if choices != nil {
		if targets, ce = parseImportTargets(req.FormValue("targets"), len(imported)); ce != nil {
			writeAPIError(w, ce)
			return
		}
	}
	if choices != nil {
		allSkipped := true
		for _, c := range choices {
			allSkipped = allSkipped && c == importSkip
		}
		if allSkipped {
			sum := newImportSummary()
			for _, d := range imported {
				sum.Skipped = append(sum.Skipped, dashboardLabel(d))
			}
			writeJSON(w, map[string]interface{}{
				"success": true, "imported": 0, "summary": sum,
				"message": "Nothing was imported: every dashboard was skipped.",
			})
			return
		}
	}

	// Every refusal the choices can bring is checked before the pre-import
	// backup, so a refused import takes none (and rotates none away). The write
	// checks again against the document as it is then.
	if choices != nil {
		cur, lerr := configdoc.Load(r.db)
		if lerr != nil {
			slog.Error("import: stored config unreadable", "component", "import", "error", lerr)
			writeJSONError(w, importUnreadableMsg, http.StatusInternalServerError)
			return
		}
		if _, _, ae := checkImportChoices(cur, imported, choices, targets); ae != nil {
			writeAPIError(w, ae)
			return
		}
	}

	warning := r.preUpdateBackup()

	// Counted as the file brought them in (before matching by name), as the preview counts them;
	// a skipped dashboard isn't imported, so it isn't counted.
	var notSkipped []configdoc.Obj
	for i, d := range imported {
		if choices == nil || choices[i] != importSkip {
			notSkipped = append(notSkipped, d)
		}
	}
	counts := countImport(notSkipped)
	var iconMatchCount, assetsRestored int
	var iconErr error
	// Icon matching only touches the imported dashboards: it runs first (it reads the icons table
	// through r.db, holding no lock), so the pass below sees every icon a tile will have (Task 195, G2).
	if autoMatchIcons {
		iconMatchCount, iconErr = r.applyIconMatching(imported)
		slog.Info("icon matching complete", "component", "import", "matched", iconMatchCount, "error", iconErr)
	}
	// Task 195: each picture at an outside address in the dashboards actually imported (never a skipped
	// one's) is copied in ONCE or removed from them, before they are saved, within the time the reply
	// allows, and before iconFilesMu is taken below (fetching never holds it). Each removed one is a line
	// of the result and a row of the import's record; copies made are removed again if it isn't saved.
	var toCopy []configdoc.Obj
	for i, d := range imported {
		if choices == nil || choices[i] != importSkip {
			toCopy = append(toCopy, d)
		}
	}
	pics := r.importOutsidePictures(req.Context(), toCopy, r.copyReplyBudget())
	notCarried = append(notCarried, pics.lines...)
	var importResp map[string]interface{} // the answer, completed once the import has committed
	// The files the import writes into the data folder, and whether it
	// committed: a rolled-back import removes them again. iconFilesMu is held
	// throughout, so adoption never sees them before the import decides.
	var assetsWritten []string
	committed := false
	defer func() {
		if !committed {
			// The import wasn't saved: its copies go again; any that can't is said (F3), never only logged.
			if left := r.undoCopies(pics.copy); left != "" {
				r.addPictureNote("import-copies-left-", "An import wasn't saved, so HOPS removed the pictures it had copied in for it. "+left)
			}
		}
	}()
	r.iconFilesMu.Lock()
	defer r.iconFilesMu.Unlock()
	defer func() {
		if committed {
			return
		}
		for _, p := range assetsWritten {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				// Left behind: an icon is adopted (named by its file) at the next start; logged here.
				slog.Warn("import: could not remove a picture written by an import that was not saved", "component", "import", "path", p, "error", err)
			} else {
				slog.Info("import: removed a picture written by an import that was not saved", "component", "import", "path", p)
			}
		}
	}()
	var pictures pictureLines   // what the import says about the file's pictures it couldn't add
	var names, namesAt []string // each dashboard added or replaced, and its address note (importedAt)
	// Icons that were Dashboard Icons web addresses now use HOPS's own copy (Task 157): matched too.
	iconMatchCount += pics.copy.builtIn

	var sizeItems []string
	var resized []string // the import's lines for the tiles made Medium, under You may want to look at
	var idRenames int
	var summary importSummary
	viewAt := v2DefaultViewAt(v2Globals, imported) // before the merge changes any path
	var carried []string                           // notCarried, with HOPS 2's settings worded after the choices
	var v2Nothing []string                         // HOPS 2's settings that need nothing (under Nothing to do)
	r.updateDocTx(w, func(err error) *apiError {
		idRenames = 0 // the merge callback may run again; start clean
		slog.Error("import: stored config unreadable", "component", "import", "error", err)
		return newAPIError(http.StatusInternalServerError, importUnreadableMsg)
	}, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		// Imported dashboards are in this build's layout form; never merge
		// them into a document that is not (start-up refuses one anyway).
		if lerr := configdoc.CheckLayoutVersion(stored); lerr != nil {
			slog.Error("import: stored config is not in this build's layout form", "component", "import", "error", lerr)
			return nil, nil, newAPIError(http.StatusInternalServerError, "Not imported: HOPS couldn't read your current dashboards (they are in a form this version of HOPS doesn't use), so nothing was mixed in. "+plainerr.ReloadAgain)
		}
		existing, _ := stored["dashboards"].([]any)
		existingPaths := map[string]bool{}
		for _, d := range existing {
			if dm, ok := d.(configdoc.Obj); ok {
				if p, ok := dm["path"].(string); ok {
					existingPaths[normPath(p)] = true // "x" and "/x" route alike
				}
			}
		}
		// With choices: they must still fit the stored names (a 409 when they
		// changed since the file was checked); Replace frees the replaced
		// dashboard's ids for its replacement and keeps its id, path and place.
		summary = newImportSummary()
		names, namesAt = nil, nil // the merge callback may run again; start clean
		rows := importRows(stored, imported)
		var keepNames map[int]string
		replaceAt := map[string]int{} // stored dashboard id -> its index in existing
		if choices != nil {
			var ae *apiError
			if rows, keepNames, ae = checkImportChoices(stored, imported, choices, targets); ae != nil {
				return nil, nil, ae
			}
			for i, c := range choices {
				if c == importReplace {
					replaceAt[rows[i].Clash.ID] = -1
				}
			}
			for i, e := range existing {
				if em, ok := e.(configdoc.Obj); ok {
					if id, _ := em["id"].(string); id != "" {
						if _, ok := replaceAt[id]; ok {
							replaceAt[id] = i
						}
					}
				}
			}
		}
		kept := make([]any, 0, len(existing))
		for _, e := range existing {
			em, _ := e.(configdoc.Obj)
			if id, _ := em["id"].(string); id != "" {
				if _, gone := replaceAt[id]; gone {
					continue
				}
			}
			kept = append(kept, e)
		}
		used := collectIDs(configdoc.Obj{"dashboards": kept})
		for id := range configdoc.ReservedDashboardIDs { // never import a dashboard onto a collection route
			used[id] = true
		}
		// A replaced dashboard's id stays reserved for its replacement, so an
		// Add earlier in the file can't take it.
		for id := range replaceAt {
			used[id] = true
		}

		// Append imported dashboards, renaming paths (and ids) if they conflict
		for i, d := range imported {
			choice := importAdd
			if choices != nil {
				choice = choices[i]
			}
			from := dashboardLabel(d) // its name in the file
			switch choice {
			case importSkip:
				summary.Skipped = append(summary.Skipped, dashboardLabel(d))
				continue
			case importReplace:
				target := storedDashboards(stored)[rows[i].Clash.ID]
				// Replacing a dashboard being edited elsewhere: refused.
				if le := r.editLeaseRefusal(rows[i].Clash.ID, target, leaseTokenOf(req)); le != nil {
					return nil, nil, le
				}
				rev, rerr := storedRevision(rows[i].Clash.ID, target)
				if rerr != nil {
					return nil, nil, rerr
				}
				targetID, _ := target["id"].(string)
				d["id"] = targetID
				d["path"] = target["path"]
				d["revision"] = rev + 1
				if o, has := target["order"]; has {
					d["order"] = o
				} else {
					delete(d, "order")
				}
				delete(used, targetID) // reserved above for exactly this dashboard
				idRenames += makeIDsUnique(d, used)
				at, found := replaceAt[rows[i].Clash.ID]
				if !found || at < 0 || at >= len(existing) { // checkChoices refuses this; never index outside
					return nil, nil, newAPIError(http.StatusConflict, fmt.Sprintf("Not imported: the stored dashboard %q to replace could not be found. Check the file again. Nothing was imported.", rows[i].Clash.Name))
				}
				existing[at] = d
				summary.Replaced = append(summary.Replaced, dashboardLabel(d))
				names, namesAt = append(names, dashboardLabel(d)), append(namesAt, "")
				continue
			case importKeep:
				d["name"] = keepNames[i] // checked for length with the choices
				if ae := freshIDs(d); ae != nil {
					return nil, nil, ae
				}
			}
			filePath, _ := d["path"].(string)
			// THE address an added dashboard gets (the preview says the same: importPathFor). When it isn't its own,
			// the result says where it is, in brackets after its one name (review 3.6c list r10, R10-1).
			pa := importPathFor(existingPaths, filePath)
			originalPath, path := filePath, pa.path
			at := ""
			if pa.freeOfPage != "" {
				// HOPS's own page: the next free address.
				originalPath = pa.freeOfPage
				d["path"] = pa.freeOfPage
				d["id"] = strings.TrimPrefix(pa.freeOfPage, "/")
				at = importedAt(pa.freeOfPage, pa.page, true)
			}
			if path != originalPath {
				at = importedAt(path, originalPath, false)
				d["path"] = path
				if choice != importKeep { // a Keep both copy already has a fresh id
					d["id"] = strings.TrimPrefix(path, "/")
				}
				// Without choices (an API caller), the name says it was imported;
				// with them, the admin chose and the name stays as the file has it.
				if name, ok := d["name"].(string); ok && choices == nil {
					d["name"] = fmt.Sprintf("%s (Imported)", name)
				}
			}
			existingPaths[normPath(path)] = true
			idRenames += makeIDsUnique(d, used)
			existing = append(existing, d)
			// Named as stored: after "(Imported)" is added, and a Keep both copy by its new name.
			names, namesAt = append(names, dashboardLabel(d)), append(namesAt, at)
			switch choice {
			case importAdd:
				summary.add(dashboardLabel(d), at)
			case importKeep:
				summary.keep(from, dashboardLabel(d), at)
			}
		}
		stored["dashboards"] = existing

		// Preserve theme and settings from existing config, or use imported if not present
		for _, k := range []string{"theme", "settings"} {
			if _, has := stored[k]; !has {
				if v, ok := importedConfig[k]; ok {
					stored[k] = v
				}
			}
		}
		delete(stored, "assets") // transport-only field

		// The merged document must be well-formed with document-wide unique ids.
		stored["schemaVersion"] = configdoc.SchemaVersion
		if err := configdoc.VerifyIDs(stored); err != nil {
			return nil, nil, mergeCheckRefusal(err)
		}

		// Restore embedded assets (icons, backgrounds) from import
		// Only the pictures of the dashboards imported; a skipped one's stay out.
		// Each picture that couldn't be added says where these dashboards, as stored, used it (review 3.6c list r11, R11-2).
		assetSource := importedConfig
		var importedNow []configdoc.Obj
		for i, d := range imported {
			if choices == nil || choices[i] != importSkip {
				importedNow = append(importedNow, d)
			}
		}
		if len(summary.Skipped) > 0 {
			assetSource = assetsOnlyFor(importedConfig, importedNow)
		}
		assetsRestored, pictures = r.restoreAssetsTracked(assetSource, importedNow, &assetsWritten)

		v2Check, v2NothingLines := v2ImportedLines(v2Globals, imported, viewAt, func(i int) bool {
			return choices != nil && choices[i] == importSkip
		})
		carried = importLines{v2: v2Lines, other: notCarried}.after(v2Check)
		v2Nothing = v2NothingLines
		// The message: the lead (what kind of file, and what it did with each dashboard, each name in double quotes,
		// said once, with its address in brackets when it isn't its own), what came in with them, then each group the
		// dialog lists, counted and naming its heading, in the box's order: Check these, You may want to look at, Nothing
		// to do (review 3.6c list r9, R9-1, R9-3, R9-4; r10, R10-1, R10-4, R10-6). The pictures added are said once the
		// import has committed, where both counts are known.
		lead := importFrom(format) + "added " + counted.Words(len(names), "dashboard", "dashboards") + ", " +
			strings.Join(quotedAt(names, namesAt), ", ")
		if choices != nil {
			line := summary.line()
			lead = importFrom(format) + strings.ToLower(line[:1]) + line[1:]
		}
		said := []string{lead}
		say := func(sentence string) {
			if sentence = strings.TrimPrefix(sentence, ". "); sentence != "" {
				said = append(said, sentence)
			}
		}
		say(broughtInWords(counts.FontAwesome))
		say(iconTilesWords(iconMatchCount))
		// Check these: what didn't come across, each listed once below; here only counted (review 3.6c list r9, R9-3), the
		// file's pictures as a whole each said by itself (r12, R12-3).
		for _, w := range pictures.leadWords() {
			say(w)
		}
		say(notCarriedWords(len(carried), len(v2Check)))
		// You may want to look at: the tiles made Medium, each a line in the upgrade list's words, named after the merge
		// so a renamed dashboard is named as stored (review 3.6c list r10, R10-5); the start-up notice keeps its items.
		sizeItems = nil
		resized = []string{}
		for _, ic := range sizeChanges {
			sizeItems = append(sizeItems, sizeNoteItems(withDashID(ic.changes, ic.dash), configdoc.Obj{"dashboards": []any{ic.dash}})...)
			for _, sc := range ic.changes {
				at := ic.places[sc.TileID]
				if at.name == "" {
					at.name, at.kind = sc.TileName, store.KindLink
				}
				resized = append(resized, tileSizeLine(dashboardLabel(ic.dash), at, sc.OldSize))
			}
		}
		if n := len(resized); n > 0 {
			say(tileSizesNoted(n))
		}
		// Each folder made bigger is said once: counted here, and its own line in the upgrade list's words under the result
		// (review 3.6c list r5, R5-4); named after the merge, so a renamed dashboard is named as stored.
		enlarged := []string{}
		for _, ig := range grownFolders {
			for _, g := range ig.grown {
				enlarged = append(enlarged, grownFolderLine(ig.dash, g))
			}
		}
		if n := len(enlarged); n > 0 {
			say(counted.Words(n, "folder was made bigger to fit what is in it", "folders were made bigger to fit what is in them") +
				"; " + listedBelow(n, groupLookAt))
		}
		if idRenames > 0 {
			// Nothing the admin sees changed, so nothing is said (R29: nothing about internals the reader never had).
			slog.Info("import: gave items new ids so they don't clash with the stored ones", "component", "import", "count", idRenames)
		}
		// Nothing to do: named after the merge, so a Keep both copy is named as stored; a skipped dashboard was not
		// imported, so its fields are not listed.
		unknownLines := []string{}
		for i, d := range imported {
			if choices != nil && choices[i] == importSkip {
				continue
			}
			if text := unknownFieldsText(unknown[i], true); text != "" {
				unknownLines = append(unknownLines, fmt.Sprintf("Dashboard %q: %s", dashboardLabel(d), text))
			}
		}
		if n := len(unknownLines); n > 0 {
			say(counted.Words(n, "dashboard has settings HOPS doesn't know, kept as they were",
				"dashboards have settings HOPS doesn't know, kept as they were") + "; " + listedBelow(n, groupNothingToDo))
		}
		say(v2NothingWords(len(v2Nothing)))
		say(notCarriedNothingWords(len(notCarriedNothing)))
		say(picturesUnusedWords(len(pictures.unused), pictures.held))
		assetsUnused := pictures.unused
		if assetsUnused == nil {
			assetsUnused = []string{}
		}
		resp := map[string]interface{}{
			"success":         true,
			"assetsFailed":    pictures.checkThese(),
			"assetsUnused":    assetsUnused,
			"message":         strings.Join(said, ". "),
			"imported":        len(names),
			"dashboards":      names,
			"foldersEnlarged": enlarged,
			"tilesResized":    resized,
			"iconsMatched":    iconMatchCount,
			"counts":          counts,
			"assetsRestored":  assetsRestored,
			"notCarried":      carried,
			"v2NothingToDo":   v2Nothing,
			// The other dashboard's notes that need nothing, under Nothing to do (review 3.6c list r15, R15-1).
			"notCarriedNothingToDo": nonNil(notCarriedNothing),
			"unknownFields":         unknownLines,
			"summary":               summary,
		}
		if iconErr != nil {
			// Said once, under Check these, in the page's plain words; the cause is in the log (applyIconMatching), never
			// in the answer (review 3.6c list r5, R5-1).
			resp["iconMatchFailed"] = true
		}
		if warning != "" {
			resp["warning"] = warning
		}
		importResp = resp
		return stored, resp, nil
	}, func(tx *sql.Tx) error {
		// The import's record of the pictures it copied in and removed, in the same write (Task 195).
		if len(pics.copy.rows) == 0 && pics.copy.copiedIcons+pics.copy.copiedBgs == 0 {
			return nil
		}
		if _, err := insertRemovedRecord(tx, time.Now().UTC(), eventImport, importFileName, pics.copy); err != nil {
			slog.Error("import: couldn't save the list of pictures it removed, so nothing was imported", "component", "import", "error", err)
			return plainAPIError(http.StatusInternalServerError, "Not imported: HOPS couldn't save the list of pictures it removed", err)
		}
		return nil
	}, func() {
		// Committed: the one-time notice lists these tiles until dismissed.
		r.sizeNotes.add(sizeItems...)
		r.armList(&r.sizeNotes) // kept until dismissed, across restarts
		// The icon files the import restored join the library (Uploads), named
		// after the tiles that use them; any that can't is an admin notice.
		committed = true
		// Only this import's own files are counted (another file adopted now
		// is still added, and logged).
		mine := map[string]bool{}
		backgrounds := 0
		for _, p := range assetsWritten {
			mine[filepath.Base(p)] = filepath.Base(filepath.Dir(p)) == "icons"
			if filepath.Base(filepath.Dir(p)) == "backgrounds" {
				backgrounds++
			}
		}
		added := 0
		for _, f := range r.adoptAndRecordLocked() {
			if mine[f] {
				added++
			}
		}
		if importResp != nil {
			importResp["iconsAdded"] = added
			// The pictures added from the file, said once, with where each kind is now (the UI's place words, frontend
			// iconManage UPLOADS_PLACE and BACKGROUND_UPLOADS_PLACE; review 3.6c list r10, R10-6).
			if w := picturesAddedWords(added, backgrounds); w != "" {
				importResp["message"] = fmt.Sprintf("%v. %s", importResp["message"], w)
			}
			if r.iconAdopt.any() {
				importResp["message"] = fmt.Sprintf("%v. Some icons from the file couldn't be added to Settings › Icons; "+
					"the notice at the top of the page says which and what to do", importResp["message"])
			}
			// One full stop, at the very end (review 3.6c list r9, R9-5).
			importResp["message"] = fmt.Sprint(importResp["message"]) + "."
		}
	})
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

// importedSizes pairs an imported dashboard with its normalised tile sizes.
type importedSizes struct {
	dash    configdoc.Obj
	changes []configdoc.SizeChange
	places  map[string]tilePlace // where each tile is, by its id in the file (tilePlaces)
}

// importedGrowth pairs an imported dashboard with the folders enlarged to
// their minimum on import.
type importedGrowth struct {
	dash  configdoc.Obj
	grown []configdoc.FolderGrowth
}

// withDashID returns changes with DashboardID set to dash's (current) id.
func withDashID(changes []configdoc.SizeChange, dash configdoc.Obj) []configdoc.SizeChange {
	id, _ := dash["id"].(string)
	out := make([]configdoc.SizeChange, len(changes))
	for i, c := range changes {
		c.DashboardID = id
		out[i] = c
	}
	return out
}

// handleIconActions routes icon CRUD operations based on HTTP method
func (r *Router) handleIconActions(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodPut:
		r.handleUpdateIcon(w, req)
	case http.MethodDelete:
		r.handleDeleteIcon(w, req)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleIconCategoryActions routes category CRUD operations based on HTTP method
func (r *Router) handleIconCategoryActions(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodPut:
		r.handleUpdateIconCategory(w, req)
	case http.MethodDelete:
		r.handleDeleteIconCategory(w, req)
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handleGetIconCategories returns all icon categories or creates a new one
func (r *Router) handleGetIconCategories(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	rows, err := r.db.Query(`
		SELECT id, name, icon, order_num, is_preset, created_at
		FROM icon_categories
		ORDER BY order_num ASC
		LIMIT 500
	`)
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load the icon categories", plainerr.ReloadAgain, err)
		return
	}
	defer rows.Close()

	categories := []map[string]interface{}{}
	for rows.Next() {
		var id, name, icon, createdAt string
		var orderNum int
		var isPreset bool

		if err := rows.Scan(&id, &name, &icon, &orderNum, &isPreset, &createdAt); err != nil {
			writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load the icon categories", plainerr.ReloadAgain, err)
			return
		}

		categories = append(categories, map[string]interface{}{
			"id":        id,
			"name":      name,
			"icon":      icon,
			"order":     orderNum,
			"isPreset":  isPreset,
			"createdAt": hopstime.SentText(createdAt),
		})
	}

	writeJSON(w, categories)
}

// handleGetIcons returns all icons, optionally filtered by category, or creates a new icon
func (r *Router) handleGetIcons(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	categoryID := req.URL.Query().Get("category")

	var rows *sql.Rows
	var err error

	if categoryID != "" {
		rows, err = r.db.Query(`
			SELECT id, name, icon, category_id, color, image_url, is_preset, created_at
			FROM icons
			WHERE category_id = ?
			ORDER BY name ASC
			LIMIT 10000
		`, categoryID)
	} else {
		rows, err = r.db.Query(`
			SELECT id, name, icon, category_id, color, image_url, is_preset, created_at
			FROM icons
			ORDER BY name ASC
			LIMIT 10000
		`)
	}

	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load the icons", plainerr.ReloadAgain, err)
		return
	}
	defer rows.Close()

	icons := []map[string]interface{}{}
	for rows.Next() {
		var id, name, icon, categoryID, createdAt string
		var color, imageURL sql.NullString
		var isPreset bool

		if err := rows.Scan(&id, &name, &icon, &categoryID, &color, &imageURL, &isPreset, &createdAt); err != nil {
			writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load the icons", plainerr.ReloadAgain, err)
			return
		}

		iconData := map[string]interface{}{
			"id":         id,
			"name":       name,
			"icon":       icon,
			"categoryId": categoryID,
			"isPreset":   isPreset,
			"createdAt":  hopstime.SentText(createdAt),
		}

		if color.Valid {
			iconData["color"] = color.String
		}

		if imageURL.Valid {
			iconData["imageUrl"] = imageURL.String
		}

		icons = append(icons, iconData)
	}

	writeJSON(w, icons)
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

// handleUploadBackground handles background image uploads
func (r *Router) handleUploadBackground(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Cap the upload at the upload.max_bytes_background admin setting; an
	// oversize file is refused naming the limit and its size.
	file, header, ok := r.readLimitedUpload(w, req, uploadBackground)
	if !ok {
		return
	}
	defer file.Close()

	// Get optional metadata from form
	name := req.FormValue("name")
	category := req.FormValue("category")
	if category == "" {
		category = uploadedBackgroundCategoryID // no category given: Uploads
	}

	// Validate file type
	contentType := header.Header.Get("Content-Type")
	ext, ok := backgroundTypes[contentType]
	if !ok {
		writeJSONError(w, "That file isn't a picture HOPS can use. Choose a JPEG, PNG, GIF or WebP picture.", http.StatusBadRequest)
		return
	}

	// Create backgrounds directory if it doesn't exist
	backgroundsDir := filepath.Join(r.config.DataDir, "backgrounds")
	if err := os.MkdirAll(backgroundsDir, 0755); err != nil { // #nosec G301 -- data dir for non-secret files (icons, backgrounds); HOPS is the only service user, accepted in triage
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't save the background", plainerr.TryAgain, err)
		return
	}

	// Generate unique filename
	randomBytes := make([]byte, 16)
	if _, err := rand.Read(randomBytes); err != nil {
		writeJSONError(w, "HOPS couldn't add that just now. Try again.", http.StatusInternalServerError)
		return
	}
	filename := hex.EncodeToString(randomBytes) + ext
	imageID := hex.EncodeToString(randomBytes)

	// Read the (size-capped) upload and check its header before it is kept:
	// a decompression bomb (a small file claiming huge dimensions) or a file
	// that isn't the image its type says is refused with the reason.
	fileData, err := io.ReadAll(file)
	if err != nil {
		writeJSONError(w, "HOPS couldn't read the uploaded file. Try again.", http.StatusInternalServerError)
		return
	}
	format, err := checkImageHeader(fileData)
	if err != nil {
		slog.Warn("background upload refused", "component", "backgrounds", "error", err)
		writeJSONError(w, "This background can't be used: "+err.Error()+".", http.StatusBadRequest)
		return
	}
	if !formatMatchesContentType(format, contentType) {
		writeJSONError(w, fmt.Sprintf("This background can't be used: it's really a %s but its name says %s. Rename it to .%s and try again.", strings.ToUpper(format), contentTypeWord(contentType), format), http.StatusBadRequest)
		return
	}

	// Use original filename as name if not provided
	if name == "" {
		name = strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename))
	}
	saved, status, words, err := r.storeBackground(backgroundsDir, imageID, filename, fileData, name, category)
	if status != 0 {
		if err != nil {
			writePlainErrorNext(w, status, words, plainerr.TryAgain, err)
		} else {
			writeJSONError(w, words, status)
		}
		return
	}
	writeJSON(w, map[string]interface{}{
		"success":  true,
		"id":       saved.ID,
		"url":      saved.URL,
		"name":     saved.Name,
		"category": saved.Category,
		"source":   "uploaded",
	})
}

// storeBackground writes a checked picture into the backgrounds folder and
// records it in Settings › Backgrounds (an upload and From address both end
// here). A refusal or failure returns its HTTP status and words (with the
// raw error for the log when it is a server fault); status 0 is success. A
// failed record removes the file again, so nothing is left half-done, and a
// category deleted meanwhile is refused (never a picture no list shows).
func (r *Router) storeBackground(dir, id, filename string, data []byte, name, category string) (BackgroundImage, int, string, error) {
	// Lock order: bgMu, then iconFilesMu, then a database transaction (backgrounds_web_copy.go).
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	return r.storeBackgroundLocked(dir, id, filename, data, name, category)
}

// storeBackgroundLocked is storeBackground for a caller that already holds
// r.bgMu (From address: its "already one of Your backgrounds" check and the
// store are one step, so two identical Adds never make two records).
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

// handleUploadIcon handles icon image uploads with automatic resizing
func (r *Router) handleUploadIcon(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Cap the upload at the upload.max_bytes_icon admin setting; an
	// oversize file is refused naming the limit and its size.
	file, header, ok := r.readLimitedUpload(w, req, uploadIcon)
	if !ok {
		return
	}
	defer file.Close()

	// Validate file type
	contentType := header.Header.Get("Content-Type")
	validTypes := map[string]bool{
		"image/jpeg":    true,
		"image/png":     true,
		"image/gif":     true,
		"image/webp":    true,
		"image/svg+xml": true,
	}

	if !validTypes[contentType] {
		writeJSONError(w, "That file isn't a picture HOPS can use. Choose a JPEG, PNG, GIF, WebP or SVG picture.", http.StatusBadRequest)
		return
	}

	// Every upload is registered as one of the user's icons in the same step
	// (so it is in Settings › Icons and the picker's "My uploads", with
	// "where used"): in the categoryId sent, else the built-in Uploads
	// category. Checked before the file is written, and the file is removed
	// again if the row can't be stored, so an upload is never left half-done.
	categoryID := req.FormValue("categoryId")
	if categoryID == "" {
		categoryID = database.UploadsCategoryID
	}
	ok, err := r.categoryExists(r.db, categoryID)
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't check the category", plainerr.ReloadAgain, err)
		return
	}
	if !ok {
		writeJSONError(w, "That category doesn't exist", http.StatusBadRequest)
		return
	}
	// The name: the one sent, else the file's name (without its extension),
	// else the tile's name (tileName, sent by an editor), else "Uploaded icon".
	raw := req.FormValue("name")
	if strings.TrimSpace(raw) == "" {
		raw = strings.TrimSuffix(filepath.Base(header.Filename), filepath.Ext(header.Filename))
		if strings.TrimSpace(raw) == "" || raw == "." || raw == "/" {
			raw = req.FormValue("tileName")
		}
		if utf8.RuneCountInString(raw) > maxIconNameLen {
			raw = string([]rune(raw)[:maxIconNameLen])
		}
		if strings.TrimSpace(raw) == "" {
			raw = "Uploaded icon"
		}
	}
	iconName, err := cleanDisplayName(raw, "The icon")
	if err != nil {
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}

	// The file and its row are written under iconFilesMu, so the start-up and
	// after-import adoption (icons_adopt.go) never sees the file without its row.
	r.iconFilesMu.Lock()
	defer r.iconFilesMu.Unlock()

	// Create icons directory if it doesn't exist
	iconsDir := filepath.Join(r.config.DataDir, "icons")
	if err := os.MkdirAll(iconsDir, 0755); err != nil { // #nosec G301 -- data dir for non-secret files (icons, backgrounds); HOPS is the only service user, accepted in triage
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't save the icon", plainerr.TryAgain, err)
		return
	}

	// Generate unique filename
	randomBytes := make([]byte, 16)
	if _, err := rand.Read(randomBytes); err != nil {
		writeJSONError(w, "HOPS couldn't add that just now. Try again.", http.StatusInternalServerError)
		return
	}
	iconID := hex.EncodeToString(randomBytes)

	// Read file into buffer
	fileData, err := io.ReadAll(file)
	if err != nil {
		writeJSONError(w, "HOPS couldn't read the uploaded file. Try again.", http.StatusInternalServerError)
		return
	}

	var filename string
	var destPath string

	// Handle SVG separately (no resizing needed)
	if contentType == "image/svg+xml" {
		filename = iconID + ".svg"
		destPath = filepath.Join(iconsDir, filename)
		if err := os.WriteFile(destPath, fileData, 0644); err != nil { // #nosec G306 -- non-secret public asset/metadata (icon, background, port hint); served to the browser anyway
			writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't save the file", plainerr.TryAgain, err)
			return
		}
	} else {
		// Check the header first: a decompression bomb (a small file
		// claiming huge dimensions) is refused before the full decode.
		if _, err := checkIconHeader(fileData); err != nil {
			slog.Warn("icon upload refused", "component", "icons", "error", err)
			writeJSONError(w, "This icon can't be used: "+err.Error()+".", http.StatusBadRequest)
			return
		}
		// Decode, resize to 128×128 and re-encode as PNG (one decode at a time).
		encoded, err := decodeIconPNG(fileData)
		if err != nil {
			slog.Warn("icon upload: image decode failed", "component", "icons", "error", err)
			writeJSONError(w, "This icon can't be used: HOPS couldn't read it as a picture. Use a JPEG, PNG, GIF, WebP or SVG file.", http.StatusBadRequest)
			return
		}

		// Save as PNG for best quality with transparency
		filename = iconID + ".png"
		destPath = filepath.Join(iconsDir, filename)
		if err := os.WriteFile(destPath, encoded, 0644); err != nil { // #nosec G306 -- non-secret public asset/metadata (icon, background, port hint); served to the browser anyway
			_ = os.Remove(destPath)
			writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't save the file", plainerr.TryAgain, err)
			return
		}
	}

	// Return the URL path for the uploaded icon
	urlPath := "/icons/" + filename

	if _, err := r.db.Exec(
		"INSERT INTO icons (id, name, icon, category_id, image_url, is_preset) VALUES (?, ?, '', ?, ?, 0)",
		iconID, iconName, categoryID, urlPath,
	); err != nil {
		if rerr := os.Remove(destPath); rerr != nil {
			slog.Warn("icon upload: could not remove the file after a failed save", "component", "icons", "path", destPath, "error", rerr)
		}
		writePlainError(w, http.StatusInternalServerError, "Couldn't add the icon to Your icons", err)
		return
	}
	writeJSON(w, map[string]interface{}{
		"success":    true,
		"id":         iconID,
		"url":        urlPath,
		"name":       iconName,
		"categoryId": categoryID,
	})
}

// resizeImage resizes an image to fit within maxWidth x maxHeight while preserving aspect ratio
func resizeImage(src image.Image, maxWidth, maxHeight int) image.Image {
	srcBounds := src.Bounds()
	srcWidth := srcBounds.Dx()
	srcHeight := srcBounds.Dy()

	// Calculate scale to fit within bounds
	scaleX := float64(maxWidth) / float64(srcWidth)
	scaleY := float64(maxHeight) / float64(srcHeight)
	scale := scaleX
	if scaleY < scaleX {
		scale = scaleY
	}

	// Don't upscale small images
	if scale > 1 {
		scale = 1
	}

	newWidth := int(float64(srcWidth) * scale)
	newHeight := int(float64(srcHeight) * scale)

	// Create destination image
	dst := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))

	// Use high-quality resampling
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, srcBounds, draw.Over, nil)

	return dst
}

// handleListBackgrounds returns all background images and categories
func (r *Router) handleListBackgrounds(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	bgData, err := r.loadBackgroundData()
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load your backgrounds", plainerr.ReloadAgain, err)
		return
	}

	// Also scan the backgrounds directory for any images not in metadata
	backgroundsDir := filepath.Join(r.config.DataDir, "backgrounds")
	if err := os.MkdirAll(backgroundsDir, 0755); err == nil { // #nosec G301 -- data dir for non-secret files (icons, backgrounds); HOPS is the only service user, accepted in triage
		files, err := os.ReadDir(backgroundsDir)
		if err == nil {
			// Build a map of known URLs
			knownURLs := make(map[string]bool)
			for _, img := range bgData.Images {
				knownURLs[img.URL] = true
			}

			// Add any files not in metadata
			orphanCount := 0
			for _, file := range files {
				if file.IsDir() {
					continue
				}
				filename := file.Name()
				ext := strings.ToLower(filepath.Ext(filename))
				if ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".gif" || ext == ".webp" {
					url := "/backgrounds/" + filename
					if !knownURLs[url] {
						orphanCount++
						// Use a friendly display name for orphan files
						displayName := fmt.Sprintf("Uploaded Image %d", orphanCount)
						bgData.Images = append(bgData.Images, BackgroundImage{
							// The name without its extension, whatever its case ("Photo.JPG" → "Photo").
							ID:       filename[:len(filename)-len(ext)],
							Name:     displayName,
							URL:      url,
							Category: "uploaded",
							Source:   "uploaded",
						})
					}
				}
			}
		}
	}

	writeJSON(w, bgData)
}

// handleUpdateBackgroundImage updates metadata for a background image
func (r *Router) handleUpdateBackgroundImage(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPut {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	imageID := req.URL.Path[len("/api/backgrounds/"):]
	if imageID == "" {
		writeDevRefusal(w, "Image ID required", http.StatusBadRequest)
		return
	}

	var update struct {
		Name     string `json:"name"`
		Category string `json:"category"`
	}
	if err := decodeJSONBody(req, &update); err != nil {
		writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	// A name is text only (Settings › Backgrounds shows it): not blank when
	// sent, at most maxIconNameLen characters, no control characters.
	if update.Name != "" {
		name, err := cleanDisplayName(update.Name, "The background")
		if err != nil {
			writeJSONError(w, err.Error()+".", http.StatusBadRequest)
			return
		}
		update.Name = name
	}

	// Lock order: bgMu, then iconFilesMu, then a database transaction (backgrounds_web_copy.go).
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	bgData, err := r.loadBackgroundData()
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load your backgrounds", plainerr.ReloadAgain, err)
		return
	}
	if update.Category != "" {
		known := false
		for _, c := range bgData.Categories {
			if c.ID == update.Category {
				known = true
				break
			}
		}
		if !known {
			writeJSONError(w, "That category doesn't exist. Reload the page and choose another.", http.StatusBadRequest)
			return
		}
	}

	found := false
	for i, img := range bgData.Images {
		if img.ID == imageID {
			if update.Name != "" {
				bgData.Images[i].Name = update.Name
			}
			if update.Category != "" {
				bgData.Images[i].Category = update.Category
			}
			found = true
			break
		}
	}

	// A picture file without a record (the list shows it as "Uploaded
	// Image N") gets one now, so it can be named and moved like the others.
	if !found {
		if name, ok := r.unrecordedBackgroundFile(imageID, true); ok {
			img := BackgroundImage{ID: imageID, Name: update.Name, URL: "/backgrounds/" + name, Category: update.Category, Source: "uploaded"}
			if img.Name == "" {
				img.Name = imageID
			}
			if img.Category == "" {
				img.Category = "uploaded"
			}
			bgData.Images = append(bgData.Images, img)
			found = true
		}
	}

	if !found {
		writeJSONError(w, "That background isn't on this HOPS any more. Reload the page.", http.StatusNotFound)
		return
	}

	if err := r.saveBackgroundData(bgData); err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't save the change to your backgrounds", plainerr.TryAgain, err)
		return
	}

	writeJSONSuccess(w)
}

// handleDeleteBackground: DELETE /api/backgrounds/{id}[?force=1] (admin),
// as handleDeleteIcon does for icons: a picture that a dashboard, tab or
// folder uses is refused with 409 and the list of places unless force=1 (the
// user saw that list and confirmed). When where it is used can't be read, the
// delete is refused (never guessed as "not used").
func (r *Router) handleDeleteBackground(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodDelete {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	imageID := req.URL.Path[len("/api/backgrounds/"):]
	if imageID == "" {
		writeDevRefusal(w, "Image ID required", http.StatusBadRequest)
		return
	}

	// Lock order: bgMu, then iconFilesMu, then a database transaction (backgrounds_web_copy.go).
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	bgData, err := r.loadBackgroundData()
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't load your backgrounds", plainerr.ReloadAgain, err)
		return
	}

	// Find the image in metadata
	var imageToDelete *BackgroundImage
	imageIndex := -1
	for i, img := range bgData.Images {
		if img.ID == imageID {
			imageToDelete = &bgData.Images[i]
			imageIndex = i
			break
		}
	}

	// If not in metadata, check for orphan file on disk (file exists but not
	// tracked). Deleted files MOVE to the attic (a backup may still
	// refer to them); a failure refuses the delete, visibly.
	if imageToDelete == nil {
		if name, ok := r.unrecordedBackgroundFile(imageID, false); ok {
			if !r.backgroundDeleteAllowed(w, req, "/backgrounds/"+name) {
				return
			}
			if _, err := r.backupManager.MoveToAttic("backgrounds", name); err != nil {
				slog.Error("background delete: could not move the file to the attic", "component", "backgrounds", "file", name, "error", err)
				writeJSONError(w, plainFailure("Couldn't move the background's file aside, so it was not deleted", err), http.StatusInternalServerError)
				return
			}
			slog.Info("background deleted", "component", "backgrounds", "file", name)
			writeJSONSuccess(w)
			return
		}
		writeJSONError(w, "That background is no longer on HOPS. Reload the page.", http.StatusNotFound)
		return
	}

	if !r.backgroundDeleteAllowed(w, req, imageToDelete.URL) {
		return
	}

	// Only uploaded images have a file of ours: it moves to the attic first,
	// and comes back if the metadata can't be saved.
	moved, movedSum := "", ""
	if imageToDelete.Source == "uploaded" && strings.HasPrefix(imageToDelete.URL, "/backgrounds/") {
		name := strings.TrimPrefix(imageToDelete.URL, "/backgrounds/")
		if database.ValidImageName(name) {
			if sum, err := r.backupManager.MoveToAttic("backgrounds", name); err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					slog.Error("background delete: could not move the file to the attic", "component", "backgrounds", "file", name, "error", err)
					writeJSONError(w, plainFailure("Couldn't move the background's file aside, so it was not deleted", err), http.StatusInternalServerError)
					return
				}
			} else {
				moved, movedSum = name, sum
			}
		}
	}

	// Remove from metadata
	bgData.Images = append(bgData.Images[:imageIndex], bgData.Images[imageIndex+1:]...)
	if err := r.saveBackgroundData(bgData); err != nil {
		slog.Error("background delete: could not save the picture list", "component", "backgrounds", "error", err)
		msg := strings.TrimSpace(plainFailureNext("Couldn't delete the background", err, ""))
		if moved != "" {
			if rerr := r.backupManager.RestoreFromAttic("backgrounds", moved, movedSum); rerr != nil {
				slog.Error("background delete: could not put the file back", "component", "backgrounds", "file", moved, "attic", r.backupManager.AtticDir(), "error", rerr)
				msg += " Its file is in the folder of deleted pictures kept for older backups and couldn't be put back; " + plainerr.LogsHaveReason + "."
			}
		}
		msg += " " + plainerr.TryAgain
		writeJSONError(w, msg, http.StatusInternalServerError)
		return
	}
	slog.Info("background deleted", "component", "backgrounds", "id", imageID)

	writeJSONSuccess(w)
}

// backgroundDeleteAllowed checks where the picture at url is used before a
// delete. It answers the request itself (and returns false) when the layout
// can't be read (500: not deleted) or when the picture is in use and the
// request has no force=1 (409 with the places, as an icon in use is).
func (r *Router) backgroundDeleteAllowed(w http.ResponseWriter, req *http.Request, url string) bool {
	doc, err := configdoc.Load(r.db)
	if err != nil {
		writePlainError(w, http.StatusInternalServerError, "Couldn't check where this background is used, so it was not deleted", err)
		return false
	}
	uses := backgroundUsageByURL(doc)[url]
	if len(uses) > 0 && req.URL.Query().Get("force") != "1" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		writeJSONBody(w, map[string]any{
			"error":  "This background is in use in " + counted.Words(len(uses), "place; deleting it would leave that background empty.", "places; deleting it would leave those backgrounds empty."),
			"status": http.StatusConflict,
			"usage":  uses,
		})
		return false
	}
	return true
}

// reservedPath reports whether p's first segment is one HOPS itself serves.
func reservedPath(p string) bool {
	return reservedDashboardSegments[strings.ToLower(strings.SplitN(strings.TrimLeft(p, "/"), "/", 2)[0])]
}

// imageKindWord names a picture kind in a sentence: "an icon", "a background".
func imageKindWord(kind string) string {
	if kind == "icons" {
		return "an icon"
	}
	return "a background"
}

package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "image/gif"
	_ "image/jpeg"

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
// connection is busy (a backup's copy, a save), not that the database
// is unreadable: the page counts those separately (Task 162 fix round, M2).
func (r *Router) databaseState(parent context.Context) map[string]interface{} {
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
	r.handleGetConfigFromTables(w, req) // Admin only dashboards only to a signed-in admin: admin_only.go
}

// adminNoticeParts are what an admin's config read carries beside the dashboards: the port a saved change waits
// to move to, and the one-time notices. (No notice says that HOPS 2's mixed-up ids were told apart at the upgrade:
// nothing a person keeps or shares holds them, so nothing of the admin's changed; the log keeps the line. Review 3.6c
// list r4, R4-1.)
type adminNoticeParts struct {
	RestartPortWaiting *int     `json:"restartPortWaiting,omitempty"`
	Notices            []notice `json:"notices,omitempty"`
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
	r.handleConfigDashboardFromTables(w, req)
}

// handleLogin signs in HOPS's one admin with its password (the only thing the sign-in asks for), with rate limiting
func (r *Router) handleLogin(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	result, lifetimeHours, refused := r.signIn(req, func() (string, *signInRefusal) {
		var credentials struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, loginBodyCap)).Decode(&credentials); err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return "", &signInRefusal{http.StatusRequestEntityTooLarge, signInTooLongText, false}
			}
			return "", &signInRefusal{http.StatusBadRequest, "Invalid JSON", true}
		}
		return credentials.Password, nil
	})
	if refused != nil {
		if refused.dev {
			writeDevRefusal(w, refused.words, refused.status)
		} else {
			writeJSONError(w, refused.words, refused.status)
		}
		return
	}
	if !r.setSessionCookies(w, req, result.SessionID, lifetimeHours) {
		return
	}

	// The session id travels only in the HttpOnly cookie: it is never put in
	// a response body, where script could read it.
	writeJSON(w, map[string]interface{}{
		"mustChangePassword": result.MustChangePassword,
	})
}

// The sign-in's words, wherever HOPS signs the admin in (the sign-in box, and the page for a name HOPS doesn't
// know: host_add_name.go). A wrong password is auth.WrongPasswordText.
const (
	signInTooManyText = "Too many sign-in attempts. Wait a minute, then try again."
	signInTooLongText = "The sign-in details are too long."
	signInFailedText  = "Sign-in failed: HOPS couldn't record your sign-in. Try again; " + plainerr.IfItKeepsHappeningWithLogFile + "."
)

// signInRefusal is why a sign-in didn't happen: the answer's status and the sign-in's words (dev: a fault in the
// page, said as writeDevRefusal says it).
type signInRefusal struct {
	status int
	words  string
	dev    bool
}

// signIn is HOPS's one sign-in, used by every place that signs the admin in: the limit on failed tries from the
// client's address (one count for all of them), then the password (read by password, after the limit has taken
// its place), checked against the admin's, and a new session in place of any the browser presented. A sign-in
// that works gives its place in the limit back. lifetimeHours is the session's, for its cookies
// (setSessionCookies).
func (r *Router) signIn(req *http.Request, password func() (string, *signInRefusal)) (result auth.LoginResult, lifetimeHours int, refused *signInRefusal) {
	// The sign-in limit counts failed sign-ins per client: the place taken
	// here is given back when the sign-in succeeds (Refund below).
	clientIP := r.clientIP(req)
	if !r.rateLimiter.Allow(clientIP) {
		return result, 0, &signInRefusal{http.StatusTooManyRequests, signInTooManyText, false}
	}
	pw, refused := password()
	if refused != nil {
		return result, 0, refused
	}
	lifetimeHours = r.settings.Int(settings.KeyAuthSessionLifetimeHours)
	// The session the client presented (if any) is ended by the login, so a
	// pre-login session id never survives it (no session fixation).
	result, err := r.authService.LoginReplacing(pw, lifetimeHours, extractSessionID(req))
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return result, 0, &signInRefusal{http.StatusUnauthorized, auth.WrongPasswordText, false}
	}
	if err != nil {
		slog.Error("login failed", "component", "auth", "error", err)
		return result, 0, &signInRefusal{http.StatusInternalServerError, signInFailedText, false}
	}
	// Signed in: only failed sign-ins count toward the limit.
	r.rateLimiter.Refund(clientIP)
	return result, lifetimeHours, nil
}

// setSessionCookies sets the HttpOnly session cookie and a fresh CSRF cookie
// paired with it (login and password-change rotation). On failure it has
// written the error response and returns false.
func (r *Router) setSessionCookies(w http.ResponseWriter, req *http.Request, sessionID string, lifetimeHours int) bool {
	if err := r.sessionCookies(w, req, sessionID, lifetimeHours); err != nil {
		slog.Error("issue CSRF token", "component", "auth", "error", err)
		writeJSONError(w, plainFailureNext("HOPS couldn't finish setting up this page, so changes would be refused", err, plainerr.ReloadAgain), http.StatusInternalServerError)
		return false
	}
	return true
}

// sessionCookies sets the session's two cookies (setSessionCookies), writing nothing else; an error sets neither.
func (r *Router) sessionCookies(w http.ResponseWriter, req *http.Request, sessionID string, lifetimeHours int) error {
	secure := r.isSecureRequest(req)
	maxAge := lifetimeHours * 3600
	csrfToken, err := r.csrfTokenFor(sessionID)
	if err != nil {
		return err // the caller logs it and says so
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
	return nil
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
	return SecureBehind(req, r.trustedProxies)
}

// SecureBehind is isSecureRequest's rule behind the trusted proxies: the one rule, shared with the safe-mode
// page's cookies (Task 5.A4b), as ClientIPBehind is for its sign-in limit.
func SecureBehind(req *http.Request, trusted []*net.IPNet) bool {
	if req.TLS != nil {
		return true
	}
	return ipIn(remoteAddrIP(req.RemoteAddr), trusted) && strings.EqualFold(req.Header.Get("X-Forwarded-Proto"), "https")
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

// MissingAssetsHeader carries an export's missing pictures to the page that
// asked for the download: URL-escaped JSON (exportMissingAll: how many, their
// lists, and the first by name), never over missingHeaderBudget.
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

// setImportWarning sets ImportWarningHeader when an export of size bytes is over the import limits; shape is the
// file with each picture as "" (store.ExportSize), as many entries as deep, for the limits check. The limits stay as they are: importing 101 dashboards of 1,000
// tiles took 358 MB of memory on a 512 MB Pi-class machine.
func (r *Router) setImportWarning(w http.ResponseWriter, size int64, shape []byte) {
	var why string
	if limit := r.settings.Int(uploadImport.key); limit > 0 && size > int64(limit) {
		why = fmt.Sprintf("This export is %s, bigger than the largest file HOPS imports (%s, set in Settings › Global settings › Uploads).",
			formatMB(size), formatMB(int64(limit)))
	} else if size > 2*converters.MaxImportNodes { // a smaller file can't hold that many entries
		if err := converters.CheckImportLimits(shape); err != nil {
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
	r.exportFromTables(w, req)
}

// exportNoDashboardsText refuses Export all when there are no dashboards: a file with nothing in it would pass for
// a good export (R2: success with zero is suspect).
const exportNoDashboardsText = "Couldn't export: there are no dashboards yet, so there is nothing to export. " +
	"To make one, click New dashboard on Settings › Dashboards."

// exportMissing is one picture of yours an export from the tables uses but couldn't carry, as MissingAssetsHeader
// names it: its list ("icons" or "backgrounds"), its name, and why (plain words).
type exportMissing struct {
	List   string `json:"list"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// exportMissingAll is MissingAssetsHeader's value: how many pictures the export couldn't carry, every list they are
// in (the warning names those Settings pages), and the first of them by name (the warning names 5 and counts the
// rest).
type exportMissingAll struct {
	Count int             `json:"count"`
	Lists []string        `json:"lists"`
	Named []exportMissing `json:"named"`
}

// missingNamedMax is how many missing pictures the header names: the warning names 5 and counts the rest
// (frontend exportResult.ts missingAssetsWarning).
const missingNamedMax = 5

// missingHeaderBudget is the most MissingAssetsHeader's value may take, escaped. A reverse proxy refuses an answer
// whose headers are over its buffer (nginx's is 4 KB for all of them by default), and the download then fails behind
// it (Task 5.A7, F5): the count and the lists always fit, and names are left out once the next would not.
const missingHeaderBudget = 1024

// missingAssetsValue is MissingAssetsHeader's value for missing: URL-escaped JSON (exportMissingAll), never more
// than missingHeaderBudget, however many pictures are missing or however long their names.
func missingAssetsValue(missing []store.MissingPicture) string {
	all := exportMissingAll{Count: len(missing), Lists: []string{}, Named: []exportMissing{}}
	for _, m := range missing {
		if !slices.Contains(all.Lists, m.List) {
			all.Lists = append(all.Lists, m.List)
		}
	}
	slices.Sort(all.Lists)
	// Without names: the count and the lists, which always fit (two lists' names and a number). Marshal of
	// strings, a number and lists of them doesn't fail; if it ever did, the count alone is still sent.
	out := url.PathEscape(fmt.Sprintf(`{"count":%d,"lists":[],"named":[]}`, len(missing)))
	if b, err := json.Marshal(all); err == nil {
		out = url.PathEscape(string(b))
	}
	for _, m := range missing[:min(len(missing), missingNamedMax)] {
		all.Named = append(all.Named, exportMissing{List: m.List, Name: m.Name, Reason: m.Reason})
		b, err := json.Marshal(all)
		if err != nil || len(url.PathEscape(string(b))) > missingHeaderBudget {
			break
		}
		out = url.PathEscape(string(b))
	}
	return out
}

// exportFromTables answers the export from the tables (store.ExportFile).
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
		for _, m := range exported.Missing {
			slog.Warn("export: a picture of yours couldn't be put in the file", "component", "export", "list", m.List,
				"name", m.Name, "picture", m.Picture, "reason", m.Reason)
		}
		w.Header().Set(MissingAssetsHeader, missingAssetsValue(exported.Missing))
	}
	// Written as it goes (store.WriteExport), one picture at a time: an export of every picture, made whole in
	// memory first, took HOPS past a Pi Zero's memory (Task 5.A7). Its size and shape are known first, for the
	// warning and the length the answer says.
	size, shape, err := store.ExportSize(exported.File)
	if err != nil {
		writePlainErrorNext(w, http.StatusInternalServerError, "HOPS couldn't write the export file", plainerr.TryAgain, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	r.setImportWarning(w, size, shape)
	w.Header().Set("Content-Disposition", `attachment; filename="`+hopstime.DownloadName(what, "json", time.Now(), false, fallback)+`"`)
	// The answer's length, so a download cut short is a failed one in the browser (gzipMiddleware drops it when it
	// compresses the answer: then stopDownload's cut connection says so).
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	allowLongTransfer(w, size)
	if err := store.WriteExport(w, exported.File); err != nil {
		stopDownload("export", err)
	}
}

// stopDownload ends a download that failed after its first bytes were sent, when no message can reach the page any
// more: the reason is logged, and the connection is cut (net/http does so for http.ErrAbortHandler, which
// recoverMiddleware lets through), so the browser has a failed download and the page says the export stopped
// partway, never a short file that passes for a whole one.
func stopDownload(component string, err error) {
	detail := err.Error()
	var failure *store.Failure
	if errors.As(err, &failure) {
		detail = failure.Detail()
	}
	slog.Error("the download stopped partway: the browser was told it failed", "component", component, "detail", detail)
	panic(http.ErrAbortHandler)
}

// handleResetConfig is POST /api/config/reset, the factory reset (handleResetTables).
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
	r.handleResetTables(w, req) // reset_tables.go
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

	// The whole file, read into memory once, at its size (io.ReadAll's growing copies came to twice the file).
	fileData, err := readWhole(file, fileHeader)
	if err != nil {
		writeJSONError(w, "HOPS couldn't read the uploaded file. Try again.", http.StatusInternalServerError)
		return
	}

	// A backup or other archive is named as such, never "unknown format".
	if why := notADashboardFile(fileData); why != "" {
		writeJSONError(w, "Not imported: "+why+" Nothing was imported.", http.StatusBadRequest)
		return
	}
	r.importOnTables(w, req, fileData, importFileName, autoMatchIcons) // import_tables.go
}

// readWhole reads an uploaded file whole, into one buffer of the size its header gives (the multipart reader counted
// it while it read the part to its end, within the upload's limit), or grown as it is read when that isn't known.
func readWhole(file multipart.File, header *multipart.FileHeader) ([]byte, error) {
	if header == nil || header.Size <= 0 {
		return io.ReadAll(file)
	}
	buf := make([]byte, header.Size)
	if _, err := io.ReadFull(file, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// picturesAddedWords is the import result's one sentence for the pictures it added from the file, and where each kind
// is now (the UI's place words, iconManage UPLOADS_PLACE and BACKGROUND_UPLOADS_PLACE; review 3.6c list r10, R10-6),
// with its own subject (r11, R11-8): Uploads when every one of that kind went there, else the categories they went to
// (whole-code check, A04-3). "" for none. Kept here, beside the commit callback that says it: the wording guard (W1)
// reads this file.
func picturesAddedWords(addedIcons, addedBackgrounds store.ImportedNames) string {
	icons, backgrounds := len(addedIcons.Added), len(addedBackgrounds.Added)
	if icons+backgrounds == 0 {
		return ""
	}
	iconsTo, backgroundsTo := ", to Uploads in Settings › Icons", ", to Uploads in Settings › Backgrounds"
	if to := addedIcons.AddedTo; len(to) > 0 {
		iconsTo = ", to the " + categoriesNamed(to) + " in Settings › Icons"
	}
	if to := addedBackgrounds.AddedTo; len(to) > 0 {
		backgroundsTo = ", to the " + categoriesNamed(to) + " in Settings › Backgrounds"
	}
	var parts []string
	if icons > 0 {
		parts = append(parts, counted.Words(icons, "icon", "icons")+iconsTo)
	}
	if backgrounds > 0 {
		parts = append(parts, counted.Words(backgrounds, "background", "backgrounds")+backgroundsTo)
	}
	return "The import also added " + counted.Words(icons+backgrounds, "picture", "pictures") + " from the file: " + strings.Join(parts, ", and ")
}

// categoriesAddedWords is the import result's one sentence for the categories of yours it made, and where they are; ""
// for none.
func categoriesAddedWords(icons, backgrounds []string) string {
	n := len(icons) + len(backgrounds)
	if n == 0 {
		return ""
	}
	var parts []string
	if len(icons) > 0 {
		parts = append(parts, quotedNames(icons)+" in Settings › Icons")
	}
	if len(backgrounds) > 0 {
		parts = append(parts, quotedNames(backgrounds)+" in Settings › Backgrounds")
	}
	return "The import also added " + counted.Words(n, "new category", "new categories") + ": " + strings.Join(parts, ", and ")
}

// categoriesNamed is `category "Mine"`, `categories "Mine" and "Uploads"`.
func categoriesNamed(names []string) string {
	if len(names) == 1 {
		return "category " + quotedNames(names)
	}
	return "categories " + quotedNames(names)
}

// quotedNames is names in quotes, joined: `"Mine"`, `"Mine" and "Uploads"`.
func quotedNames(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = plainerr.Quoted(n)
	}
	return joinNames(quoted)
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

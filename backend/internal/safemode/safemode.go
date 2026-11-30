// Package safemode serves the page HOPS shows instead of starting when an
// interrupted restore left the data files in a state it can't resolve with
// certainty, or when starting would hide existing data behind a new, empty
// database (database.UnsafeStartError). It never creates or changes the
// database: every route answers 503. Only the admin, signed in here against
// the saved password read from the database read-only, is told why (the page,
// and /api/ as JSON); anyone else sees only that HOPS isn't available, and a
// Sign in. The process stays up so a service manager doesn't restart-loop it.
package safemode

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// LastPortFile (in the data directory) holds the port the server last
// listened on. The port is a database setting, and safe mode must not open
// the database, so main writes this at every normal start.
const LastPortFile = ".last-port"

// DefaultPort is used when LastPortFile is missing or unreadable.
const DefaultPort = 8080

// RememberPort records the port for safe mode (errors are returned for the
// caller to log; a missing file only means safe mode falls back to 8080).
func RememberPort(dataDir string, port int) error {
	return os.WriteFile(filepath.Join(dataDir, LastPortFile), []byte(strconv.Itoa(port)+"\n"), 0644) // #nosec G306 -- non-secret public asset/metadata (icon, background, port hint); served to the browser anyway
}

// LastListenFile (in the data directory) holds the "Listen on" choice
// ("all" or "local") HOPS last listened with, beside LastPortFile (kept to
// the port alone: packaging/install.sh reads its digits).
const LastListenFile = ".last-listen"

// RememberAddr records the port and "Listen on" choice HOPS is listening on
// now. main.go calls it only once the address is bound, so a port that
// couldn't be used is never remembered as one that worked.
func RememberAddr(dataDir string, port int, listen string) error {
	if err := RememberPort(dataDir, port); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dataDir, LastListenFile), []byte(listen+"\n"), 0644) // #nosec G306 -- non-secret metadata (where HOPS listens)
}

// LastAddr is the port and "Listen on" choice HOPS last listened on, and
// false when no port was remembered. A missing or unreadable choice reads
// as "all" (every network connection), what HOPS did before it was kept.
func LastAddr(dataDir string) (port int, listen string, ok bool) {
	raw, err := os.ReadFile(filepath.Join(dataDir, LastPortFile)) // #nosec G304 -- fixed name under the data dir
	if err != nil {
		return 0, "", false
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || p < 1 || p > 65535 {
		return 0, "", false
	}
	listen = "all"
	if l, err := os.ReadFile(filepath.Join(dataDir, LastListenFile)); err == nil && strings.TrimSpace(string(l)) == "local" { // #nosec G304 -- fixed name under the data dir
		listen = "local"
	}
	return p, listen, true
}

// Port is the port to serve safe mode on: the last one HOPS used, else 8080.
func Port(dataDir string) int {
	raw, err := os.ReadFile(filepath.Join(dataDir, LastPortFile)) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return DefaultPort
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || p < 1 || p > 65535 {
		return DefaultPort
	}
	return p
}

var page = template.Must(template.New("safe").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if .Admin}}HOPS can't start safely{{else}}HOPS isn't available right now{{end}}</title>
<style>
body{margin:0;background:#0f172a;color:#e2e8f0;font:16px/1.5 system-ui,-apple-system,Segoe UI,Roboto,sans-serif}
main{max-width:46rem;margin:0 auto;padding:2rem 1rem}
h1{color:#fde68a;font-size:1.6rem;margin:0 0 1rem}
.ok{background:#14532d;color:#dcfce7;border:1px solid #22c55e;border-radius:.5rem;padding:.6rem .9rem}
.bad{background:#450a0a;color:#fecaca;border:1px solid #ef4444;border-radius:.5rem;padding:.6rem .9rem}
code{background:#1e293b;padding:.1rem .3rem;border-radius:.25rem;word-break:break-all}
li{margin:.35rem 0}
label{display:block;margin:.6rem 0 .2rem}
input{font:inherit;padding:.4rem;border-radius:.25rem;border:1px solid #64748b;background:#1e293b;color:#e2e8f0;min-width:16rem}
button{font:inherit;margin-top:.8rem;padding:.45rem 1rem;border-radius:.25rem;border:1px solid #fde68a;background:#fde68a;color:#0f172a;cursor:pointer}
pre{white-space:pre-wrap;word-break:break-word;background:#1e293b;padding:.6rem;border-radius:.25rem}
</style></head>
<body><main>
{{if .Admin}}
<h1>HOPS can't start safely</h1>
{{if .Lead}}<p>{{.Lead}}</p>{{else}}<p>A restore was interrupted and {{.What}}.</p>{{end}}
<p class="ok"><strong>Nothing was deleted.</strong> HOPS has not changed its database, so nothing has changed since it stopped.</p>
<h2>Files present</h2>
<ul>{{range .Files}}<li><code>{{.}}</code></li>{{end}}</ul>
<h2>To recover</h2>
<p>Stop HOPS, then:</p>
<ol>{{range .Steps}}<li>{{.}}</li>{{end}}</ol>
<p>Every page answers like this until then.</p>
<details><summary>Details</summary><pre>{{.Msg}}</pre></details>
<form method="post" action="/safe-mode/sign-out"><button type="submit">Sign out</button></form>
{{else}}
<h1>HOPS isn't available right now.</h1>
{{if .CanSignIn}}
{{if .Problem}}<p class="bad" role="alert">{{.Problem}}</p>{{end}}
<form method="post" action="/safe-mode/sign-in">
<label for="u">Username</label><input id="u" name="username" autocomplete="username" required>
<label for="p">Password</label><input id="p" name="password" type="password" autocomplete="current-password" required>
<div><button type="submit">Sign in</button></div>
</form>
{{else}}
<p>If you run this HOPS, its log says why.</p>
{{end}}
{{end}}
</main></body></html>
`))

// stepText drops the "1. " numbering (the page uses an ordered list).
func stepText(s string) string {
	if i := strings.Index(s, ". "); i > 0 && i < 4 {
		return s[i+2:]
	}
	return s
}

// Limiter is the sign-in's limit on tries (the normal sign-in's, api.RateLimiter): Allow takes a try for a
// client, Refund gives it back when the sign-in works.
type Limiter interface {
	Allow(client string) bool
	Refund(client string)
}

// Words of the sign-in (the normal sign-in's).
const (
	wrongSignInText   = "The username or password is wrong. Try again."
	tooManySignInText = "Too many sign-in attempts. Wait a minute, then try again."
	unreadableText    = "HOPS couldn't read its saved sign-in, so you can't sign in here. If you run this HOPS, its log says why."
	sessionCookie     = "hops_safe_session"
	sessionLifetime   = 12 * time.Hour
)

// Handler answers every request with 503. Only the signed-in admin is told why HOPS can't start (owner,
// 2026-11-30, R2 "Who is told why"; "Read-only sign-in"): anyone else sees only that HOPS isn't available, and
// a Sign in. The sign-in checks the admin's password in the database e.DB names, opened read-only (creating
// nothing, changing nothing), and is kept in memory only. With no database (e.DB empty) no one can sign in,
// and the page says the log says why. /api/ answers JSON the same way: the reason to the admin only.
// lim limits the tries (nil: no limit, for a test only).
func Handler(e *database.UnsafeStartError, lim Limiter) http.Handler {
	steps := make([]string, len(e.Steps))
	for i, s := range e.Steps {
		steps[i] = stepText(s)
	}
	var mu sync.Mutex
	sessions := map[string]time.Time{}
	signedIn := func(r *http.Request) bool {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			return false
		}
		mu.Lock()
		defer mu.Unlock()
		until, ok := sessions[c.Value]
		if ok && time.Now().After(until) {
			delete(sessions, c.Value)
			return false
		}
		return ok
	}
	render := func(w http.ResponseWriter, admin bool, problem string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
		w.WriteHeader(http.StatusServiceUnavailable)
		if err := page.Execute(w, map[string]interface{}{"Admin": admin, "CanSignIn": e.DB != "", "Problem": problem,
			"Lead": e.Lead, "What": e.What, "Files": e.Files, "Steps": steps, "Msg": e.Msg}); err != nil {
			slog.Warn("safe-mode: cannot render the help page", "component", "safemode", "error", err)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Retry-After", "60")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		switch {
		case r.URL.Path == "/safe-mode/sign-in" && r.Method == http.MethodPost:
			if e.DB == "" {
				render(w, false, "")
				return
			}
			client := clientOf(r)
			if lim != nil && !lim.Allow(client) {
				render(w, false, tooManySignInText)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			ok, err := CheckAdmin(e.DB, r.PostFormValue("username"), r.PostFormValue("password"))
			if err != nil {
				slog.Error("safe-mode: couldn't read the saved sign-in", "component", "safemode", "error", err)
				render(w, false, unreadableText)
				return
			}
			if !ok {
				render(w, false, wrongSignInText)
				return
			}
			if lim != nil {
				lim.Refund(client)
			}
			token := make([]byte, 32)
			if _, err := rand.Read(token); err != nil {
				slog.Error("safe-mode: couldn't make a sign-in", "component", "safemode", "error", err)
				render(w, false, unreadableText)
				return
			}
			id := hex.EncodeToString(token)
			mu.Lock()
			sessions[id] = time.Now().Add(sessionLifetime)
			mu.Unlock()
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
				MaxAge: int(sessionLifetime / time.Second)})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		case r.URL.Path == "/safe-mode/sign-out" && r.Method == http.MethodPost:
			if c, err := r.Cookie(sessionCookie); err == nil {
				mu.Lock()
				delete(sessions, c.Value)
				mu.Unlock()
			}
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		admin := signedIn(r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			body := map[string]interface{}{"status": "unavailable"}
			if admin {
				body = map[string]interface{}{"status": "unsafe-to-start", "reason": e.Msg, "files": e.Files, "steps": e.Steps}
			}
			if err := json.NewEncoder(w).Encode(body); err != nil {
				slog.Warn("safe-mode: cannot write the JSON response", "component", "safemode", "error", err)
			}
			return
		}
		render(w, admin, "")
	})
}

// clientOf is the caller's address (safe mode reads no trusted-proxy setting).
func clientOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// CheckAdmin reports whether username and password are the admin's, as saved in the database at path: the old
// form's users table, or the new form's admin row. The database is opened read-only (immutable unless a WAL
// file holds recent changes), so nothing is created or changed.
func CheckAdmin(path, username, password string) (bool, error) {
	query := "mode=ro&immutable=1"
	if _, err := os.Lstat(path + "-wal"); err == nil {
		query = "mode=ro" // the latest sign-in may be in the WAL
	}
	ok, err := checkAdminWith(path, query, username, password)
	if err != nil && query == "mode=ro" {
		ok, err = checkAdminWith(path, "mode=ro&immutable=1", username, password)
	}
	return ok, err
}

func checkAdminWith(path, query, username, password string) (bool, error) {
	if _, err := os.Lstat(path); err != nil {
		return false, err
	}
	uri, err := database.SQLiteFileURI(path, query)
	if err != nil {
		return false, err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return false, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var hash string
	err = db.QueryRow(`SELECT password_hash FROM users WHERE username = ?`, username).Scan(&hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		// No users table: the new form keeps one admin row.
		err = db.QueryRow(`SELECT password_hash FROM admin WHERE id = 1 AND username = ?`, username).Scan(&hash)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil, nil
}

// Serve serves the help page on addr until ctx is done. A listen failure
// is returned (the caller logs it and stays up).
func Serve(ctx context.Context, addr string, e *database.UnsafeStartError, lim Limiter) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: Handler(e, lim), ReadHeaderTimeout: 10 * time.Second}
	go func() { // #nosec G118 -- shutdown goroutine waits on the caller's ctx, which is the lifetime
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			slog.Warn("safe-mode: shutdown did not complete cleanly", "component", "safemode", "error", err)
		}
	}()
	slog.Error("serving the 'HOPS can't start safely' page", "component", "safemode", "addr", ln.Addr().String())
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// RestartMarkFile (in the data directory) is written by Restart HOPS just
// before HOPS restarts itself: the next start then takes no start-up backup.
// A restart changes no data, and a start-up backup per click would push
// older automatic backups out by rotation.
const RestartMarkFile = ".restart-from-settings"

// restartMarkFresh is how long a mark counts: a restart that failed and was
// started by hand much later takes its start-up backup as usual.
const restartMarkFresh = 2 * time.Minute

// MarkRestart records that Restart HOPS is restarting HOPS now.
func MarkRestart(dataDir string, now time.Time) error {
	return os.WriteFile(filepath.Join(dataDir, RestartMarkFile), []byte(hopstime.Stamp(now)+"\n"), 0o600)
}

// TakeRestartMark reports whether this start follows a Restart HOPS of the
// last restartMarkFresh, and removes the mark either way (it counts once).
func TakeRestartMark(dataDir string, now time.Time) bool {
	p := filepath.Join(dataDir, RestartMarkFile)
	raw, err := os.ReadFile(p) // #nosec G304 -- fixed name under the data dir
	if err != nil {
		return false
	}
	if err := os.Remove(p); err != nil {
		slog.Warn("could not remove the restart mark; the next start may skip its backup", "component", "backup", "error", err)
	}
	at, ok := hopstime.Parse(string(raw)) // the one reader: any form HOPS has written
	if !ok {
		return false
	}
	age := now.Sub(at)
	return age >= -time.Minute && age <= restartMarkFresh
}

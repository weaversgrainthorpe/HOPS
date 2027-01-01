// Package safemode serves the page HOPS shows instead of starting when an
// interrupted restore left the data files in a state it can't resolve with
// certainty, or when starting would hide existing data behind a new, empty
// database (UnsafeStartError). It never creates or changes the
// database: every route answers 503. Only the admin, signed in here against
// the saved password read from a private copy of the database, is told why (the page,
// and /api/ as JSON); anyone else sees only that HOPS isn't available, and a
// Sign in. The process stays up so a service manager doesn't restart-loop it.
package safemode

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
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

// pageStyle is the look of the pages HOPS serves before it can serve itself: this one and the updating page
// (updating.go). They load nothing (no script, no outside source).
const pageStyle = `body{margin:0;background:#0f172a;color:#e2e8f0;font:16px/1.5 system-ui,-apple-system,Segoe UI,Roboto,sans-serif;overflow-wrap:anywhere}
a{color:#93c5fd}
main{max-width:46rem;margin:0 auto;padding:2rem 1rem}
h1{color:#fde68a;font-size:1.6rem;margin:0 0 1rem}
.ok{background:#14532d;color:#dcfce7;border:1px solid #22c55e;border-radius:.5rem;padding:.6rem .9rem}
.bad{background:#450a0a;color:#fecaca;border:1px solid #ef4444;border-radius:.5rem;padding:.6rem .9rem}
code{background:#1e293b;padding:.1rem .3rem;border-radius:.25rem;word-break:break-all}
li{margin:.35rem 0}
label{display:block;margin:.6rem 0 .2rem}
input{font:inherit;padding:.4rem;border-radius:.25rem;border:1px solid #64748b;background:#1e293b;color:#e2e8f0;min-width:16rem}
button{font:inherit;margin-top:.8rem;padding:.45rem 1rem;border-radius:.25rem;border:1px solid #fde68a;background:#fde68a;color:#0f172a;cursor:pointer}`

// PageStyle is the look of the pages HOPS serves on its own (this one, the updating page, and the page for a
// name HOPS doesn't know: api.writeUnknownName), each with no script and nothing from outside.
const PageStyle = pageStyle

var page = template.Must(template.New("safe").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if .Admin}}HOPS can't start safely{{else}}HOPS isn't available right now{{end}}</title>
<style>
` + pageStyle + `
</style></head>
<body><main>
{{if .Admin}}
<h1>HOPS can't start safely</h1>
{{if .Lead}}<p>{{.Lead}}</p>{{else}}<p>A restore was interrupted and {{.What}}.</p>{{end}}
<p class="ok"><strong>Nothing was deleted.</strong>{{if and .Lead (not .Restored)}} HOPS has not changed its database, so nothing has changed since it stopped.{{end}}</p>
<h2>Files present</h2>
<ul>{{range .Files}}<li><code>{{.}}</code></li>{{end}}</ul>
<h2>To recover</h2>
<ol>{{range .Steps}}<li>{{range .}}{{if .Link}}<a href="{{.Text}}">{{.Text}}</a>{{else}}{{.Text}}{{end}}{{end}}</li>{{end}}</ol>
<p>Every page answers like this until the steps are done.</p>
<form method="post" action="/safe-mode/sign-out"><input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit">Sign out</button></form>
{{else}}
<h1>HOPS isn't available right now.</h1>
{{if .CanSignIn}}
{{if .Problem}}<p class="bad" role="alert">{{.Problem}}</p>{{end}}
<form method="post" action="/safe-mode/sign-in"><input type="hidden" name="csrf" value="{{.CSRF}}">
<input type="text" name="username" value="{{.AdminName}}" autocomplete="username" hidden>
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

// stepPart is a piece of a step: words, or a web address, which the page makes a link.
type stepPart struct {
	Text string
	Link bool
}

// webAddress is a web address in a step, without the . , ; : ) or " that the sentence goes on with.
var webAddress = regexp.MustCompile(`https://[^\s()"]*[^\s().,;:"]`)

// stepParts cuts a step at its web addresses.
func stepParts(s string) (parts []stepPart) {
	from := 0
	for _, at := range webAddress.FindAllStringIndex(s, -1) {
		parts = append(parts, stepPart{Text: s[from:at[0]]}, stepPart{Text: s[at[0]:at[1]], Link: true})
		from = at[1]
	}
	return append(parts, stepPart{Text: s[from:]})
}

// Limiter is the sign-in's limit on tries (the normal sign-in's, api.RateLimiter): Allow takes a try for a
// client, Refund gives it back when the sign-in works.
type Limiter interface {
	Allow(client string) bool
	Refund(client string)
}

// Options are what the page shares with HOPS's normal sign-in (main.go builds them from the saved settings,
// read through a private copy): its limit on tries, how it tells one caller from another (the client address
// behind a trusted proxy), and whether a request came over HTTPS (directly, or as a trusted proxy says: the
// cookies are Secure then, api.SecureBehind). Nil: no limit, the connection's own address, and HTTPS only when
// the connection itself is TLS (a test only).
type Options struct {
	Limiter  Limiter
	ClientIP func(*http.Request) string
	Secure   func(*http.Request) bool
	// Front is the check of the name each request is for, in front of the page (api.HostCheck.Front: HOPS
	// answers only to names it knows, Task 5.A5c); nil: every name is answered.
	Front func(http.Handler) http.Handler
}

// Words of the sign-in (the normal sign-in's).
const (
	wrongSignInText   = auth.WrongPasswordText
	tooManySignInText = "Too many sign-in attempts. Wait a minute, then try again."
	unreadableText    = "HOPS couldn't read its saved sign-in, so you can't sign in here. If you run this HOPS, its log says why."
	staleFormText     = "This page was out of date, so you weren't signed in. Try again."
	sessionCookie     = "hops_safe_session"
	// csrfCookie and csrfField: the same double-submit as HOPS (a cookie, and the same value sent with the
	// change); a form carries it in a hidden field, as the page runs no script.
	csrfCookie      = "hops_csrf"
	csrfField       = "csrf"
	sessionLifetime = 12 * time.Hour
)

// SetSharedHeaders sets the headers every HOPS answer carries, the main app's (api.setSecurityHeaders), this page's
// and the updating page's alike: no sniffing, no framing by another site, the address never sent to another site,
// and no camera, microphone or the like. Each sets its own Content-Security-Policy (Task 5.A4b).
func SetSharedHeaders(h http.Header) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("X-XSS-Protection", "0")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), serial=(), hid=()")
}

// AnswerHeader marks every answer HOPS gives (its own server, this page and the updating page), as "1". A
// browser's offline copy (frontend lib/utils/swCache.ts, HOPS_ANSWER_HEADER) takes a 502, 503 or 504 without it as
// a proxy in front saying HOPS is down, and answers from its kept copy; HOPS's own 503 is passed on.
const AnswerHeader = "X-HOPS"

// Handler answers every request with 503. Only the signed-in admin is told why HOPS can't start (owner,
// 2026-11-30, R2 "Who is told why"; "Read-only sign-in"): anyone else sees only that HOPS isn't available, and
// a Sign in. The sign-in checks the admin's password in a private copy of the database e.DB names
// (savedSignIn: the data folder is never touched), and is kept in memory only. With no database (e.DB empty) no one can sign
// in, and the page says the log says why. /api/ answers JSON the same way: the reason to the admin only.
func Handler(e *UnsafeStartError, opts Options) http.Handler {
	steps := make([][]stepPart, len(e.Steps))
	for i, s := range e.Steps {
		steps[i] = stepParts(stepText(s))
	}
	clientIP := opts.ClientIP
	if clientIP == nil {
		clientIP = remoteIP
	}
	secure := opts.Secure
	if secure == nil {
		secure = func(r *http.Request) bool { return r.TLS != nil }
	}
	var mu sync.Mutex
	sessions := map[string]time.Time{}
	saved := newSavedSignIn(e.DB) // read once now, never per try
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
	render := func(w http.ResponseWriter, r *http.Request, admin bool, problem string) {
		token := ""
		if c, err := r.Cookie(csrfCookie); err == nil && len(c.Value) == 64 {
			token = c.Value
		} else if t, err := randomHex(); err == nil {
			token = t
			// HttpOnly: the page runs no script; the token reaches its forms from the server (the hidden field).
			http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: token, Path: "/", HttpOnly: true, Secure: secure(r), // #nosec G124 -- reviewed: HttpOnly, SameSite Strict, Secure exactly on HTTPS (api.SecureBehind), as the main app's
				SameSite: http.SameSiteStrictMode})
		} else {
			slog.Error("safe-mode: couldn't make the page's form token", "component", "safemode", "error", err)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'self'")
		w.WriteHeader(http.StatusServiceUnavailable)
		if err := page.Execute(w, map[string]interface{}{"Admin": admin, "CanSignIn": e.DB != "" && !e.NoSignIn, "Problem": problem, "CSRF": token,
			"AdminName": auth.FreshAdminName, // for password managers only: the sign-in reads just the password
			"Lead":      e.Lead, "What": e.What, "Files": e.Files, "Restored": e.Restored, "Steps": steps}); err != nil {
			slog.Warn("safe-mode: cannot render the help page", "component", "safemode", "error", err)
		}
	}
	// formFromThisPage: a change carries the page's own token (CSRF double-submit).
	formFromThisPage := func(r *http.Request) bool {
		c, err := r.Cookie(csrfCookie)
		sent := r.PostFormValue(csrfField)
		return err == nil && c.Value != "" && subtle.ConstantTimeCompare([]byte(c.Value), []byte(sent)) == 1
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(AnswerHeader, "1")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Retry-After", "60")
		SetSharedHeaders(w.Header())
		switch {
		case r.URL.Path == "/safe-mode/sign-in" && r.Method == http.MethodPost:
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			if e.DB == "" {
				render(w, r, false, "")
				return
			}
			if !formFromThisPage(r) {
				render(w, r, false, staleFormText)
				return
			}
			client := clientIP(r)
			if opts.Limiter != nil && !opts.Limiter.Allow(client) {
				render(w, r, false, tooManySignInText)
				return
			}
			ok, err := saved.check(r.PostFormValue("password"))
			if err != nil {
				slog.Error("safe-mode: couldn't read the saved sign-in", "component", "safemode", "error", err)
				render(w, r, false, unreadableText)
				return
			}
			if !ok {
				render(w, r, false, wrongSignInText)
				return
			}
			if opts.Limiter != nil {
				opts.Limiter.Refund(client)
			}
			id, err := randomHex()
			if err != nil {
				slog.Error("safe-mode: couldn't make a sign-in", "component", "safemode", "error", err)
				render(w, r, false, unreadableText)
				return
			}
			mu.Lock()
			sessions[id] = time.Now().Add(sessionLifetime)
			mu.Unlock()
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: id, Path: "/", HttpOnly: true, Secure: secure(r), // #nosec G124 -- reviewed: HttpOnly, SameSite Strict, Secure exactly on HTTPS (api.SecureBehind), as the main app's
				SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLifetime / time.Second)})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		case r.URL.Path == "/safe-mode/sign-out" && r.Method == http.MethodPost:
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			if !formFromThisPage(r) {
				render(w, r, signedIn(r), "")
				return
			}
			if c, err := r.Cookie(sessionCookie); err == nil {
				mu.Lock()
				delete(sessions, c.Value)
				mu.Unlock()
			}
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: secure(r), // #nosec G124 -- reviewed: HttpOnly, SameSite Strict, Secure exactly on HTTPS (api.SecureBehind), as the main app's
				SameSite: http.SameSiteStrictMode, MaxAge: -1})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if isProbe(r) {
			// A page waiting for HOPS at a new port after Restart HOPS: HOPS answers, but couldn't start safely
			// (CantStartProbeWidth wide; review 3.6e F4). It tells no one why.
			w.Header().Set("Content-Type", "image/png")
			if _, err := w.Write(probePicture(CantStartProbeWidth, 1, "safe-mode")); err != nil {
				slog.Warn("safe-mode: cannot write the restart probe picture", "component", "safemode", "error", err)
			}
			return
		}
		admin := signedIn(r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			body := map[string]interface{}{"status": "unavailable"}
			if admin {
				// No technical words (owner, 2026-12-08: "failure technical details should go"; review R24-2): Msg is
				// for HOPS's log, where each refusal logs it.
				body = map[string]interface{}{"status": "unsafe-to-start", "files": e.Files, "steps": e.Steps}
			}
			if err := json.NewEncoder(w).Encode(body); err != nil {
				slog.Warn("safe-mode: cannot write the JSON response", "component", "safemode", "error", err)
			}
			return
		}
		render(w, r, admin, "")
	})
}

func randomHex() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// remoteIP is the connection's own address.
func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// noAdminHash is compared with when there is no admin, so the answer takes as long either way.
const noAdminHash = "$2a$10$j8ZTg9kuofy9xJNEYL48XeIhXnPNvR45XEGQHJoJlsVWa5i0nPwb6"

// savedSignIn is the admin's saved password hash for the page's sign-in, read through a private copy when the page
// starts and again only when the database (or its WAL) has changed since (its size or time): a sign-in try copies
// nothing (pen test B4, C2: each try copied the whole database to the temporary folder, 20 at once 13 MB). One read
// at a time; a read that failed is tried again at the next try, and its failure is said to that try. HOPS has one admin,
// so the sign-in asks only for the password (owner, 2026-12-13).
type savedSignIn struct {
	path  string
	mu    sync.Mutex
	read  bool
	marks [2]fileMark // the database's and its WAL's, when it was read
	hash  string
	err   error
}

// fileMark is what says a file changed: there or not, its size and its time.
type fileMark struct {
	there bool
	size  int64
	mod   time.Time
}

func markOf(path string) fileMark {
	fi, err := os.Stat(path)
	if err != nil {
		return fileMark{}
	}
	return fileMark{there: true, size: fi.Size(), mod: fi.ModTime()}
}

func newSavedSignIn(path string) *savedSignIn {
	s := &savedSignIn{path: path}
	if path != "" {
		s.mu.Lock()
		s.refresh()
		s.mu.Unlock()
	}
	return s
}

// refresh reads the hash again when it hasn't been read, the last read failed, or the files changed. s.mu is held.
func (s *savedSignIn) refresh() {
	marks := [2]fileMark{markOf(s.path), markOf(s.path + "-wal")}
	if s.read && s.err == nil && marks == s.marks {
		return
	}
	s.hash, s.err = readAdminHash(s.path)
	s.marks, s.read = marks, true // a failure is said (and logged) by the try that meets it
}

// check reports whether password is the admin's; the password check itself (bcrypt) runs outside the lock.
func (s *savedSignIn) check(password string) (bool, error) {
	s.mu.Lock()
	s.refresh()
	hash, err := s.hash, s.err
	s.mu.Unlock()
	if err != nil {
		return false, err
	}
	return matchesAdmin(hash, password), nil
}

// matchesAdmin: password is the one hash keeps; with no admin (hash empty) it takes as long and is false.
func matchesAdmin(hash, password string) bool {
	if hash == "" {
		_ = bcrypt.CompareHashAndPassword([]byte(noAdminHash), []byte(password)) // the same time as a real check
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// readAdminHash is the admin's saved password hash in the database at path, "" when there is no admin: the old form's
// users table (auth.TheAdmin: the first user, the one the upgrade keeps and HOPS's sign-in signs in), or the new form's
// one admin row. It reads a private copy (withPrivateCopy), so the data folder is never touched.
func readAdminHash(path string) (string, error) {
	var hash string
	err := withPrivateCopy(path, func(db *sql.DB) error {
		err := db.QueryRow("SELECT password_hash " + auth.TheAdmin).Scan(&hash)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			// No users table: the new form keeps one admin row.
			err = db.QueryRow(`SELECT password_hash FROM admin WHERE id = 1`).Scan(&hash)
		}
		if errors.Is(err, sql.ErrNoRows) {
			hash = ""
			return nil
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return hash, nil
}

// SignInProblem is why the page can't check the admin's password in the database at path, nil when it can.
func SignInProblem(path string) error {
	hash, err := readAdminHash(path)
	if err == nil && hash == "" {
		err = errors.New("there is no admin in the database")
	}
	return err
}

// ReadSetting is one saved setting in an old-form database at path (app_settings: data the upgrade hasn't
// converted, which is when this page is shown for it), read through a private copy; found false when it isn't
// saved.
func ReadSetting(path, key string) (value string, found bool, err error) {
	err = withPrivateCopy(path, func(db *sql.DB) error {
		err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err
	})
	return value, found, err
}

// WithPrivateCopy runs read with a private copy of the database at path, removed afterwards (see
// withPrivateCopy): for what the safe-mode page reads from data in the new form, which is the store's to read.
func WithPrivateCopy(path string, read func(*sql.DB) error) error { return withPrivateCopy(path, read) }

// withPrivateCopy runs read with a private copy of the database at path (and its WAL, which may hold the latest
// changes), made in a temporary folder outside the data folder and removed afterwards, whatever happens (review
// 2, N1): even a read-only SQLite reader can make or write the -shm file, and on this page exactly which files
// are in the data folder matters.
func withPrivateCopy(path string, read func(*sql.DB) error) (err error) {
	dir, err := os.MkdirTemp("", "hops-safe-mode-")
	if err != nil {
		return fmt.Errorf("making a private folder for the copy: %w", err)
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			slog.Warn("safe-mode: couldn't remove the private copy", "component", "safemode", "dir", dir, "error", rmErr)
		}
	}()
	copyPath := filepath.Join(dir, "copy.db") // a private copy, never the data folder's
	if err := copyFile(path, copyPath); err != nil {
		return err
	}
	if err := copyFile(path+"-wal", copyPath+"-wal"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	uri, err := sqlitefile.URI(copyPath, "mode=rw")
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	return read(db)
}

func copyFile(from, to string) error {
	in, err := os.Open(from) // #nosec G304 -- the data folder's own database, named by HOPS
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- in HOPS's own private temporary folder
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("copying %s: %w", filepath.Base(from), err)
	}
	return out.Close()
}

// ServeListener serves the help page on ln (the updating page's, handed over: Updating.Handover) until ctx is
// done, and closes it then.
func ServeListener(ctx context.Context, ln net.Listener, e *UnsafeStartError, opts Options) error {
	h := Handler(e, opts)
	if opts.Front != nil {
		h = opts.Front(h)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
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

package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/template"
	"time"
	"unicode"

	"github.com/weaversgrainthorpe/HOPS/internal/helperbundle"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// Putting the HOPS helper on a computer (Settings › HOPS helpers › Add a
// computer). The admin copies one line; it fetches an install script from
// HOPS, which downloads the helper (bundled in this binary, internal/
// helperbundle) and runs its install with the pairing code:
//
//   - GET /api/helpers/install.sh?code=…  (Linux; `curl … | sh`)
//   - GET /api/helpers/install.ps1?code=… (Windows PowerShell)
//   - GET /api/helpers/uninstall.ps1 (Windows uninstall; fixed text, no code)
//   - GET /api/helpers/download/<file>?code=… (the helper itself)
//
// A pairing code that is unused and under an hour old opens them; checking
// it doesn't use it (pairing does). An update line carries an update key
// instead (?update= on the scripts, ?key= on the download): signed by HOPS,
// good for an hour, it fetches the helper but can't pair anything, and its
// script installs without a code, so the computer keeps its pairing. A
// download also opens to a signed-in admin.
//
// Every value put into a script (the HOPS address for helpers, the code,
// the download addresses) is quoted for its shell, so no character in them
// can change the script. The request log records paths only, never the
// query, so codes and keys are not logged.

const (
	helperDownloadPrefix = "/api/helpers/download/"
	// helperAddressKey is the app_settings row holding the HOPS address for
	// helpers (set in Settings › HOPS helpers).
	helperAddressKey   = "helpers.address"
	helperAddressLimit = 512
	// installScriptsPerMinute bounds install-script fetches per client, so
	// guessing pairing codes through the script URL is not free.
	installScriptsPerMinute = 30
	helperUpdateLife        = time.Hour
	// helperDownloadsPerMinute: helper downloads per client per minute
	// (each is a ~10 MB decompression, real work on a Pi Zero).
	helperDownloadsPerMinute = 10
	helperKeySecret          = "helper_update_hmac" // #nosec G101 -- a row name, not a secret; the key itself is random per install
)

// What the scripts and the download say when they can't go on.
const (
	helperCodeUsedText   = "This line has been used or is over an hour old. Get a new one in HOPS: Settings › HOPS helpers › Add a computer."
	helperNoCodeText     = "This line has no pairing code. Get a line in HOPS: Settings › HOPS helpers › Add a computer."
	helperUpdateOldText  = "This update line is over an hour old, or isn't from this HOPS. Get a new one in HOPS: Settings › HOPS helpers."
	helperBothText       = "This line has both a pairing code and an update key. Copy the line again from HOPS: Settings › HOPS helpers."
	helperNoAddressText  = "HOPS has no address for helpers yet. Set it in HOPS: Settings › HOPS helpers › Add a computer."
	helperCheckFailText  = "HOPS couldn't check this line. See HOPS's log (Settings › Logs)."
	helperDownloadNeeds  = "This download needs a line from HOPS that is under an hour old: Settings › HOPS helpers › Add a computer."
	helperAddressBadText = "The HOPS address for helpers must be a full http:// or https:// address, like http://hops.example.lan:8080, with nothing after the address but an optional path."
)

//go:embed helper_install.sh.tmpl
var installShText string

//go:embed helper_install.ps1.tmpl
var installPs1Text string

// The uninstall script is the same for every request: nothing is put into it.
//
//go:embed helper_uninstall.ps1
var uninstallPs1Text string

var installFuncs = template.FuncMap{"shq": shellQuote, "psq": psQuote}

var (
	installShTmpl  = template.Must(template.New("install.sh").Funcs(installFuncs).Parse(installShText))
	installPs1Tmpl = template.Must(template.New("install.ps1").Funcs(installFuncs).Parse(installPs1Text))
)

// shellQuote quotes s for a POSIX shell: inside single quotes nothing is
// special, and each ' is closed, escaped and reopened (quote, backslash, quote, quote).
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// psQuote quotes s for PowerShell: inside single quotes only a single quote
// is special, and PowerShell takes the curly ones (‘ ’ ‚ ‛) as single quotes
// too; each is doubled.
func psQuote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		switch r {
		case '\'', '‘', '’', '‚', '‛':
			b.WriteRune(r)
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

// normalizeHelperAddress checks an address for helpers: empty (none set),
// or http(s)://host[:port][/path] with no user, query or fragment. It
// comes back without a trailing slash.
func normalizeHelperAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if len(s) > helperAddressLimit {
		return "", errors.New(helperAddressBadText)
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", errors.New(helperAddressBadText)
		}
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(s, "#") {
		return "", errors.New(helperAddressBadText)
	}
	return strings.TrimRight(s, "/"), nil
}

// helperAddress is the HOPS address for helpers, "" when none is set.
func (r *Router) helperAddress() (string, error) {
	var v string
	err := r.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, helperAddressKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the HOPS address for helpers: %w", err)
	}
	return v, nil
}

func (r *Router) setHelperAddress(v string) error {
	_, err := r.db.Exec(`INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, datetime('now'))
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, helperAddressKey, v)
	if err != nil {
		return fmt.Errorf("saving the HOPS address for helpers: %w", err)
	}
	return nil
}

// ---- update keys ----

func (r *Router) helperUpdateSecret() ([]byte, error) {
	r.helperKeyMu.Lock()
	defer r.helperKeyMu.Unlock()
	if r.helperKey == nil {
		key, err := loadServerSecret(r.db, helperKeySecret)
		if err != nil {
			return nil, err
		}
		r.helperKey = key
	}
	return r.helperKey, nil
}

func updateKeyMAC(secret []byte, expiry int64) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("hops-helper-update-v1\x00" + strconv.FormatInt(expiry, 10))) // #nosec G104 -- hash.Hash.Write never returns an error
	return mac.Sum(nil)
}

// updateKeyFor makes an update key good until expires: "<unix>.<hex HMAC>".
func updateKeyFor(secret []byte, expires time.Time) string {
	exp := expires.Unix()
	return strconv.FormatInt(exp, 10) + "." + hex.EncodeToString(updateKeyMAC(secret, exp))
}

// updateKeyValid: key was made by this HOPS and hasn't expired. The
// signature is checked first (constant time); an expiry further away than a
// key is ever made for is refused.
func updateKeyValid(secret []byte, key string, now time.Time) bool {
	expStr, sigHex, ok := strings.Cut(key, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || strconv.FormatInt(exp, 10) != expStr {
		return false
	}
	sig, err := hex.DecodeString(sigHex)
	if err != nil || !hmac.Equal(sig, updateKeyMAC(secret, exp)) {
		return false
	}
	return now.Unix() < exp && exp <= now.Add(helperUpdateLife+time.Minute).Unix()
}

// ---- the line's credential ----

// lineAuth is what a script or download request carries.
type lineAuth struct {
	code, key string
}

// checkLine says whether the code (or update key) opens a script or
// download: ok, or the status and words to refuse with. A refused line is
// 403, not 401: there is no sign-in to offer, and wget drops a 401's body
// (the words saying why) where it passes a 403's on.
func (r *Router) checkLine(a lineAuth) (status int, why string) {
	switch {
	case a.code != "" && a.key != "":
		return http.StatusBadRequest, helperBothText
	case a.code != "":
		ok, err := r.helperStore.CodeCheck(a.code, time.Now())
		if err != nil {
			slog.Error("couldn't check a pairing code", "component", "helpers", "error", err)
			return http.StatusInternalServerError, helperCheckFailText
		}
		if !ok {
			return http.StatusForbidden, helperCodeUsedText
		}
		return http.StatusOK, ""
	case a.key != "":
		secret, err := r.helperUpdateSecret()
		if err != nil {
			slog.Error("couldn't load the update-key secret", "component", "helpers", "error", err)
			return http.StatusInternalServerError, helperCheckFailText
		}
		if !updateKeyValid(secret, a.key, time.Now()) {
			return http.StatusForbidden, helperUpdateOldText
		}
		return http.StatusOK, ""
	default:
		return http.StatusForbidden, helperNoCodeText
	}
}

// bundleProblem is why there are no downloads to give ("" when ready).
func (r *Router) bundleProblem() string {
	b := r.helperBundle
	if b != nil && b.State == helperbundle.Ready {
		return ""
	}
	if b != nil && b.Problem != "" {
		return b.Problem
	}
	return helperbundle.NoBundleMessage
}

func plainText(w http.ResponseWriter, status int, text string) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text)
}

// ---- the install scripts ----

type scriptFile struct {
	Arch   string // install.ps1: amd64, arm64; install.sh: linux-amd64, darwin-arm64, …
	Match  string // Windows: PROCESSOR_ARCHITECTURE's name for it
	URL    string
	SHA256 string
}

type scriptData struct {
	Version string
	Address string
	Code    string // "" for an update
	Files   []scriptFile
}

// handleHelperInstallScript serves install.sh or install.ps1. Refusals
// are worded for the person at the terminal: install.sh's are a tiny script
// that prints the words and fails (the line pipes the answer to sh),
// install.ps1's are the plain words (PowerShell shows them).
func (r *Router) handleHelperInstallScript(w http.ResponseWriter, req *http.Request) {
	windows := strings.HasSuffix(req.URL.Path, ".ps1")
	refuse := func(status int, text string) {
		if windows {
			plainText(w, status, text+"\n")
			return
		}
		plainText(w, status, "printf '%s\\n' "+shellQuote(text)+" >&2\nexit 1\n")
	}
	if !r.scriptLimiter.Allow(r.clientIP(req)) {
		refuse(http.StatusTooManyRequests, "Too many install lines from here in the last minute. Wait a minute, then run the line again.")
		return
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		refuse(http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	q := req.URL.Query()
	a := lineAuth{code: strings.TrimSpace(q.Get("code")), key: strings.TrimSpace(q.Get("update"))}
	if status, why := r.checkLine(a); why != "" {
		refuse(status, why)
		return
	}
	if p := r.bundleProblem(); p != "" {
		refuse(http.StatusNotFound, p)
		return
	}
	addr, err := r.helperAddress()
	if err != nil {
		slog.Error("couldn't read the HOPS address for helpers", "component", "helpers", "error", err)
		refuse(http.StatusInternalServerError, helperCheckFailText)
		return
	}
	if addr == "" {
		refuse(http.StatusConflict, helperNoAddressText)
		return
	}

	query := url.Values{}
	if a.code != "" {
		query.Set("code", a.code)
	} else {
		query.Set("key", a.key)
	}
	data := scriptData{Version: r.helperBundle.Version, Address: addr, Code: a.code}
	for _, f := range r.helperBundle.Files {
		// install.ps1 picks among the Windows downloads by processor;
		// install.sh among the Linux and macOS ones by os-processor.
		arch := f.Arch
		if windows != (f.OS == "windows") {
			continue
		}
		if !windows {
			arch = f.OS + "-" + f.Arch
		}
		data.Files = append(data.Files, scriptFile{
			Arch:   arch,
			Match:  strings.ToUpper(f.Arch),
			URL:    addr + helperDownloadPrefix + url.PathEscape(f.Name) + "?" + query.Encode(),
			SHA256: f.SHA256,
		})
	}
	tmpl := installShTmpl
	if windows {
		tmpl = installPs1Tmpl
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		slog.Error("couldn't make an install script", "component", "helpers", "error", err)
		refuse(http.StatusInternalServerError, "HOPS couldn't make the install script. See HOPS's log (Settings › Logs).")
		return
	}
	plainText(w, http.StatusOK, buf.String())
}

// handleHelperUninstallScript: GET /api/helpers/uninstall.ps1, the Windows
// uninstall line's script. It needs no code or key, on purpose: it is a fixed
// text with nothing from HOPS in it (no address, no secret, nothing from the
// request), and all it does is ask Windows for administrator and run the
// helper program already on that computer with "uninstall". Anyone who can
// reach it could do exactly that by hand, so it opens nothing; the fetch is
// rate-limited like the install scripts, and served the same way (no-store,
// nosniff).
func (r *Router) handleHelperUninstallScript(w http.ResponseWriter, req *http.Request) {
	if !r.scriptLimiter.Allow(r.clientIP(req)) {
		plainText(w, http.StatusTooManyRequests, "Too many uninstall lines from here in the last minute. Wait a minute, then run the line again.\n")
		return
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		plainText(w, http.StatusMethodNotAllowed, "Method not allowed.\n")
		return
	}
	plainText(w, http.StatusOK, uninstallPs1Text)
}

// ---- the download ----

// handleHelperDownload: GET /api/helpers/download/<file> with ?code=, ?key=
// or an admin session. The helper is decompressed as it is sent, so it is
// never all in memory (Pi Zero).
func (r *Router) handleHelperDownload(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		plainText(w, http.StatusMethodNotAllowed, "Method not allowed.\n")
		return
	}
	name := strings.TrimPrefix(req.URL.Path, helperDownloadPrefix)
	if !r.downloadLimiter.Allow(r.clientIP(req)) {
		plainText(w, http.StatusTooManyRequests, "Too many HOPS helper downloads from here in the last minute. Wait a minute, then run the line again.\n")
		return
	}
	if !r.hasAdminSession(req) {
		q := req.URL.Query()
		a := lineAuth{code: strings.TrimSpace(q.Get("code")), key: strings.TrimSpace(q.Get("key"))}
		if a.code == "" && a.key == "" {
			plainText(w, http.StatusForbidden, helperDownloadNeeds+"\n")
			return
		}
		if status, why := r.checkLine(a); why != "" {
			plainText(w, status, why+"\n")
			return
		}
	}
	if p := r.bundleProblem(); p != "" {
		plainText(w, http.StatusNotFound, p+"\n")
		return
	}
	f, ok := r.helperBundle.Find(name)
	if !ok {
		plainText(w, http.StatusNotFound, fmt.Sprintf("There is no HOPS helper download called %s in this HOPS.\n", strconv.Quote(name)))
		return
	}
	rc, err := r.helperBundle.Open(f)
	if err != nil {
		slog.Error("couldn't open a HOPS helper download", "component", "helpers", "file", f.Name, "error", err)
		plainText(w, http.StatusInternalServerError, "HOPS can't read the HOPS helper download "+f.Name+". See HOPS's log (Settings › Logs).\n")
		return
	}
	defer rc.Close()

	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="`+f.Name+`"`)
	h.Set("Content-Length", strconv.FormatInt(f.Size, 10))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if req.Method == http.MethodHead {
		return
	}
	// A short or damaged stream is logged; the client gets fewer bytes than
	// Content-Length (and the script's checksum fails), never a "good" file.
	n, err := io.Copy(w, rc)
	if err != nil {
		slog.Warn("a HOPS helper download stopped part way", "component", "helpers", "file", f.Name, "sent", n, "error", err)
	} else if n != f.Size {
		slog.Error("a HOPS helper download wasn't the size its manifest says", "component", "helpers", "file", f.Name, "sent", n, "want", f.Size)
	}
}

// hasAdminSession: the request carries a valid session that isn't held back
// by a forced password change (the same test authMiddleware makes).
func (r *Router) hasAdminSession(req *http.Request) bool {
	sid := extractSessionID(req)
	if sid == "" {
		return false
	}
	userID, err := r.authService.ValidateSession(sid)
	if err != nil {
		return false
	}
	mustChange, err := r.authService.MustChangePassword(userID)
	return err == nil && !mustChange
}

// ---- Settings › HOPS helpers (admin) ----

type helperDownloadView struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type helperInstallInfo struct {
	HOPSVersion string `json:"hopsVersion"`
	// HelperAddress is the HOPS address for helpers; "" until set (the
	// page offers the browser's own address).
	HelperAddress string `json:"helperAddress"`
	Downloads     struct {
		Available bool                 `json:"available"`
		Problem   string               `json:"problem,omitempty"`
		Version   string               `json:"version,omitempty"`
		Files     []helperDownloadView `json:"files"`
	} `json:"downloads"`
	// UpdateKey opens update lines (scripts and downloads, never pairing)
	// until UpdateKeyExpiresAt.
	UpdateKey          string    `json:"updateKey"`
	UpdateKeyExpiresAt time.Time `json:"updateKeyExpiresAt"`
}

// handleHelperInstallInfo: GET /api/helpers/install-info.
func (r *Router) handleHelperInstallInfo(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	var out helperInstallInfo
	out.HOPSVersion = version.String()
	addr, err := r.helperAddress()
	if err != nil {
		slog.Error("couldn't read the HOPS address for helpers", "component", "helpers", "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't read the HOPS address for helpers. See HOPS's log.")
		return
	}
	out.HelperAddress = addr
	out.Downloads.Files = []helperDownloadView{}
	if p := r.bundleProblem(); p != "" {
		out.Downloads.Problem = p
	} else {
		out.Downloads.Available = true
		out.Downloads.Version = r.helperBundle.Version
		for _, f := range r.helperBundle.Files {
			out.Downloads.Files = append(out.Downloads.Files, helperDownloadView{OS: f.OS, Arch: f.Arch, File: f.Name, Size: f.Size, SHA256: f.SHA256})
		}
	}
	secret, err := r.helperUpdateSecret()
	if err != nil {
		slog.Error("couldn't load the update-key secret", "component", "helpers", "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't make an update line. See HOPS's log.")
		return
	}
	exp := time.Now().Add(helperUpdateLife).UTC().Truncate(time.Second)
	out.UpdateKey, out.UpdateKeyExpiresAt = updateKeyFor(secret, exp), exp
	writeJSON(w, out)
}

// handleHelperAddress: PUT /api/helpers/address {"helperAddress": "…"}.
func (r *Router) handleHelperAddress(w http.ResponseWriter, req *http.Request) {
	var body struct {
		HelperAddress *string `json:"helperAddress"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096)).Decode(&body); err != nil || body.HelperAddress == nil {
		writeCode(w, http.StatusBadRequest, "bad-request", `Send {"helperAddress": "…"}.`)
		return
	}
	addr, err := normalizeHelperAddress(*body.HelperAddress)
	if err != nil {
		writeCode(w, http.StatusBadRequest, "bad-address", err.Error())
		return
	}
	if err := r.setHelperAddress(addr); err != nil {
		slog.Error("couldn't save the HOPS address for helpers", "component", "helpers", "error", err)
		writeCode(w, http.StatusInternalServerError, "server-error", "HOPS couldn't save the address. See HOPS's log.")
		return
	}
	slog.Info("HOPS address for helpers set", "component", "helpers", "address", addr)
	writeJSON(w, map[string]string{"helperAddress": addr})
}

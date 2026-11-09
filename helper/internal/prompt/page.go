package prompt

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// PagePrefix is where the helper's own prompt pages are served.
const PagePrefix = "/v1/ui/"

// Pages is the fallback for computers without a native dialog: a one-time
// page on 127.0.0.1 at /v1/ui/<nonce>, opened in the browser. It serves the
// Allow/Deny question and a folder browser that lists folders only.
//
// Each page has a random 128-bit nonce, answers once, refuses posts from any
// other origin and can't be framed.
type Pages struct {
	open func(url string) error
	wait time.Duration

	mu      sync.Mutex
	base    string // http://127.0.0.1:<port>
	pending map[string]*pageReq
}

type pageReq struct {
	kind   string // allow | folder
	origin string // allow: the HOPS address asking
	start  string // folder: where browsing starts
	answer chan pageAnswer
}

type pageAnswer struct {
	allow     bool
	folder    string
	cancelled bool
}

// NewPages returns page prompts that call open with each page's address.
func NewPages(open func(url string) error) *Pages {
	return &Pages{open: open, wait: AnswerTime, pending: map[string]*pageReq{}}
}

// SetBase sets the helper's own address, http://127.0.0.1:<port>, once the
// port is known.
func (p *Pages) SetBase(base string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.base = strings.TrimSuffix(base, "/")
}

// AskAllow shows the Allow/Deny page and waits for the answer.
func (p *Pages) AskAllow(origin string) (bool, error) {
	return p.askAllowBy(origin, time.Time{})
}

// ChooseFolder shows the folder browser and waits for a choice.
func (p *Pages) ChooseFolder(start string) (string, error) {
	return p.chooseFolderBy(start, time.Time{})
}

// askAllowBy is AskAllow that also gives up at deadline (zero: none), for a
// page that is the last of several ways to ask within one time limit.
func (p *Pages) askAllowBy(origin string, deadline time.Time) (bool, error) {
	a, err := p.ask(&pageReq{kind: "allow", origin: origin}, deadline)
	return a.allow, err
}

func (p *Pages) chooseFolderBy(start string, deadline time.Time) (string, error) {
	if start == "" || !filepath.IsAbs(start) {
		start, _ = os.UserHomeDir()
	}
	a, err := p.ask(&pageReq{kind: "folder", start: start}, deadline)
	if err != nil {
		return "", err
	}
	if a.cancelled {
		return "", ErrCancelled
	}
	return a.folder, nil
}

// ask opens the page and waits for its answer, for p.wait or until
// deadline, whichever is sooner.
func (p *Pages) ask(req *pageReq, deadline time.Time) (pageAnswer, error) {
	wait := p.wait
	if !deadline.IsZero() {
		if left := time.Until(deadline); left < wait {
			wait = left
		}
	}
	if wait <= 0 {
		return pageAnswer{}, ErrNoAnswer
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return pageAnswer{}, err
	}
	nonce := hex.EncodeToString(b)
	req.answer = make(chan pageAnswer, 1)

	p.mu.Lock()
	base := p.base
	if base == "" {
		p.mu.Unlock()
		return pageAnswer{}, fmt.Errorf("the helper's page isn't ready yet")
	}
	p.pending[nonce] = req
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.pending, nonce)
		p.mu.Unlock()
	}()

	u := base + PagePrefix + nonce
	if err := p.open(u); err != nil {
		return pageAnswer{}, fmt.Errorf("couldn't open the helper's page in a browser: %w", err)
	}
	select {
	case a := <-req.answer:
		return a, nil
	case <-time.After(wait):
		return pageAnswer{}, ErrNoAnswer
	}
}

// ServeHTTP serves PagePrefix<nonce>.
func (p *Pages) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Frame-Options", "DENY")
	// same-origin, not no-referrer: under no-referrer a browser sends
	// "Origin: null" on the page's own form post, and the post is refused.
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")

	nonce := strings.TrimPrefix(r.URL.Path, PagePrefix)
	p.mu.Lock()
	req := p.pending[nonce]
	base := p.base
	p.mu.Unlock()
	if req == nil || nonce == "" {
		p.render(w, http.StatusNotFound, pageData{Heading: "This page has expired", Message: "Ask again from HOPS if you still need it."})
		return
	}

	switch r.Method {
	case http.MethodGet:
		if req.kind == "allow" {
			p.render(w, http.StatusOK, pageData{Heading: "Allow HOPS to connect?", Message: AllowText(req.origin), Note: ResponsibilityText, Allow: true})
			return
		}
		p.renderFolder(w, http.StatusOK, req, r.URL.Query().Get("path"), "")
	case http.MethodPost:
		if !sameOriginPost(r, base) {
			p.render(w, http.StatusForbidden, pageData{Heading: "Refused", Message: "This answer didn't come from the helper's own page."})
			return
		}
		if err := r.ParseForm(); err != nil {
			p.render(w, http.StatusBadRequest, pageData{Heading: "Couldn't read the answer", Message: err.Error()})
			return
		}
		var a pageAnswer
		switch ans := r.PostForm.Get("answer"); {
		case req.kind == "allow" && ans == "allow":
			a.allow = true
		case req.kind == "allow" && ans == "deny":
		case req.kind == "folder" && ans == "cancel":
			a.cancelled = true
		case req.kind == "folder" && ans == "choose":
			dir := filepath.Clean(r.PostForm.Get("path"))
			if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || !filepath.IsAbs(dir) {
				p.renderFolder(w, http.StatusBadRequest, req, dir, "That isn't a folder this helper can use.")
				return
			}
			a.folder = dir
		default:
			p.render(w, http.StatusBadRequest, pageData{Heading: "Couldn't read the answer", Message: "Unknown answer."})
			return
		}
		p.mu.Lock()
		_, still := p.pending[nonce]
		delete(p.pending, nonce)
		p.mu.Unlock()
		if !still {
			p.render(w, http.StatusNotFound, pageData{Heading: "This page has expired", Message: "Ask again from HOPS if you still need it."})
			return
		}
		req.answer <- a
		p.render(w, http.StatusOK, pageData{Heading: "Done", Message: "You can close this tab and go back to HOPS."})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

type pageData struct {
	Heading, Message string
	Note             string // a smaller line under the message
	Allow            bool
	Folder           *folderView
}

type folderView struct {
	Path, Up, Error string
	Subs            []sub
}

type sub struct{ Name, Path string }

func (p *Pages) renderFolder(w http.ResponseWriter, code int, req *pageReq, dir, problem string) {
	if dir == "" || !filepath.IsAbs(dir) {
		dir = req.start
	}
	dir = filepath.Clean(dir)
	v := &folderView{Path: dir, Error: problem}
	if up := filepath.Dir(dir); up != dir {
		v.Up = up
	}
	ents, err := os.ReadDir(dir)
	if err != nil && v.Error == "" {
		v.Error = fmt.Sprintf("This folder can't be read: %v", err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		if fi, err := os.Stat(full); err == nil && fi.IsDir() {
			v.Subs = append(v.Subs, sub{Name: e.Name(), Path: full})
		}
	}
	sort.Slice(v.Subs, func(i, j int) bool { return strings.ToLower(v.Subs[i].Name) < strings.ToLower(v.Subs[j].Name) })
	p.render(w, code, pageData{Heading: FolderTitle, Folder: v})
}

func (p *Pages) render(w http.ResponseWriter, code int, d pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if code != http.StatusOK {
		w.WriteHeader(code)
	}
	pageTmpl.Execute(w, d)
}

var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en-GB"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>HOPS helper</title>
<style>
:root{color-scheme:light dark;--bg:#f6f7f9;--fg:#1d2330;--card:#fff;--muted:#5b6475;--line:#d9dde5;--accent:#2f6fdf}
@media (prefers-color-scheme:dark){:root{--bg:#14171d;--fg:#e6e9ef;--card:#1d2129;--muted:#9aa3b3;--line:#323844;--accent:#6c9cf0}}
body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.5 system-ui,sans-serif}
main{max-width:34rem;margin:3rem auto;padding:1.5rem;background:var(--card);border:1px solid var(--line);border-radius:12px}
h1{font-size:1.25rem;margin:0 0 .75rem}
p.small{color:var(--muted);font-size:.9rem}
.err{color:#c0392b}
button{font:inherit;padding:.5rem 1.25rem;border-radius:8px;border:1px solid var(--line);background:var(--card);color:var(--fg);cursor:pointer}
button.primary{background:var(--accent);border-color:var(--accent);color:#fff}
.row{display:flex;gap:.75rem;margin-top:1.25rem;flex-wrap:wrap}
ul{list-style:none;padding:0;margin:.5rem 0;max-height:20rem;overflow:auto;border:1px solid var(--line);border-radius:8px}
li a{display:block;padding:.4rem .75rem;color:var(--fg);text-decoration:none;border-bottom:1px solid var(--line)}
li a:hover{background:var(--bg)}
code{word-break:break-all}
</style></head><body><main>
<p class="small">HOPS helper</p>
<h1>{{.Heading}}</h1>
{{if .Message}}<p>{{.Message}}</p>{{end}}
{{if .Note}}<p class="small">{{.Note}}</p>{{end}}
{{if .Allow}}<form method="post" class="row">
<button class="primary" name="answer" value="allow">Allow</button>
<button name="answer" value="deny">Deny</button>
</form>{{end}}
{{with .Folder}}
<p><code>{{.Path}}</code></p>
{{if .Error}}<p class="err">{{.Error}}</p>{{end}}
<ul>
{{if .Up}}<li><a href="?path={{.Up}}">↑ Up one folder</a></li>{{end}}
{{range .Subs}}<li><a href="?path={{.Path}}">{{.Name}}</a></li>{{end}}
</ul>
<form method="post" class="row">
<input type="hidden" name="path" value="{{.Path}}">
<button class="primary" name="answer" value="choose">Choose this folder</button>
<button name="answer" value="cancel">Cancel</button>
</form>
{{end}}
</main></body></html>
`))

// sameOriginPost accepts the page's own form post: Origin is the helper's
// base, or "null" (some browsers, some policies) with Sec-Fetch-Site
// same-origin. The 128-bit nonce in the path is the CSRF secret as well.
func sameOriginPost(r *http.Request, base string) bool {
	switch o := r.Header.Get("Origin"); {
	case o == base:
		return true
	case o == "null":
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	return false
}

package prompt

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pageServer serves Pages and captures the URL each prompt opens.
func pageServer(t *testing.T) (*Pages, *httptest.Server, chan string) {
	t.Helper()
	opened := make(chan string, 4)
	p := NewPages(func(u string) error { opened <- u; return nil })
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	p.SetBase(srv.URL)
	return p, srv, opened
}

func get(t *testing.T, u string) (int, string) {
	t.Helper()
	res, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func post(t *testing.T, u, origin string, form url.Values, hdr ...string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", u, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestPageAllowAndDeny(t *testing.T) {
	for _, c := range []struct {
		answer string
		want   bool
	}{{"allow", true}, {"deny", false}} {
		p, srv, opened := pageServer(t)
		type result struct {
			ok  bool
			err error
		}
		done := make(chan result, 1)
		go func() {
			ok, err := p.AskAllow("http://hops.lan")
			done <- result{ok, err}
		}()
		u := <-opened
		if !strings.HasPrefix(u, srv.URL+"/v1/ui/") {
			t.Fatalf("opened %q", u)
		}
		code, body := get(t, u)
		if code != 200 || !strings.Contains(body, AllowText("http://hops.lan")) || !strings.Contains(body, ResponsibilityText) ||
			!strings.Contains(body, ">Allow<") || !strings.Contains(body, ">Deny<") {
			t.Fatalf("page %d:\n%s", code, body)
		}
		// A post from another site is refused.
		if code := post(t, u, "http://evil.example", url.Values{"answer": {"allow"}}); code != 403 {
			t.Errorf("cross-site post = %d", code)
		}
		if code := post(t, u, srv.URL, url.Values{"answer": {c.answer}}); code != 200 {
			t.Errorf("post = %d", code)
		}
		r := <-done
		if r.err != nil || r.ok != c.want {
			t.Errorf("%s: got %v %v", c.answer, r.ok, r.err)
		}
		// One time only.
		if code, _ := get(t, u); code != 404 {
			t.Errorf("page after answer = %d, want 404", code)
		}
	}
}

func TestPageEscapesOrigin(t *testing.T) {
	p, _, opened := pageServer(t)
	go p.AskAllow(`http://x"><script>alert(1)</script>`)
	_, body := get(t, <-opened)
	if strings.Contains(body, "<script>") {
		t.Error("origin not escaped")
	}
}

func TestPageFolderChooser(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "HOPS actions"), 0o755)
	os.Mkdir(filepath.Join(root, "other"), 0o755)
	os.WriteFile(filepath.Join(root, "file.txt"), nil, 0o644)

	p, srv, opened := pageServer(t)
	done := make(chan string, 1)
	go func() {
		f, err := p.ChooseFolder(root)
		if err != nil {
			f = "ERR " + err.Error()
		}
		done <- f
	}()
	u := <-opened
	_, body := get(t, u)
	if !strings.Contains(body, "HOPS actions") || !strings.Contains(body, "other") || strings.Contains(body, "file.txt") {
		t.Errorf("listing:\n%s", body)
	}
	_, sub := get(t, u+"?path="+url.QueryEscape(filepath.Join(root, "HOPS actions")))
	if !strings.Contains(sub, "Choose this folder") {
		t.Errorf("sub page:\n%s", sub)
	}
	// Not a folder: refused, still waiting.
	if code := post(t, u, srv.URL, url.Values{"answer": {"choose"}, "path": {filepath.Join(root, "file.txt")}}); code != 400 {
		t.Errorf("choosing a file = %d", code)
	}
	want := filepath.Join(root, "HOPS actions")
	if code := post(t, u, srv.URL, url.Values{"answer": {"choose"}, "path": {want}}); code != 200 {
		t.Errorf("choose = %d", code)
	}
	if got := <-done; got != want {
		t.Errorf("chose %q, want %q", got, want)
	}
}

func TestPageFolderCancel(t *testing.T) {
	p, srv, opened := pageServer(t)
	done := make(chan error, 1)
	go func() { _, err := p.ChooseFolder(t.TempDir()); done <- err }()
	post(t, <-opened, srv.URL, url.Values{"answer": {"cancel"}})
	if err := <-done; !errors.Is(err, ErrCancelled) {
		t.Errorf("err = %v", err)
	}
}

func TestPageNoAnswerTimesOut(t *testing.T) {
	p, _, opened := pageServer(t)
	p.wait = 50 * time.Millisecond
	go func() { <-opened }()
	if _, err := p.AskAllow("http://hops.lan"); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("err = %v", err)
	}
}

func TestPageOpenFails(t *testing.T) {
	p := NewPages(func(string) error { return errors.New("no browser") })
	p.SetBase("http://127.0.0.1:1")
	if _, err := p.AskAllow("http://hops.lan"); err == nil || !strings.Contains(err.Error(), "no browser") {
		t.Errorf("err = %v", err)
	}
}

// I1: a real browser posts the page's form with the headers a same-origin
// form navigation gets. Under Referrer-Policy same-origin that is the real
// origin; a browser that still sends "null" also sends Sec-Fetch-Site.
func TestPageAcceptsWhatBrowsersSend(t *testing.T) {
	cases := []struct {
		name string
		hdr  []string
		want int
	}{
		{"real origin", []string{"Origin", "BASE", "Sec-Fetch-Site", "same-origin"}, 200},
		{"null origin, same-origin fetch", []string{"Origin", "null", "Sec-Fetch-Site", "same-origin"}, 200},
		{"null origin alone", []string{"Origin", "null"}, 403},
		{"null origin, cross-site", []string{"Origin", "null", "Sec-Fetch-Site", "cross-site"}, 403},
		{"other origin", []string{"Origin", "http://evil.example", "Sec-Fetch-Site", "same-origin"}, 403},
		{"no origin", nil, 403},
	}
	for _, c := range cases {
		p, srv, opened := pageServer(t)
		go p.AskAllow("http://hops.lan")
		u := <-opened
		res, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if rp := res.Header.Get("Referrer-Policy"); rp != "same-origin" {
			t.Errorf("Referrer-Policy %q: a form post would send Origin null", rp)
		}
		hdr := append([]string(nil), c.hdr...)
		for i := range hdr {
			if hdr[i] == "BASE" {
				hdr[i] = srv.URL
			}
		}
		req, _ := http.NewRequest("POST", u, strings.NewReader("answer=deny"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != c.want {
			t.Errorf("%s: %d, want %d", c.name, res.StatusCode, c.want)
		}
	}
}

// The Allow question says whose the scripts are and who answers for them
// (Jonathan, 2026-11-09): on every platform's Allow step.
func TestAllowMessageStatesResponsibility(t *testing.T) {
	m := AllowMessage("http://hops.lan")
	if !strings.HasPrefix(m, AllowText("http://hops.lan")) || !strings.Contains(m, ResponsibilityText) {
		t.Errorf("AllowMessage = %q", m)
	}
	for _, w := range []string{"yours", "HOPS only runs them", "safe, correct and robust", "whoever wrote it"} {
		if !strings.Contains(ResponsibilityText, w) {
			t.Errorf("ResponsibilityText lacks %q: %q", w, ResponsibilityText)
		}
	}
}

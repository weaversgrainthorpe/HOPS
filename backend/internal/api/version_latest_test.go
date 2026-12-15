package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// fakeGitHubAPI answers in place of GitHub: no test sends a real request.
type fakeGitHubAPI struct {
	calls atomic.Int32
	tag   string
}

func (f *fakeGitHubAPI) RoundTrip(req *http.Request) (*http.Response, error) {
	f.calls.Add(1)
	body := `{"tag_name":"` + f.tag + `"}`
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

type latestAnswer struct {
	State   string `json:"state"`
	Latest  string `json:"latest"`
	URL     string `json:"url"`
	Error   string `json:"error"`
	Stale   bool   `json:"stale"`
	Current string `json:"current"`
}

func getLatest(t *testing.T, h http.Handler, req *http.Request) (int, latestAnswer) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var a latestAnswer
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
			t.Fatalf("answer %q: %v", w.Body.String(), err)
		}
	}
	return w.Code, a
}

// A read (signed out or signed in) never makes HOPS ask GitHub; only Check now does,
// and the answer is then kept and shown to every reader.
func TestVersionLatestPublicRead(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	gh := &fakeGitHubAPI{tag: "v99.0.0"}
	r.SetVersionCheckClient(&http.Client{Transport: gh})
	token, csrf := loginTestUserWithCSRF(t, h)

	for _, tok := range []string{"", token, "not-a-session"} {
		for i := 0; i < 5; i++ {
			req := httptest.NewRequest("GET", "/api/version/latest", nil)
			if tok != "" {
				req = authedRequest("GET", "/api/version/latest", nil, tok, "")
			}
			code, a := getLatest(t, h, req)
			if code != 200 || a.State != "never" || a.Latest != "" {
				t.Fatalf("before any check: %d %+v", code, a)
			}
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := gh.calls.Load(); n != 0 {
		t.Fatalf("reads sent %d requests to GitHub", n)
	}
	code, a := getLatest(t, h, authedRequest("POST", "/api/version/latest", nil, token, csrf))
	if code != 200 || a.State != "newer" || a.Latest != "99.0.0" || a.URL != "https://github.com/weaversgrainthorpe/HOPS/releases/tag/v99.0.0" {
		t.Fatalf("Check now: %d %+v", code, a)
	}
	for i := 0; i < 5; i++ {
		if _, b := getLatest(t, h, httptest.NewRequest("GET", "/api/version/latest", nil)); b.State != "newer" || b.Latest != "99.0.0" {
			t.Fatalf("signed out after the check: %+v", b)
		}
	}
	if n := gh.calls.Load(); n != 1 {
		t.Fatalf("%d requests to GitHub, want 1", n)
	}
}

// A test router has no client until one is set: Check now fails visibly and
// never reaches GitHub.
func TestVersionLatestNoClientInTests(t *testing.T) {
	_, h, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	token, csrf := loginTestUserWithCSRF(t, h)
	if code, a := getLatest(t, h, authedRequest("POST", "/api/version/latest", nil, token, csrf)); code != 200 || a.State != "failed" || a.Error == "" {
		t.Fatalf("got %d %+v", code, a)
	}
}

func TestVersionCheckNowAuthAndLimit(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	gh := &fakeGitHubAPI{tag: "v99.0.0"}
	r.SetVersionCheckClient(&http.Client{Transport: gh})

	// Signed out: refused, nothing sent.
	if code, _ := getLatest(t, h, httptest.NewRequest("POST", "/api/version/latest", nil)); code != http.StatusUnauthorized {
		t.Fatalf("signed-out Check now: %d, want 401", code)
	}
	token, csrf := loginTestUserWithCSRF(t, h)
	// Signed in without the CSRF token: refused.
	if code, _ := getLatest(t, h, authedRequest("POST", "/api/version/latest", nil, token, "")); code != http.StatusForbidden {
		t.Fatalf("Check now without CSRF: %d, want 403", code)
	}
	if n := gh.calls.Load(); n != 0 {
		t.Fatalf("%d requests sent by refused Check nows", n)
	}

	code, a := getLatest(t, h, authedRequest("POST", "/api/version/latest", nil, token, csrf))
	if code != 200 || a.State != "newer" || gh.calls.Load() != 1 {
		t.Fatalf("Check now: %d %+v (%d requests)", code, a, gh.calls.Load())
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/version/latest", nil, token, csrf))
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "less than a minute ago") {
		t.Fatalf("second Check now within a minute: %d %s", w.Code, w.Body.String())
	}
	if n := gh.calls.Load(); n != 1 {
		t.Fatalf("%d requests, want 1", n)
	}
	// Other writes are not allowed.
	if code, _ := getLatest(t, h, authedRequest("DELETE", "/api/version/latest", nil, token, csrf)); code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE: %d", code)
	}
}

func TestVersionLatestRateLimited(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	r.SetVersionCheckClient(&http.Client{Transport: &fakeGitHubAPI{tag: "v1.0.0"}})
	var last int
	for i := 0; i <= versionLatestPerMinute; i++ {
		last, _ = getLatest(t, h, httptest.NewRequest("GET", "/api/version/latest", nil))
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("read %d over the limit: %d, want 429", versionLatestPerMinute+1, last)
	}
}

// Phase 3.12 b3a: Check now's answer is kept in hops.db's version_check row (the store's), never in the old copy,
// so a restart shows it again.
func TestVersionCheckKeptInTheStore(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	r.SetVersionCheckClient(&http.Client{Transport: &fakeGitHubAPI{tag: "v99.0.0"}})
	token, csrf := loginTestUserWithCSRF(t, h)
	if code, a := getLatest(t, h, authedRequest("POST", "/api/version/latest", nil, token, csrf)); code != 200 || a.State != "newer" {
		t.Fatalf("Check now: %d %+v", code, a)
	}
	v, err := store.ReadVersionCheck(context.Background(), storeDB)
	if err != nil || v.LastTry != "ok" || v.LatestVersion != "99.0.0" {
		t.Fatalf("hops.db's version check: %+v %v", v, err)
	}
	var n int
	if err := r.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'version_check'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the old copy has a version_check table (%d, %v)", n, err)
	}
}

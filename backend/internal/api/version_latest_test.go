package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

// waitLatest polls the GET (signed in with token, or signed out with "") until
// any check it started has ended.
func waitLatest(t *testing.T, h http.Handler, token string) latestAnswer {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		req := httptest.NewRequest("GET", "/api/version/latest", nil)
		if token != "" {
			req = authedRequest("GET", "/api/version/latest", nil, token, "")
		}
		code, a := getLatest(t, h, req)
		if code != http.StatusOK {
			t.Fatalf("GET /api/version/latest: %d", code)
		}
		if a.State != "checking" {
			return a
		}
		if time.Now().After(deadline) {
			t.Fatal("still checking after 5 s")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestVersionLatestPublicRead(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	gh := &fakeGitHubAPI{tag: "v99.0.0"}
	r.SetVersionCheckClient(&http.Client{Transport: gh})

	// Signed out: readable, but it never makes HOPS ask GitHub.
	if a := waitLatest(t, h, ""); a.State != "failed" || a.Error != "HOPS hasn't asked GitHub yet" || gh.calls.Load() != 0 {
		t.Fatalf("signed out, before any check: %+v (%d requests)", a, gh.calls.Load())
	}
	token := loginTestUser(t, h)
	a := waitLatest(t, h, token) // a signed-in admin's read asks
	if a.State != "newer" || a.Latest != "99.0.0" || a.URL != "https://github.com/weaversgrainthorpe/HOPS/releases/tag/v99.0.0" {
		t.Fatalf("got %+v", a)
	}
	// Answered from memory: one request however often it is read.
	for i := 0; i < 5; i++ {
		waitLatest(t, h, token)
		if b := waitLatest(t, h, ""); b.State != "newer" || b.Latest != "99.0.0" {
			t.Fatalf("signed out after the check: %+v", b)
		}
	}
	if n := gh.calls.Load(); n != 1 {
		t.Fatalf("%d requests to GitHub, want 1", n)
	}
}

// A test router has no client until one is set: a check fails visibly and
// never reaches GitHub.
func TestVersionLatestNoClientInTests(t *testing.T) {
	_, h, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	if a := waitLatest(t, h, loginTestUser(t, h)); a.State != "failed" || a.Error == "" {
		t.Fatalf("got %+v", a)
	}
}

func TestVersionLatestOffSendsNothing(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, "", nil, map[string]string{"updates.check_github": "false"}, t.TempDir())
	gh := &fakeGitHubAPI{tag: "v99.0.0"}
	r.SetVersionCheckClient(&http.Client{Transport: gh})
	token, csrf := loginTestUserWithCSRF(t, h)
	for _, tok := range []string{"", token} {
		if a := waitLatest(t, h, tok); a.State != "off" || a.Latest != "" {
			t.Fatalf("got %+v", a)
		}
	}
	if code, a := getLatest(t, h, authedRequest("POST", "/api/version/latest", nil, token, csrf)); code != 200 || a.State != "off" {
		t.Fatalf("Check now while off: %d %+v", code, a)
	}
	if n := gh.calls.Load(); n != 0 {
		t.Fatalf("%d requests to GitHub while off", n)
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

// Signed-out reads, however many, never send a request to GitHub; an invalid
// session counts as signed out.
func TestVersionLatestSignedOutNeverAsks(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	gh := &fakeGitHubAPI{tag: "v99.0.0"}
	r.SetVersionCheckClient(&http.Client{Transport: gh})
	for i := 0; i < 10; i++ {
		getLatest(t, h, httptest.NewRequest("GET", "/api/version/latest", nil))
		getLatest(t, h, authedRequest("GET", "/api/version/latest", nil, "not-a-session", ""))
	}
	time.Sleep(50 * time.Millisecond)
	if n := gh.calls.Load(); n != 0 {
		t.Fatalf("signed-out reads sent %d requests to GitHub", n)
	}
	waitLatest(t, h, loginTestUser(t, h))
	if n := gh.calls.Load(); n != 1 {
		t.Fatalf("a signed-in read sent %d requests, want 1", n)
	}
}

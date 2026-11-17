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

// waitLatest polls the public GET until the check it started has ended.
func waitLatest(t *testing.T, h http.Handler) latestAnswer {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		code, a := getLatest(t, h, httptest.NewRequest("GET", "/api/version/latest", nil))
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

	a := waitLatest(t, h) // signed out: readable
	if a.State != "newer" || a.Latest != "99.0.0" || a.URL != "https://github.com/weaversgrainthorpe/HOPS/releases/tag/v99.0.0" {
		t.Fatalf("got %+v", a)
	}
	// Answered from memory: one request however often it is read.
	for i := 0; i < 5; i++ {
		waitLatest(t, h)
	}
	if n := gh.calls.Load(); n != 1 {
		t.Fatalf("%d requests to GitHub, want 1", n)
	}
}

// A test router has no client until one is set: a check fails visibly and
// never reaches GitHub.
func TestVersionLatestNoClientInTests(t *testing.T) {
	_, h, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	if a := waitLatest(t, h); a.State != "failed" || a.Error == "" {
		t.Fatalf("got %+v", a)
	}
}

func TestVersionLatestOffSendsNothing(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, "", nil, map[string]string{"updates.check_github": "false"}, t.TempDir())
	gh := &fakeGitHubAPI{tag: "v99.0.0"}
	r.SetVersionCheckClient(&http.Client{Transport: gh})
	if a := waitLatest(t, h); a.State != "off" || a.Latest != "" {
		t.Fatalf("got %+v", a)
	}
	token, csrf := loginTestUserWithCSRF(t, h)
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

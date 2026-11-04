package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func detectorListRaw(t *testing.T, c *apiClient) string {
	t.Helper()
	req := authedRequest("GET", "/api/discovery/detectors", strings.NewReader(""), c.token, c.csrf)
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	return w.Body.String()
}

func TestCreateDetectorWithPatterns(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{
		"name": "pat-test", "ports": []int{8123},
		"bodyPatterns":   []string{`hello\s+world`},
		"titlePatterns":  []string{`^my app`},
		"headerPatterns": []string{`server: nginx/1\.\d+`},
		"certNames":      []string{"myapp.local"},
		"certPatterns":   []string{`^myapp-\d+`},
	})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	code, got := c.do("GET", "/api/discovery/detectors/"+out["id"].(string), nil)
	if code != http.StatusOK {
		t.Fatalf("get: %d", code)
	}
	for k, want := range map[string]string{
		"bodyPatterns": `hello\s+world`, "titlePatterns": `^my app`,
		"headerPatterns": `server: nginx/1\.\d+`, "certNames": "myapp.local",
		"certPatterns": `^myapp-\d+`,
	} {
		l, _ := got[k].([]interface{})
		if len(l) != 1 || l[0] != want {
			t.Errorf("%s = %v, want [%s]", k, got[k], want)
		}
	}
}

func TestCreateDetectorRefusesEmptyMatchingPattern(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{
		"name": "bad-empty", "ports": []int{8123}, "bodyPatterns": []string{".*"},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 (%v)", code, out)
	}
	if msg, _ := out["error"].(string); !strings.Contains(msg, "matches the empty string") {
		t.Errorf("error = %q", msg)
	}
	if strings.Contains(detectorListRaw(t, c), "bad-empty") {
		t.Error("refused detector was stored")
	}
}

func TestCreateDetectorRefusesBadRegexp(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{
		"name": "bad-re", "ports": []int{8123}, "bodyPatterns": []string{"("},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 (%v)", code, out)
	}
	if msg, _ := out["error"].(string); !strings.Contains(msg, "does not compile") {
		t.Errorf("error = %q", msg)
	}
}

func TestCreateDetectorRefusesMalformedHeaderPattern(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", "/api/discovery/detectors", map[string]interface{}{
		"name": "bad-hdr", "ports": []int{8123}, "headerPatterns": []string{"nocolonhere"},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 (%v)", code, out)
	}
}

func TestOverrideAcceptsCertRules(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("PATCH", "/api/discovery/detectors/core/unifi", map[string]interface{}{
		"name": "UniFi", "ports": []int{8443}, "bodyContains": []string{"unifi"},
		"certNames": []string{"unifi"},
	})
	if code != http.StatusOK {
		t.Fatalf("patch: %d %v", code, out)
	}
	if l, _ := out["certNames"].([]interface{}); len(l) != 1 {
		t.Errorf("certNames = %v", out["certNames"])
	}
}

func TestListBundledHasEmptyArraysNotNull(t *testing.T) {
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	var resp struct {
		Detectors []map[string]json.RawMessage `json:"detectors"`
	}
	if err := json.Unmarshal([]byte(detectorListRaw(t, c)), &resp); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, d := range resp.Detectors {
		var src string
		_ = json.Unmarshal(d["source"], &src)
		if src != "bundled" {
			continue
		}
		n++
		for _, k := range []string{"bodyPatterns", "titlePatterns", "headerPatterns", "certNames", "certPatterns"} {
			if v, ok := d[k]; !ok || string(v) == "null" {
				t.Errorf("bundled %s: %s = %s", d["id"], k, v)
			}
		}
	}
	if n == 0 {
		t.Fatal("no bundled detectors in list (response shape changed?)")
	}
}

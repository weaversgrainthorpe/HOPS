package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A request only a fault in HOPS's own page can send is refused as one (code developer_refusal), so the page says it in
// its own plain words and the log has what was wrong. What a person can do ("the same dashboard") stays a sentence
// (Task 9.10, A10-10).
func TestRequestsOnlyAPageCanGetWrongAreMarked(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	session, csrf := loginTestUserWithCSRF(t, h)
	move := func(change map[string]any) map[string]any {
		b := map[string]any{"mode": "move", "sourceId": "a", "targetId": "b", "nodeIds": []string{"x"}, "target": map[string]any{"tabId": "t"}}
		for k, v := range change {
			b[k] = v
		}
		return b
	}
	undo := func(change map[string]any) map[string]any {
		b := map[string]any{"source": map[string]any{"id": "a", "dashboard": map[string]any{}}, "target": map[string]any{"id": "b", "dashboard": map[string]any{}}}
		for k, v := range change {
			b[k] = v
		}
		return b
	}
	ids := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "i" + strconv.Itoa(i)
		}
		return out
	}
	const transfer, back = "/api/dashboards/transfer", "/api/dashboards/transfer/undo"
	for _, c := range []struct {
		name, method, path string
		body               any
	}{
		{"no mode", "POST", transfer, move(map[string]any{"mode": "swap"})},
		{"no source", "POST", transfer, move(map[string]any{"sourceId": ""})},
		{"tabs and tiles", "POST", transfer, move(map[string]any{"tabIds": []string{"t"}})},
		{"tabs into a tab", "POST", transfer, move(map[string]any{"tabIds": []string{"t"}, "nodeIds": []string{}})},
		{"too many tabs", "POST", transfer, move(map[string]any{"tabIds": ids(configdoc.MaxTabs + 1), "nodeIds": []string{}, "target": map[string]any{}})},
		{"nothing to move", "POST", transfer, move(map[string]any{"nodeIds": []string{}})},
		{"no target tab", "POST", transfer, move(map[string]any{"target": map[string]any{}})},
		{"a tile twice", "POST", transfer, move(map[string]any{"nodeIds": []string{"x", "x"}})},
		{"not a move's body", "POST", transfer, "text"},
		{"undo: no source", "POST", back, undo(map[string]any{"source": map[string]any{}})},
		{"undo: no dashboards", "POST", back, map[string]any{"source": map[string]any{"id": "a"}, "target": map[string]any{"id": "b"}}},
		{"undo: no such kind", "POST", back, undo(map[string]any{"kind": "tiles"})},
		{"undo: another dashboard's id", "POST", back, undo(map[string]any{"format": store.ReadFormat, "source": map[string]any{"id": "a", "dashboard": map[string]any{"id": "z", "name": "Z", "path": "/z", "adminOnly": false, "position": 0, "revision": 1, "tabs": []any{}}}})},
		{"delete: no revision", "DELETE", "/api/dashboards/a", nil},
		{"status of too many tiles", "GET", "/api/status?id=" + strings.Join(ids(MaxStatusBatch+1), "&id="), nil},
	} {
		log := captureLog(t)
		code, body := send(t, h, c.method, c.path, c.body, session, csrf)
		if code != http.StatusBadRequest || body["code"] != devRefusalCode {
			t.Errorf("%s: %d %v, want 400 with code %s", c.name, code, body, devRefusalCode)
		}
		if !strings.Contains(log.String(), "level=WARN") {
			t.Errorf("%s: not in the log: %s", c.name, log.String())
		}
	}
	for _, c := range []struct {
		path string
		body any
	}{{transfer, move(map[string]any{"targetId": "a"})}, {back, undo(map[string]any{"target": map[string]any{"id": "a"}})}} {
		if code, body := send(t, h, "POST", c.path, c.body, session, csrf); code != http.StatusBadRequest || body["code"] != nil ||
			!strings.HasPrefix(body["error"].(string), "That's the same dashboard") {
			t.Errorf("%s, the same dashboard: %d %v", c.path, code, body)
		}
	}
}

// The same for Discovery's Add: its page always sends where the tiles go, whole. A new dashboard's address and a name
// too long are the person's to put right, so they stay sentences (Task 9.44).
func TestAnAddWithoutAWholePlaceIsMarked(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	t.Cleanup(r.discoveryOrch.Stop)
	session, csrf := loginTestUserWithCSRF(t, h)
	named := func(name string) map[string]any { return map[string]any{"name": name} }
	long := strings.Repeat("n", MaxDashboardNameRunes+1)
	for _, c := range []struct {
		name   string
		target map[string]any
		marked bool
	}{
		{"no dashboard", map[string]any{"tabId": "t"}, true},
		{"no tab", map[string]any{"dashboardId": "d"}, true},
		{"a new dashboard with no name", map[string]any{"newDashboard": named(" "), "newTab": named("T")}, true},
		{"a new tab with no name", map[string]any{"dashboardId": "d", "newTab": named(" ")}, true},
		{"a new dashboard with no new tab", map[string]any{"newDashboard": named("Lab"), "tabId": "t"}, true},
		{"a folder in a new tab", map[string]any{"dashboardId": "d", "newTab": named("T"), "folderId": "f"}, true},
		{"an address HOPS uses", map[string]any{"newDashboard": map[string]any{"name": "Lab", "path": "/api/x"}, "newTab": named("T")}, false},
		{"a dashboard's name too long", map[string]any{"newDashboard": named(long), "newTab": named("T")}, false},
		{"a tab's name too long", map[string]any{"dashboardId": "d", "newTab": named(long)}, false},
	} {
		code, body := send(t, h, http.MethodPost, scanAddPath, scanAddBody(c.target, 1), session, csrf)
		if code != http.StatusBadRequest || (body["code"] == devRefusalCode) != c.marked {
			t.Errorf("%s: %d %v, want 400, marked %v", c.name, code, body, c.marked)
		}
	}
}

// Every refusal of a run has its own sentence here: the page shows it, and has none of its own (R28).
func TestEveryRunRefusalHasItsSentence(t *testing.T) {
	said := map[string]string{runErrorText("", ""): "the answer for a code nobody worded"}
	for _, code := range []string{helpers.CodeOffline, helpers.CodeUninstalled, helpers.CodeUnknown, helpers.CodeSignIn, helpers.CodeBusy,
		helpers.CodeRateLimited, helpers.CodeOutdated, helpers.CodeNoRun, helpers.CodeTooMany} {
		w := httptest.NewRecorder()
		writeRunError(w, &helpers.Error{Code: code, Computer: "pgdev"}, true)
		var body struct{ Error, Message string }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error != code || body.Message == "" || said[body.Message] != "" {
			t.Errorf("%s: %s (also %s)", code, w.Body, said[body.Message])
		}
		said[body.Message] = code
	}
}

package api

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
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

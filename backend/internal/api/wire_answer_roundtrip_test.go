package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The config answers are built as Go structs (phase 3.2b step 15a; their browser types are generated from them). The
// JSON a handler sends round-trips through those structs without loss, so no field was quietly dropped by moving
// off the old maps.
func TestConfigAnswersRoundTripThroughTheirStructs(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_messy.v31.json")
	session := loginTestUser(t, h)
	get := func(path, session string) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if session != "" {
			req = authedRequest(http.MethodGet, path, nil, session, "")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	same := func(what string, sent, again []byte) {
		t.Helper()
		var a, b any
		if err := json.Unmarshal(sent, &a); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(again, &b); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s: the answer doesn't round-trip through its struct:\nsent  %s\nagain %s", what, sent, again)
		}
	}
	// A config answer: each dashboard decoded as the struct its `partial` says.
	config := func(body []byte) []byte {
		t.Helper()
		var raw struct {
			Dashboards []json.RawMessage `json:"dashboards"`
		}
		var ans configAnswer
		ans.WireConfig = &store.WireConfig{}
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		var shell struct {
			*store.WireConfig
			adminNoticeParts
			Dashboards []json.RawMessage `json:"dashboards"`
		}
		shell.WireConfig = ans.WireConfig
		if err := dec.Decode(&shell); err != nil {
			t.Fatalf("a field the struct doesn't hold: %v", err)
		}
		ans.adminNoticeParts = shell.adminNoticeParts
		raw.Dashboards = shell.Dashboards
		for _, d := range raw.Dashboards {
			var probe struct {
				Partial bool `json:"partial"`
			}
			_ = json.Unmarshal(d, &probe)
			var v any = &store.WireDashboard{}
			if probe.Partial {
				v = &store.WireIndexEntry{}
			}
			dd := json.NewDecoder(bytes.NewReader(d))
			dd.DisallowUnknownFields()
			if err := dd.Decode(v); err != nil {
				t.Fatalf("a dashboard field the struct doesn't hold: %v", err)
			}
			ans.Dashboards = append(ans.Dashboards, v)
		}
		out, err := json.Marshal(ans)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, c := range []struct{ path, session string }{
		{"/api/config", session}, {"/api/config?dashboard=", session}, {"/api/config", ""}, {"/api/config?dashboard=no-such", session},
	} {
		body := get(c.path, c.session)
		same(c.path+" signed in="+map[bool]string{true: "yes", false: "no"}[c.session != ""], body, config(body))
	}
	// The single-dashboard answer.
	var cfg store.WireConfig
	if err := json.Unmarshal(get("/api/config?dashboard=", session), &cfg); err != nil {
		t.Fatal(err)
	}
	first, _ := cfg.Dashboards[0].(map[string]any)
	for _, who := range []string{session, ""} {
		body := get("/api/config/dashboard/"+first["id"].(string), who)
		var ans store.WireDashboardAnswer
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&ans); err != nil {
			t.Fatalf("a field the struct doesn't hold: %v", err)
		}
		again, err := json.Marshal(ans)
		if err != nil {
			t.Fatal(err)
		}
		same("/api/config/dashboard/{id}", body, again)
	}
}

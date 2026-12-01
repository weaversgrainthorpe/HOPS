package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sort"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The config answers are built as Go structs (phase 3.2b step 15a; their browser types are generated from them).
// This test proves two things, for GET /api/config (signed in and out, a chosen and a missing dashboard) and GET
// /api/config/dashboard/{id} (signed in and out):
//   - the answer's top-level keys are exactly the ones the old map code sent in that case (oldConfigKeys and
//     oldDashboardKeys, written from tables_read.go's tablesView and handleConfigDashboardFromTables and handlers.go's
//     attachNotices as they were before the move): a key dropped from, or added to, a struct fails here;
//   - the JSON sent decodes into the struct with no unknown field and encodes back to the same JSON: the struct holds
//     everything sent, and omitempty drops nothing that was sent.
// partyCycle is true in the dev build only (partycycle_on.go), so the dev-tag run checks it is sent then; allAdminOnly
// is never made true here (an omitempty bool, sent only when true, as before).

// oldConfigKeys is the keys the old map code sent: always, then each with when it was added.
var oldConfigKeys = struct{ always, signedIn, signedOut, onlyWhen []string }{
	always:    []string{"format", "dashboards", "configRevision", "signedOutButtons", "dateStyle", "timeZone"},
	signedIn:  []string{"restartPortWaiting"},                                                   // attachNotices: every signed-in answer, 0 included
	signedOut: []string{"signedOutView"},                                                        // tablesView: every signed-out answer
	onlyWhen:  []string{"partyCycle", "allAdminOnly", "missing", "migrationNotices", "notices"}, // only when true / set / any
}

// oldDashboardKeys is the keys the old single-dashboard map sent: always, and signedOutView only when signed out.
var oldDashboardKeys = []string{"format", "dashboard", "revision", "configRevision"}

// keysOf is body's top-level keys, sorted.
func keysOf(t *testing.T, body []byte) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func joinedSorted(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	sort.Strings(out)
	return out
}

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
	for _, c := range []struct {
		path, session string
		set           []string // the onlyWhen keys this case sends (v2_messy's upgrade leaves the admin a notice)
	}{
		{"/api/config", session, []string{"notices"}}, {"/api/config?dashboard=", session, []string{"notices"}},
		{"/api/config", "", nil}, {"/api/config?dashboard=no-such", session, []string{"missing", "notices"}},
	} {
		body := get(c.path, c.session)
		what := c.path + " signed in=" + map[bool]string{true: "yes", false: "no"}[c.session != ""]
		who := oldConfigKeys.signedOut
		if c.session != "" {
			who = oldConfigKeys.signedIn
		}
		set := c.set
		if partyCycle { // the dev build's constant (partycycle_on.go): sent on every answer, as the old map did
			set = append(slices.Clone(set), "partyCycle")
		}
		if got, want := keysOf(t, body), joinedSorted(oldConfigKeys.always, who, set); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: top-level keys %v, the old map sent %v", what, got, want)
		}
		var lists struct{ Notices, MigrationNotices []any }
		if err := json.Unmarshal(body, &lists); err != nil {
			t.Fatal(err)
		}
		for name, l := range map[string][]any{"notices": lists.Notices, "migrationNotices": lists.MigrationNotices} {
			if slices.Contains(c.set, name) && len(l) == 0 {
				t.Errorf("%s: %s sent empty (the old map sent it only when there were any)", what, name)
			}
		}
		same(what, body, config(body))
	}
	// The single-dashboard answer.
	var cfg store.WireConfig
	if err := json.Unmarshal(get("/api/config?dashboard=", session), &cfg); err != nil {
		t.Fatal(err)
	}
	first, _ := cfg.Dashboards[0].(map[string]any)
	for _, who := range []string{session, ""} {
		body := get("/api/config/dashboard/"+first["id"].(string), who)
		want := joinedSorted(oldDashboardKeys)
		if who == "" {
			want = joinedSorted(oldDashboardKeys, []string{"signedOutView"})
		}
		if got := keysOf(t, body); !reflect.DeepEqual(got, want) {
			t.Errorf("/api/config/dashboard/{id} signed in=%v: top-level keys %v, the old map sent %v", who != "", got, want)
		}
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

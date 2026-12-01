package api

import (
	"bytes"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// The read cases (data rework phase 3.1): for each fixture, the dashboards today's GET /api/config gives (the old
// code, on the document in today's form) and the dashboards the tables give (after start-up's upgrade of the same
// data), side by side. The browser's editor checks its own output over the second (frontend
// src/lib/rework/wireFields.test.ts, review #9: no key outside the generated types after each editor action, and a
// save of an unedited read sends the read less its own fields, byte for byte). Regenerate with `go test ./internal/api -run TestReadCasesFile -update-read-cases`.

var updateReadCases = flag.Bool("update-read-cases", false, "rewrite the frontend's read cases file")

// readCaseFixtures are configdoc's fixtures of every released form (and the Sample), and a 3.2 development build's
// data (testdata/v32_dev.json: wide and side-pinned notes, away addresses, script tiles, a folder without its
// title, and pictures of yours on tabs, tiles, folders and in a slideshow; review 1, finding 8).
var readCaseFixtures = []string{"v2_basic.v31.json", "v2_messy.v31.json", "v3_showcase_export.json", "real_sample.json",
	"real_weavers.json", "v3_full_fields.json", "v32_dev.json"}

const readCasesFile = "testdata/read_cases.generated.json"

func TestReadCasesFile(t *testing.T) {
	type readCase struct {
		Fixture string `json:"fixture"`
		// Pictures: each picture of yours, from its old address to the one the tables serve it at.
		Pictures map[string]string `json:"pictures"`
		Today    any               `json:"today"`
		Wire     any               `json:"wire"`
		// The same, signed out: what a viewer is sent.
		TodaySignedOut any `json:"todaySignedOut"`
		WireSignedOut  any `json:"wireSignedOut"`
	}
	var cases []readCase
	for _, fx := range readCaseFixtures {
		r, h, storeDB := tablesInstall(t, fx)
		session := loginTestUser(t, h)
		read := func(session string) any {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
			if session != "" {
				req = authedRequest(http.MethodGet, "/api/config", nil, session, "")
			}
			h.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", fx, w.Code, w.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			return body["dashboards"]
		}
		wire, wireOut := read(session), read("")
		r.storeDB = nil // today's read, from the old code
		today, todayOut := read(session), read("")
		r.storeDB = storeDB
		raw, _ := json.Marshal(fixtureDocument(t, fx))
		cases = append(cases, readCase{Fixture: fx, Pictures: newPictureAddresses(t, r.config.DataDir, string(raw)), Today: today,
			Wire: wire, TodaySignedOut: todayOut, WireSignedOut: wireOut})
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(cases); err != nil {
		t.Fatal(err)
	}
	path := filepath.FromSlash(readCasesFile)
	if *updateReadCases {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(have, b.Bytes()) {
		t.Fatalf("%s is out of date (%v): run go test ./internal/api -run TestReadCasesFile -update-read-cases, then commit it", readCasesFile, err)
	}
}

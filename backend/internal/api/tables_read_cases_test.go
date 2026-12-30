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

// The read cases: for each fixture, the dashboards GET /api/config gives signed in (the tables, after start-up's
// upgrade of the fixture's data). The browser's editor checks its own output over them (frontend
// src/lib/rework/wireFields.test.ts, review #9: no key outside the generated types after each editor action, and a
// save of an unedited read sends the read less its own fields, byte for byte). Regenerate with
// `go test ./internal/api -run TestReadCasesFile -update-read-cases`.

var updateReadCases = flag.Bool("update-read-cases", false, "rewrite the frontend's read cases file")

// readCaseFixtures are configdoc's fixtures of every released form (and the Sample), and two in this HOPS's layout
// (v3_full_fields.json, and testdata/v32_dev.json: wide and side-pinned notes, away addresses, remote script tiles, a
// folder without its title, and pictures of yours on tabs, tiles, folders and in a slideshow; review 1, finding 8).
var readCaseFixtures = []string{"v2_basic.v31.json", "v2_messy.v31.json", "v3_showcase_export.json", "real_sample.json",
	"real_weavers.json", "v3_full_fields.json", "v32_dev.json"}

const readCasesFile = "testdata/read_cases.generated.json"

func TestReadCasesFile(t *testing.T) {
	type readCase struct {
		Fixture string `json:"fixture"`
		Wire    any    `json:"wire"`
	}
	var cases []readCase
	for _, fx := range readCaseFixtures {
		_, h, _ := tablesInstall(t, fx)
		session := loginTestUser(t, h)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/config", nil, session, ""))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", fx, w.Code, w.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		cases = append(cases, readCase{Fixture: fx, Wire: body["dashboards"]})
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

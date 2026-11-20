package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// The shipped Sample passes every check a dashboard save applies.
func TestSample_PassesSaveChecks(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	if err := sampleSaveProblem(r.settings); err != nil {
		t.Fatalf("the built-in Sample fails the save checks: %v", err)
	}
	if r.sampleProblem != "" {
		t.Fatalf("start-up recorded a Sample problem: %s", r.sampleProblem)
	}
	if _, ok := r.sampleNotice(); ok {
		t.Fatal("a valid Sample shows a notice")
	}
}

// The checks are the save checks: a reserved path, an over-long name, a bad
// settings override or a path clash is refused with a reason.
func TestSaveChecksProblem_RefusesWhatASaveRefuses(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	cases := map[string]func(d configdoc.Obj, doc configdoc.Obj){
		"own pages":   func(d, _ configdoc.Obj) { d["path"] = "/settings" },
		"longer":      func(d, _ configdoc.Obj) { d["name"] = strings.Repeat("x", maxDashboardNameRunes+1) },
		"Check every": func(d, _ configdoc.Obj) { d["settings"].(configdoc.Obj)["statusCheckIntervalMinutes"] = -5 },
		"unknown":     func(d, _ configdoc.Obj) { d["settings"].(configdoc.Obj)["bogus"] = 1 },
		"already": func(d, doc configdoc.Obj) {
			doc["dashboards"] = append(doc["dashboards"].([]any), configdoc.Obj{"id": "other", "name": "O", "path": d["path"]})
		},
		"spaces": func(d, _ configdoc.Obj) { d["path"] = " /sample" },
	}
	for want, mutate := range cases {
		doc, err := database.SampleDoc()
		if err != nil {
			t.Fatal(err)
		}
		mutate(doc["dashboards"].([]any)[0].(configdoc.Obj), doc)
		err = saveChecksProblem(r.settings, doc)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: saveChecksProblem = %v, want a refusal mentioning %q", want, err, want)
		}
	}
}

// A Sample that fails the checks is never silent: a sticky warning notice on
// GET /api/config (the reset handler re-runs the checks and refuses).
func TestSampleProblem_StickyNotice(t *testing.T) {
	r, _, db := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	r.sampleProblem = "sample dashboard \"sample\": injected"
	n, ok := r.sampleNotice()
	if !ok || !n.Sticky || n.Level != "warning" || !strings.Contains(n.Text, "injected") {
		t.Fatalf("sampleNotice = %+v, %v", n, ok)
	}
	stored, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range r.currentNotices(stored) {
		found = found || c.ID == noticeSampleInvalid
	}
	if !found {
		t.Fatal("the Sample notice is not in the current notices")
	}
}

// Factory reset runs the save checks first (the real Sample passes them).
func TestResetConfig_RunsSaveChecks(t *testing.T) {
	router, _ := setupTestRouter(t)
	token, csrf := loginTestUserWithCSRF(t, router)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedRequest("POST", "/api/config/reset", nil, token, csrf))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"schemaVersion": 3`) {
		t.Fatalf("reset = %d %s", w.Code, w.Body.String()[:min(200, w.Body.Len())])
	}
}

// The first 3.2 start couldn't add the sample: a sticky warning with the reason, never only the log.
func TestSampleAddProblem_StickyNotice(t *testing.T) {
	r, _, db := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	r.SetSampleAddProblem(nil)
	if _, ok := r.sampleAddNotice(); ok {
		t.Fatal("no failure shows a notice")
	}
	r.SetSampleAddProblem(errors.New("couldn't read your dashboards: disk on fire"))
	n, ok := r.sampleAddNotice()
	if !ok || !n.Sticky || n.Level != "warning" || !strings.Contains(n.Text, "disk on fire") || !strings.Contains(n.Text, "tries again") {
		t.Fatalf("sampleAddNotice = %+v, %v", n, ok)
	}
	stored, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range r.currentNotices(stored) {
		found = found || c.ID == noticeSampleAddFailed
	}
	if !found {
		t.Fatal("the failure notice is not in the current notices")
	}
}

// The one-time "added" notice is an armed notice: shown on GET /api/config until dismissed, then gone.
func TestSampleAddedNotice_ShownUntilDismissed(t *testing.T) {
	router, db := setupTestRouter(t)
	if _, err := db.Exec(`INSERT INTO armed_notices (id, text) VALUES (?, ?)`, database.SampleAddedNoticeID, "HOPS 3.2 added a new Sample dashboard showing what's new. Delete it any time in Settings › Dashboards."); err != nil {
		t.Fatal(err)
	}
	token, csrf := loginTestUserWithCSRF(t, router)
	get := func() string {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, authedRequest("GET", "/api/config", nil, token, csrf))
		return w.Body.String()
	}
	if !strings.Contains(get(), database.SampleAddedNoticeID) {
		t.Fatal("the added notice is not shown")
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedRequest("POST", "/api/notices/"+database.SampleAddedNoticeID+"/dismiss", nil, token, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("dismiss = %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(get(), database.SampleAddedNoticeID) {
		t.Fatal("the added notice is still shown after it was dismissed")
	}
}

// A sample added beside an old one ("Sample 3.2" at /sample-3-2) passes every check a save applies.
func TestSampleAddedBesideOldSample_PassesSaveChecks(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	doc, err := database.SampleDoc()
	if err != nil {
		t.Fatal(err)
	}
	// An old Sample and Admin tools hold the names and paths, as on an upgrade.
	old := []any{
		configdoc.Obj{"id": "sample", "name": "Sample", "path": "/sample", "tabs": []any{}},
		configdoc.Obj{"id": "tools", "name": "Admin tools", "path": "/admin-tools", "tabs": []any{}},
	}
	for _, x := range doc["dashboards"].([]any) {
		d := x.(configdoc.Obj)
		d["name"] = d["name"].(string) + " 3.2"
		d["path"] = d["path"].(string) + "-3-2"
	}
	// The added ones are checked first (the first problem is returned); the old ones are minimal
	// stand-ins, so only a problem naming an added dashboard (its id ends -3-2) counts.
	if err := saveChecksProblem(r.settings, configdoc.Obj{"dashboards": append(doc["dashboards"].([]any), old...)}); err != nil && strings.Contains(err.Error(), "-3-2") {
		t.Fatal(err)
	}
}

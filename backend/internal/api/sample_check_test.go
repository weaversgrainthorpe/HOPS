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
	if r.sampleErr != nil {
		t.Fatalf("start-up recorded a Sample problem: %v", r.sampleErr)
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
		"longer":      func(d, _ configdoc.Obj) { d["name"] = strings.Repeat("x", MaxDashboardNameRunes+1) },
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
	r.sampleErr = errors.New("sample dashboard \"sample\": injected")
	n, ok := r.sampleNotice()
	// Review 3.6c list r7, R7-4: plain words, never the raw error (it is in HOPS's log: fix round 25), and where to report it.
	if want := `The built-in Sample dashboard in this build fails HOPS's own checks, so Factory reset is refused until a ` +
		`fixed build is installed. Your own dashboards are not affected. Please report it in About HOPS (the ⓘ in the top ` +
		`bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).`; !ok || !n.Sticky || n.Level != "warning" || n.Text != want || strings.Contains(n.Text, "injected") {
		t.Fatalf("sampleNotice = %+v, %v\nwant text %q", n, ok, want)
	}
	t.Logf("NOTICE the built-in Sample fails HOPS's own checks: %s", n.Text)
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
	// Plain words on the page, the raw error only in the log (PW3-16).
	if !ok || !n.Sticky || n.Level != "warning" || strings.Contains(n.Text, "disk on fire") || !strings.Contains(n.Text, "Settings › Logs") || !strings.Contains(n.Text, "tries again") {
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

// The sample as the one-time add writes it beside a Sample 3.2 and Admin tools 3.2 already there ("Sample 3.2 (2)",
// /sample-3-2-2 …), and once more beside those ("Sample 3.2 (3)", /sample-3-2-3 …), passes every
// check a save applies, on every dashboard of the document.
func TestSampleAddedBesideOldSample_PassesSaveChecks(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	doc, err := database.SampleDoc() // the pair already there: Sample 3.2 and Admin tools 3.2
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range doc["dashboards"].([]any) {
		d := x.(configdoc.Obj)
		d["id"] = "old-" + d["id"].(string)
		for _, tb := range d["tabs"].([]any) {
			tm := tb.(configdoc.Obj)
			tm["id"] = "old-" + tm["id"].(string)
		}
		configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
			n["id"] = "old-" + n["id"].(string)
			return true
		})
	}
	for _, want := range []string{"Sample 3.2 (2),Admin tools 3.2 (2)", "Sample 3.2 (3),Admin tools 3.2 (3)"} {
		got, err := database.AddSampleDashboards(doc)
		if err != nil || strings.Join(got, ",") != want {
			t.Fatalf("added %v, %v; want %s", got, err, want)
		}
		if err := saveChecksProblem(r.settings, doc); err != nil {
			t.Fatalf("after adding %v: %v", got, err)
		}
	}
	var all []string
	for _, x := range doc["dashboards"].([]any) {
		d := x.(configdoc.Obj)
		all = append(all, d["name"].(string)+" "+d["path"].(string))
	}
	if strings.Join(all, ",") != "Sample 3.2 /sample-3-2,Admin tools 3.2 /admin-tools-3-2,Sample 3.2 (2) /sample-3-2-2,Admin tools 3.2 (2) /admin-tools-3-2-2,Sample 3.2 (3) /sample-3-2-3,Admin tools 3.2 (3) /admin-tools-3-2-3" {
		t.Fatalf("dashboards = %v", all)
	}
}

package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/licences"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// About's link downloads the licence texts, whole, signed in or not.
func TestLicencesDownload(t *testing.T) {
	router, _ := setupTestRouter(t)
	name := func() string {
		return `attachment; filename="` + hopstime.DownloadName("licences", "txt", time.Now(), false, "") + `"`
	}
	before := name()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/licences", nil))
	if w.Code != http.StatusOK || w.Body.String() != licences.Text(version.String()) {
		t.Fatalf("answered %d with %d characters", w.Code, w.Body.Len())
	}
	if got := w.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type %q", got)
	}
	if got := w.Header().Get("Content-Disposition"); got != before && got != name() { // the date may change meanwhile
		t.Errorf("Content-Disposition %q", got)
	}

	// While a start-up upgrade has failed it waits like every other public read but health, version and signing in.
	failed, _ := setupTestRouterWithUpgrade(t, UpgradeOutcome{Failed: true})
	w = httptest.NewRecorder()
	failed.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/licences", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("while an upgrade has failed: %d", w.Code)
	}
}

package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// The removed unrecognised-settings routes still answer only a signed-in admin: a caller who isn't signed in learns
// nothing, not even that they are gone (signed in, they are gone: TestUnknownFieldsRoutesAreGone).
func TestUnknownFieldsRoutes_RequireAuth(t *testing.T) {
	router, _ := setupTestRouter(t)
	for _, tc := range [][2]string{{"GET", "/api/dashboards/d1/unknown-fields"}, {"POST", "/api/dashboards/d1/unknown-fields/remove"}} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(tc[0], tc[1], strings.NewReader("{}")))
		if w.Code != 401 && w.Code != 403 {
			t.Errorf("%s %s unauthenticated: %d", tc[0], tc[1], w.Code)
		}
	}
}

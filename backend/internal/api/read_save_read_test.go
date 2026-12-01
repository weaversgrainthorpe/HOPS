package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review #9 (phase 3.2b step 16): every dashboard of every fixture, read, edited not at all, saved as the browser
// saves it (the read less the fields the read alone sends, store.DashboardAnswerOnly, whose browser twin is the
// generated WIRE_DASHBOARD_ANSWER_ONLY), then read again, gives the same tree byte for byte: a save changes
// nothing it wasn't asked to (no silent change). Only the revision moves, by exactly one.
func TestReadSaveReadIsTheSameTree(t *testing.T) {
	for _, fx := range readCaseFixtures {
		t.Run(fx, func(t *testing.T) {
			_, h, _ := tablesInstall(t, fx)
			session, csrf := loginTestUserWithCSRF(t, h)
			read := func(id string) (json.RawMessage, int64) {
				t.Helper()
				w := httptest.NewRecorder()
				h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/config/dashboard/"+id, nil, session, ""))
				if w.Code != http.StatusOK {
					t.Fatalf("read %s: %d %s", id, w.Code, w.Body.String())
				}
				var answer struct {
					Dashboard json.RawMessage `json:"dashboard"`
				}
				var rev struct {
					Revision int64 `json:"revision"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(answer.Dashboard, &rev); err != nil || rev.Revision < 1 {
					t.Fatalf("read %s: no revision (%v)", id, err)
				}
				return answer.Dashboard, rev.Revision
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/config", nil, session, ""))
			if w.Code != http.StatusOK {
				t.Fatalf("config: %d", w.Code)
			}
			var listing struct {
				Dashboards []struct {
					ID string `json:"id"`
				} `json:"dashboards"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &listing); err != nil || len(listing.Dashboards) == 0 {
				t.Fatalf("config: no dashboards (%v)", err)
			}
			for _, l := range listing.Dashboards {
				first, rev := read(l.ID)
				var d map[string]any
				if err := json.Unmarshal(first, &d); err != nil {
					t.Fatal(err)
				}
				for _, k := range store.DashboardAnswerOnly() {
					delete(d, k)
				}
				code, answer := send(t, h, http.MethodPut, "/api/dashboards/"+l.ID, saveBody(d, rev), session, csrf)
				if code != http.StatusOK {
					t.Fatalf("%s: save: %d %v", l.ID, code, answer)
				}
				if dropped, ok := answer["dropped"]; ok {
					t.Errorf("%s: saving it unchanged dropped %v", l.ID, dropped)
				}
				again, rev2 := read(l.ID)
				if rev2 != rev+1 {
					t.Errorf("%s: revision %d after saving %d", l.ID, rev2, rev)
				}
				want := bytes.Replace(first, []byte(fmt.Sprintf(`"revision":%d`, rev)), []byte(fmt.Sprintf(`"revision":%d`, rev2)), 1)
				if !bytes.Equal(again, want) {
					t.Errorf("%s: read, saved unchanged and read again is not the same tree:\nfirst: %s\nagain: %s", l.ID, first, again)
				}
			}
		})
	}
}

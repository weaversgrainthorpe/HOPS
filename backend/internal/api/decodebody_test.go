package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Final review M5: a malformed body is refused in words; the decoder's own text
// (offsets, Go type names) stays in the log.
func TestDecodeBody_MalformedAnswersInWords(t *testing.T) {
	for _, body := range []string{`{"a":`, `not json`, `{"n":"x"}`} {
		req := httptest.NewRequest("POST", "/api/x", strings.NewReader(body))
		var v struct{ N int }
		ae := decodeBody(httptest.NewRecorder(), req, 1024, &v)
		if ae == nil || ae.status != http.StatusBadRequest {
			t.Fatalf("%q: %v", body, ae)
		}
		if ae.Error() != invalidJSONText {
			t.Errorf("%q: answered %q, want %q", body, ae.Error(), invalidJSONText)
		}
		if ae.body["code"] != devRefusalCode { // the page tells it by this mark alone
			t.Errorf("%q: no %s mark: %v", body, devRefusalCode, ae.body)
		}
	}
}

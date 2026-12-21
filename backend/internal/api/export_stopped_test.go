package api

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Task 5.A7: an export is written as it goes, so it can fail after its first bytes were sent (a picture's file
// changed or couldn't be read again). Then the browser must have a failed download, never a short file that passes
// for a whole one: compressed (gzipMiddleware drops the length) or not, through every middleware a running HOPS
// has (recoverMiddleware must not finish the answer with a 500 of its own).
func TestADownloadStoppedPartwayIsAFailedDownload(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	part := strings.Repeat(`{"a": "b"}, `, 10_000)
	stopping := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Query().Get("length") != "" {
			w.Header().Set("Content-Length", "1000000")
		}
		_, _ = io.WriteString(w, "["+part)
		stopDownload("export", errors.New("a picture's file changed"))
	})
	srv := httptest.NewServer(r.recoverMiddleware(r.loggingMiddleware(gzipMiddleware(stopping))))
	defer srv.Close()
	for _, c := range []struct {
		name, query, encoding string
	}{
		{"compressed", "", "gzip"},
		{"not compressed", "", "identity"},
		{"not compressed, its length said", "?length=1", "identity"},
	} {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/"+c.query, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept-Encoding", c.encoding)
		resp, err := srv.Client().Do(req)
		if err != nil {
			continue // no answer at all: a failed download too
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err == nil {
			t.Errorf("%s: the download that stopped partway read as a whole file of %d bytes (status %d)", c.name, len(body), resp.StatusCode)
		}
	}
}

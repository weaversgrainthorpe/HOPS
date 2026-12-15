package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// A file part over the in-memory budget goes to a temp file while the handler
// reads it. The upload helper removes those files itself when the handler is
// done, whether the upload was used or refused, so nothing is left behind even
// when a handler is called directly rather than through net/http's server.

// multipartTempFiles lists the form temp files in dir (Go names them multipart-*).
func multipartTempFiles(t *testing.T, dir string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, "multipart-*"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestUploadTempFilesAreRemovedWhenTheHandlerIsDone(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	if os.TempDir() != tmp {
		t.Fatalf("temp folder is %q, want %q", os.TempDir(), tmp)
	}
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	tok, csrf := loginTestUserWithCSRF(t, router)
	if w := putSetting(t, router, tok, csrf, settings.KeyUploadMaxBytesBackground, strconv.Itoa(2<<20)); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	img := pngBytes(t)
	accepted := append(img, bytes.Repeat([]byte("x"), 3<<19-len(img))...) // 1.5 MB, under the 2 MB limit
	justOver := append(img, bytes.Repeat([]byte("x"), 2<<20+1024-len(img))...)

	twoFiles := func() (*bytes.Buffer, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for _, name := range []string{"a.png", "b.png"} {
			fw, err := mw.CreateFormFile("file", name)
			if err != nil {
				t.Fatal(err)
			}
			fw.Write(accepted[:1<<20+4096])
		}
		mw.Close()
		return &buf, mw.FormDataContentType()
	}

	cases := []struct {
		name string
		send func() *httptest.ResponseRecorder
		want int
	}{
		{"accepted", func() *httptest.ResponseRecorder {
			return postUpload(t, router, tok, csrf, "/api/backgrounds", "image/png", accepted)
		}, http.StatusOK},
		{"just over the limit", func() *httptest.ResponseRecorder {
			return postUpload(t, router, tok, csrf, "/api/backgrounds", "image/png", justOver)
		}, http.StatusRequestEntityTooLarge},
		{"two files", func() *httptest.ResponseRecorder {
			body, ct := twoFiles()
			req := authedRequest("POST", "/api/backgrounds", body, tok, csrf)
			req.Header.Set("Content-Type", ct)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			return w
		}, http.StatusBadRequest},
		{"icon that isn't a picture", func() *httptest.ResponseRecorder {
			return postUpload(t, router, tok, csrf, "/api/icons/upload", "image/png", bytes.Repeat([]byte("x"), 3<<19))
		}, http.StatusBadRequest},
	}
	for _, c := range cases {
		w := c.send()
		if w.Code != c.want {
			t.Errorf("%s: status %d, want %d (%s)", c.name, w.Code, c.want, w.Body.String())
		}
		if left := multipartTempFiles(t, tmp); len(left) != 0 {
			t.Errorf("%s: the upload left %d temp file(s) behind: %v", c.name, len(left), left)
			for _, f := range left {
				os.Remove(f)
			}
		}
	}
}

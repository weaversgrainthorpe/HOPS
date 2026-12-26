package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Upload limits read plainly and an oversize upload is refused with a
// message that names both the limit and the file's size.

func multipartFile(t *testing.T, field, filename, contentType string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := make(map[string][]string)
	h["Content-Disposition"] = []string{`form-data; name="` + field + `"; filename="` + filename + `"`}
	h["Content-Type"] = []string{contentType}
	fw, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(data)
	mw.Close()
	return &buf, mw.FormDataContentType()
}

func postUpload(t *testing.T, router http.Handler, tok, csrf, path, contentType string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	body, ct := multipartFile(t, "file", "big.png", contentType, data)
	req := authedRequest("POST", path, body, tok, csrf)
	req.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func errorMessage(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var resp struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode error body %q: %v", w.Body.String(), err)
	}
	return resp.Error
}

func TestOversizeUploadsAreRefusedNamingLimitAndSize(t *testing.T) {
	router, _ := setupTestRouter(t)
	tok, csrf := loginTestUserWithCSRF(t, router)
	for _, key := range []string{settings.KeyUploadMaxBytesImport, settings.KeyUploadMaxBytesBackground, settings.KeyUploadMaxBytesIcon} {
		if w := putSetting(t, router, tok, csrf, key, strconv.Itoa(1<<20)); w.Code != http.StatusOK {
			t.Fatalf("set %s: %d %s", key, w.Code, w.Body.String())
		}
	}
	big := bytes.Repeat([]byte("x"), 3*(1<<20)/2) // 1.5 MB
	cases := []struct{ name, path, phrase string }{
		{"import", "/api/config/import", "largest file you can import"},
		{"background", "/api/backgrounds", "largest background image"},
		{"icon", "/api/icons/upload", "largest icon file"},
	}
	for _, c := range cases {
		w := postUpload(t, router, tok, csrf, c.path, "image/png", big)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: status %d, want 413 (body %s)", c.name, w.Code, w.Body.String())
			continue
		}
		msg := errorMessage(t, w)
		for _, want := range []string{"1.5 MB", "1 MB", c.phrase} {
			if !strings.Contains(msg, want) {
				t.Errorf("%s: message %q does not contain %q", c.name, msg, want)
			}
		}
	}
}

func TestUploadJustUnderTheLimitIsAccepted(t *testing.T) {
	// The cap applies to the file, not the multipart envelope around it.
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	tok, csrf := loginTestUserWithCSRF(t, router)
	if w := putSetting(t, router, tok, csrf, settings.KeyUploadMaxBytesBackground, strconv.Itoa(1<<20)); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	// A real PNG header (uploads are now checked as images) padded to
	// exactly the limit.
	img := pngBytes(t)
	img = append(img, bytes.Repeat([]byte("x"), 1<<20-len(img))...)
	w := postUpload(t, router, tok, csrf, "/api/backgrounds", "image/png", img)
	if w.Code != http.StatusOK {
		t.Fatalf("a file exactly at the limit must be accepted: %d %s", w.Code, w.Body.String())
	}
}

func TestUploadLimitsEndpoint(t *testing.T) {
	router, _ := setupTestRouter(t)
	tok, csrf := loginTestUserWithCSRF(t, router)
	req := authedRequest("GET", "/api/upload-limits", nil, tok, csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/upload-limits: %d %s", w.Code, w.Body.String())
	}
	var got map[string]int
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"import": 50 << 20, "background": 25 << 20, "icon": 2 << 20, "backup": 500 << 20}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %d, want %d", k, got[k], v)
		}
	}

	unauth := httptest.NewRequest("GET", "/api/upload-limits", nil)
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, unauth)
	if w2.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated: %d, want 401", w2.Code)
	}
}

// A saved value this HOPS can't use (outside the range it allows: another release's, or another program's):
// the default is in use, the row says why in plain words, and saving the setting again clears it.
func TestSettingsListReportsAnUnusableSavedValue(t *testing.T) {
	router, _ := setupTestRouterWithSettingsRows(t, "", nil, map[string]string{
		rawSettingPrefix + "upload_max_import_bytes": strconv.Itoa(1 << 30),
	})
	tok, csrf := loginTestUserWithCSRF(t, router)
	list := getSettings(t, router, tok, csrf)
	imp := findSetting(t, list, settings.KeyUploadMaxBytesImport)
	if imp.Value != imp.Default || !imp.Chosen {
		t.Errorf("value = %s (chosen %v), want the default %s in use, and still chosen", imp.Value, imp.Chosen, imp.Default)
	}
	// The words say what HOPS uses meanwhile and the setting's own rule, in the page's units; never the stored
	// number as the column holds it (bytes), which the page shows nowhere.
	if want := "The saved value can't be used, so HOPS uses its default until you save this setting again. Use a size from 1 MB to 200 MB."; imp.Unusable != want {
		t.Errorf("unusable:\n got %s\nwant %s", imp.Unusable, want)
	}
	if bg := findSetting(t, list, settings.KeyUploadMaxBytesBackground); bg.Unusable != "" {
		t.Errorf("background unusable = %q, want none", bg.Unusable)
	}
	// Saving clears it.
	if w := putSetting(t, router, tok, csrf, settings.KeyUploadMaxBytesImport, strconv.Itoa(200<<20)); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	if imp := findSetting(t, getSettings(t, router, tok, csrf), settings.KeyUploadMaxBytesImport); imp.Unusable != "" {
		t.Errorf("after save unusable = %q, want none", imp.Unusable)
	}
}

// Batch review Minor 3: the form is parsed with a small in-memory budget, so a
// large file part spills to a temp file instead of sitting in RAM (an import
// near its limit would otherwise peak at about twice the limit on a Pi Zero).
func TestLargeUploadSpillsToDiskNotMemory(t *testing.T) {
	svc := testLiveSettings(t, nil, nil)
	r := &Router{settings: svc}
	body, ct := multipartFile(t, "file", "big.json", "application/json", bytes.Repeat([]byte("x"), 3<<20)) // 3 MB
	req := httptest.NewRequest("POST", "/api/config/import", body)
	req.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	file, header, ok := r.readLimitedUpload(w, req, uploadImport)
	if !ok {
		t.Fatalf("a 3 MB import under the limit was refused: %d %s", w.Code, w.Body.String())
	}
	defer file.Close()
	if header.Size != 3<<20 {
		t.Fatalf("size %d", header.Size)
	}
	if _, onDisk := file.(uploadedFile).File.(*os.File); !onDisk {
		t.Fatalf("the 3 MB file part is held in memory (%T); it should spill to a temp file", file)
	}
}

// A stored choice that isn't one of an enum's is replaced by the default AND
// reported. (An empty stored choice is "nothing saved", the default, and is
// no longer a case of its own.)
func TestSettingsListReportsUnknownChoices(t *testing.T) {
	router, _ := setupTestRouterWithSettingsRows(t, "", nil, map[string]string{
		rawSettingPrefix + "animations": "sometimes",
	})
	tok, csrf := loginTestUserWithCSRF(t, router)
	s := findSetting(t, getSettings(t, router, tok, csrf), settings.KeyDisplayAnimations)
	if s.Value != s.Default {
		t.Errorf("value %q, want the default %q", s.Value, s.Default)
	}
	if !strings.HasPrefix(s.Unusable, "The saved value can't be used, so HOPS uses its default until you save this setting again. ") {
		t.Errorf("unusable = %q, want it said that the saved choice can't be used", s.Unusable)
	}
}

// Task 6.1, P-4: the page takes a 413 with no words of HOPS's for a proxy's own refusal, so HOPS's always says its limit:
// over a real connection, an upload that says it is too big is answered in words before any of it is sent.
func TestATooBigUploadIsAnsweredInWordsBeforeItIsRead(t *testing.T) {
	router, _ := setupTestRouter(t)
	session, csrf := loginTestUserWithCSRF(t, router)
	srv := httptest.NewServer(router)
	defer srv.Close()
	for _, path := range []string{"/api/icons/upload", "/api/backgrounds", "/api/config/import", "/api/backups/upload"} {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
		fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Type: multipart/form-data; boundary=x\r\nContent-Length: %d\r\n"+
			"Cookie: hops_session=%s; hops_csrf=%s\r\nX-CSRF-Token: %s\r\n\r\n", path, int64(1)<<42, session, csrf, csrf)
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		var body struct{ Error string }
		err = json.NewDecoder(res.Body).Decode(&body)
		if res.StatusCode != http.StatusRequestEntityTooLarge || err != nil || !strings.Contains(body.Error, "but the largest") {
			t.Errorf("%s: %d %q (%v)", path, res.StatusCode, body.Error, err)
		}
		conn.Close()
	}
}

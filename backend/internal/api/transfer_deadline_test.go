package api

import (
	"bytes"
	"crypto/rand"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// slowBody hands out data in chunks with a pause before each, like a big
// upload over a slow link.
type slowBody struct {
	data  []byte
	chunk int
	pause time.Duration
}

func (s *slowBody) Read(p []byte) (int, error) {
	if len(s.data) == 0 {
		return 0, io.EOF
	}
	time.Sleep(s.pause)
	n := s.chunk
	if n > len(s.data) {
		n = len(s.data)
	}
	if n > len(p) {
		n = len(p)
	}
	copy(p, s.data[:n])
	s.data = s.data[n:]
	return n, nil
}

// A backup upload that takes much longer than the server's whole-request
// read and write timeouts is not cut off; an ordinary request that slow
// still is (the protection stays for everything else).
func TestSlowBackupUploadIsNotCutOff(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	good := downloadedThenDeleted(t, router, c.token, c.csrf)
	if len(good) == 0 {
		t.Fatal("no backup to upload")
	}

	srv := httptest.NewUnstartedServer(router)
	srv.Config.ReadTimeout = 300 * time.Millisecond
	srv.Config.WriteTimeout = 300 * time.Millisecond
	srv.Start()
	t.Cleanup(srv.Close)

	send := func(method, path string, body []byte, ct string, chunks int) (*http.Response, error) {
		chunk := len(body)/chunks + 1
		req, err := http.NewRequest(method, srv.URL+path, &slowBody{data: body, chunk: chunk, pause: 150 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		req.ContentLength = int64(len(body))
		req.Header.Set("Content-Type", ct)
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("X-CSRF-Token", c.csrf)
		req.AddCookie(&http.Cookie{Name: "hops_csrf", Value: c.csrf})
		return srv.Client().Do(req)
	}

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, err := mw.CreateFormFile("file", "mine.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(good); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	body, ct := mp.Bytes(), mw.FormDataContentType()
	start := time.Now()
	resp, err := send("POST", "/api/backups/upload", body, ct, 10)
	if err != nil {
		t.Fatalf("slow upload was cut off after %v: %v", time.Since(start), err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if took := time.Since(start); took < time.Second {
		t.Fatalf("the upload took only %v: the test didn't send it slowly", took)
	}
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(out), `"success":true`) {
		t.Fatalf("slow upload: %d %s", resp.StatusCode, out)
	}

	// Anything else keeps the global timeouts: the same slowness is cut off.
	resp2, err := send("PUT", "/api/settings/log.level", bytes.Repeat([]byte(" "), 4000), "application/json", 10)
	if err == nil {
		b, _ := io.ReadAll(resp2.Body)
		resp2.Body.Close()
		if resp2.StatusCode == http.StatusOK {
			t.Fatalf("a slow ordinary request was not cut off: %d %s", resp2.StatusCode, b)
		}
	}
}

// The downloads needed after something went wrong, a backup file HOPS has no details of, an old picture file and a damaged
// database's copy, have the time their size needs, as a backup's own download has: a slow link doesn't cut them off at
// the server's whole-reply limit.
func TestASlowDownloadOfALeftoverOrADamagedCopyIsNotCutOff(t *testing.T) {
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	big := make([]byte, 32<<20) // more than the connection holds by itself
	_, _ = rand.Read(big)
	copy(big, "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR") // only a picture is offered as an old picture file
	const leftover, damaged = "hops-backup-2026-11-20_10-00-00Z-by-you.db.gz", "hops.db.damaged-2026-11-25_05-00-00"
	if err := os.MkdirAll(filepath.Join(r.config.DataDir, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join("backups", leftover), filepath.Join("icons", "old.png"), damaged} {
		if err := os.WriteFile(filepath.Join(r.config.DataDir, p), big, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewUnstartedServer(router)
	srv.Config.WriteTimeout = 300 * time.Millisecond
	srv.Start()
	t.Cleanup(srv.Close)
	for _, path := range []string{"/api/backups/leftover?name=" + leftover,
		"/api/backups/leftover?kind=old-file&name=icons/old.png", "/api/backups/damaged-copy?raw=1&name=" + damaged} {
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
		// A slow link: the first piece takes twice the limit.
		n, err := io.Copy(io.Discard, io.MultiReader(&slowBody{data: []byte{0}, chunk: 1, pause: 600 * time.Millisecond}, resp.Body))
		resp.Body.Close()
		if err != nil || n < int64(len(big)) {
			t.Errorf("%s was cut off after %d of %d bytes: %v", path, n, len(big), err)
		}
	}
}

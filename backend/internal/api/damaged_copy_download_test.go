package api

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// A damaged database's copy is zipped as it is sent. One HOPS can't read to its end (a failing disk is a likely cause
// of the damage) must be a failed download, never a short .zip that passes for a whole one: the admin may delete HOPS's
// copy after it.
func TestADamagedCopyThatCantBeReadToItsEndIsAFailedDownload(t *testing.T) {
	r, _, _ := tablesInstall(t, "v2_basic.v31.json")
	dir := t.TempDir()
	copyFile, wal := filepath.Join(dir, "hops.db.damaged"), filepath.Join(dir, "hops.db.damaged-wal")
	want := make([]byte, 300_000)
	_, _ = rand.Read(want) // nothing for the .zip to squeeze, so its first part is sent before the failure
	if err := os.WriteFile(copyFile, want, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wal, []byte("its journal"), 0o600); err != nil {
		t.Fatal(err)
	}
	unreadable := filepath.Join(dir, "unreadable") // opens, and every read of it fails, as on a failing disk
	if err := os.Mkdir(unreadable, 0o700); err != nil {
		t.Fatal(err)
	}
	download := func(files ...string) ([]byte, error) {
		srv := httptest.NewServer(r.recoverMiddleware(r.loggingMiddleware(gzipMiddleware(http.HandlerFunc(
			func(w http.ResponseWriter, _ *http.Request) { sendZip(w, "damaged.zip", files, "hops.db.damaged") })))))
		defer srv.Close()
		resp, err := srv.Client().Get(srv.URL)
		if err != nil {
			// The page would say that HOPS can't be reached; it can: its answer was cut off.
			t.Fatalf("no answer at all: %v", err)
		}
		defer resp.Body.Close()
		return io.ReadAll(resp.Body)
	}

	body, err := download(copyFile, wal)
	if err != nil {
		t.Fatalf("a sound copy's download failed: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) != 2 || zr.File[0].UncompressedSize64 != uint64(len(want)) {
		t.Fatalf("a sound copy's download isn't whole: %v", err)
	}
	for what, files := range map[string][]string{
		"a read that fails":           {copyFile, unreadable},
		"a file that can't be opened": {copyFile, filepath.Join(dir, "gone")},
		"a first read that fails":     {unreadable},
	} {
		if body, err := download(files...); err == nil {
			t.Errorf("%s: the cut-off download read as a whole file of %d bytes", what, len(body))
		}
	}
}

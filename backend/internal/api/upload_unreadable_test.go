package api

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// stopsWith gives data, then err: an upload that stops partway.
type stopsWith struct {
	data io.Reader
	err  error
}

func (s stopsWith) Read(p []byte) (int, error) {
	n, err := s.data.Read(p)
	if err == io.EOF {
		err = s.err
	}
	return n, err
}

// An upload HOPS couldn't read says which of the causes it was and what to do, and HOPS's log has the real one: never
// "Try again" alone for a full temporary folder, which trying again can't cure (Task 9.10, A10-2).
func TestAnUploadHOPSCouldntReadSaysWhy(t *testing.T) {
	router, _, _ := setupTestRouterInDir(t, t.TempDir())
	big := bytes.Repeat([]byte("x"), 3<<20) // over uploadMaxMemory, so it goes to the temporary folder
	full := &fs.PathError{Op: "write", Path: "/tmp/multipart-1", Err: syscall.ENOSPC}
	for _, tc := range []struct {
		name   string
		body   func(whole []byte) io.Reader
		tmp    string
		status int
		says   []string
		logged string
	}{
		{"the temporary folder is full", func(w []byte) io.Reader { return stopsWith{bytes.NewReader(w[:2<<20]), full} }, "",
			http.StatusInternalServerError, []string{"temporary folder (" + os.TempDir() + ")", "is full", "Nothing was changed", "at least 3 MB", "try again"}, "no space left on device"},
		{"the temporary folder can't be used", func(w []byte) io.Reader { return bytes.NewReader(w) }, filepath.Join(t.TempDir(), "gone"),
			http.StatusInternalServerError, []string{"couldn't use the temporary folder (", "Nothing was changed", "allowed to use"}, "no such file or directory"},
		{"it didn't arrive whole", func(w []byte) io.Reader { return bytes.NewReader(w[:2<<20]) }, "",
			http.StatusBadRequest, []string{"couldn't read what your browser sent", "Nothing was changed", "Choose the file again"}, "EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.tmp != "" {
				t.Setenv("TMPDIR", tc.tmp)
			}
			log := captureLog(t)
			form, ctype := multipartFile(t, "file", "big.zip", "application/zip", big)
			whole := form.Bytes()
			req := httptest.NewRequest(http.MethodPost, "/api/backups/upload", tc.body(whole))
			req.ContentLength = int64(len(whole))
			req.Header.Set("Content-Type", ctype)
			w := httptest.NewRecorder()
			_, _, ok := router.readLimitedUpload(w, req, uploadBackup)
			if ok || w.Code != tc.status {
				t.Fatalf("ok %v, status %d, want a refusal with %d: %s", ok, w.Code, tc.status, w.Body)
			}
			for _, s := range tc.says {
				if !strings.Contains(w.Body.String(), s) {
					t.Errorf("%s\n doesn't say %q", w.Body, s)
				}
			}
			for _, raw := range []string{"no space left", "no such file", "EOF", "multipart"} {
				if strings.Contains(w.Body.String(), raw) {
					t.Errorf("%s\n shows the raw error %q", w.Body, raw)
				}
			}
			if !strings.Contains(log.String(), tc.logged) {
				t.Errorf("the log doesn't say %q: %s", tc.logged, log)
			}
		})
	}
}

// A page closed in the middle of an upload is no fault of HOPS's: it is noted, never logged as an error (Task 9.08,
// R10-7; as a read's is, A10-5).
func TestAPageClosedDuringAnUploadIsNoError(t *testing.T) {
	router, _, _ := setupTestRouterInDir(t, t.TempDir())
	log := captureLog(t)
	arrived, done := make(chan struct{}, 1), make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		arrived <- struct{}{}
		_, _, _ = router.readLimitedUpload(w, req, uploadBackup)
		done <- struct{}{}
	}))
	defer srv.Close()
	form, ctype := multipartFile(t, "file", "big.zip", "application/zip", bytes.Repeat([]byte("x"), 3<<20))
	for _, reset := range []bool{false, true} {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(conn, "POST /api/backups/upload HTTP/1.1\r\nHost: x\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n", ctype, form.Len())
		if _, err := conn.Write(form.Bytes()[:2<<20]); err != nil {
			t.Fatal(err)
		}
		<-arrived // HOPS is reading it
		if reset {
			_ = conn.(*net.TCPConn).SetLinger(0)
		}
		conn.Close()
		<-done
	}
	if s := log.String(); strings.Contains(s, "level=ERROR") || strings.Count(s, "level=INFO") < 2 {
		t.Errorf("logged as an error, or not at all: %s", s)
	}
}

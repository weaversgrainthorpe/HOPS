package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	pngpkg "image/png"
	"io/fs"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Task 30: a server failure answers in plain words plus where to look; the
// raw Go error goes to the log only, and a cause the user can act on (disk
// full, no permission) is said in words, never dropped.
func TestWritePlainError_LogsRawAnswersPlain(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)

	raw := fmt.Errorf("open /var/lib/hops/backups/x.db: %w", syscall.ENOSPC)
	w := httptest.NewRecorder()
	writePlainError(w, 500, "Couldn't create the backup", raw)
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	msg, _ := body["error"].(string)
	if w.Code != 500 || msg != "Couldn't create the backup: the disk is full. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)." {
		t.Fatalf("%d %q", w.Code, msg)
	}
	if strings.Contains(msg, "/var/lib") || strings.Contains(msg, "no space left") {
		t.Fatalf("raw error reached the user: %q", msg)
	}
	if !strings.Contains(buf.String(), "level=ERROR") || !strings.Contains(buf.String(), "no space left on device") {
		t.Fatalf("raw error not logged: %s", buf.String())
	}
}

func TestPlainFailure_Causes(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("write x: %w", fs.ErrPermission), "Couldn't save: HOPS isn't allowed to use a file in its data folder. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)."},
		{errors.New("database or disk is full"), "Couldn't save: the disk is full. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)."},
		{errors.New("vacuum into: unable to open database file: out of memory (14)"), "Couldn't save: HOPS couldn't create a file it needs (it may not be allowed to write to that folder). Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)."},
		{errors.New("json: cannot unmarshal number into Go value"), "Couldn't save. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)."},
	} {
		if got := plainFailure("Couldn't save", tc.err); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.err, got, tc.want)
		}
	}
}

// captureLog swaps the default logger for a buffer for the test's length.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// C1 (fix round 1): a pictures failure that asks for a report with what Settings › Logs shows has
// written the raw cause there, and says what was being attempted.
func TestBackgroundsLoadFailureIsLogged(t *testing.T) {
	dir := t.TempDir()
	_, h, _ := setupTestRouterInDir(t, dir)
	if err := os.Mkdir(filepath.Join(dir, "backgrounds.json"), 0o755); err != nil { // a folder where the file goes: unreadable
		t.Fatal(err)
	}
	buf := captureLog(t)
	c := newClient(t, h)
	code, resp := c.do("GET", "/api/backgrounds", nil)
	msg, _ := resp["error"].(string)
	if code != 500 || !strings.HasPrefix(msg, "Couldn't load your backgrounds") || !strings.Contains(msg, "if it keeps happening, please report it") {
		t.Fatalf("%d %q", code, msg)
	}
	if !strings.Contains(buf.String(), "level=ERROR") || !strings.Contains(buf.String(), "Couldn't load your backgrounds") || !strings.Contains(buf.String(), "is a directory") {
		t.Fatalf("no log line with the cause: %s", buf.String())
	}
}

// C1: a Discovery failure that asks for a report with what Settings › Logs shows has logged its cause.
func TestDiscoveryScanFailureIsLogged(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	if _, err := db.Exec(`DROP TABLE scans`); err != nil {
		t.Fatal(err)
	}
	buf := captureLog(t)
	code, resp := c.do("POST", "/api/discovery/scans/s1/cancel", nil)
	msg, _ := resp["error"].(string)
	if code != 500 || !strings.Contains(msg, "if it keeps happening, please report it") {
		t.Fatalf("%d %q", code, msg)
	}
	if !strings.Contains(buf.String(), "level=ERROR") || !strings.Contains(buf.String(), "no such table") {
		t.Fatalf("no log line with the cause: %s", buf.String())
	}
}

// N1 (fix round 2): an upload that isn't a readable picture says so in plain
// words; the decoder's own error ("image: unknown format") goes to the log.
func TestUnreadablePictureUploadIsPlain(t *testing.T) {
	router, _ := setupTestRouter(t)
	c := newClient(t, router)
	buf := captureLog(t)
	w := uploadIconForm(t, c, "x.png", []byte("this is not a picture at all"), map[string]string{"name": "x"})
	body := w.Body.String()
	if w.Code != 400 || !strings.Contains(body, "isn't a picture HOPS can read") || strings.Contains(body, "image:") {
		t.Fatalf("%d %s", w.Code, body)
	}
	if !strings.Contains(buf.String(), "image: unknown format") {
		t.Fatalf("the decoder's error is not in the log: %s", buf.String())
	}
}

// Task 32 C5: a picture whose header reads but whose body doesn't decode
// gets the same plain "This picture can't be used" wording (it once said
// "Could not decode the image file"); the decoder's error goes to the log.
func TestUndecodableIconUploadIsPlain(t *testing.T) {
	router, _ := setupTestRouter(t)
	c := newClient(t, router)
	buf := captureLog(t)
	var png bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	if err := pngpkg.Encode(&png, img); err != nil {
		t.Fatal(err)
	}
	cut := png.Bytes()[:len(png.Bytes())-20] // header and size intact, pixel data cut short
	w := uploadIconForm(t, c, "cut.png", cut, map[string]string{"name": "cut"})
	body := w.Body.String()
	if w.Code != 400 || !strings.Contains(body, "This icon can't be used: HOPS couldn't read it as a picture.") || strings.Contains(body, "image file") {
		t.Fatalf("%d %s", w.Code, body)
	}
	if !strings.Contains(buf.String(), "image decode failed") {
		t.Fatalf("the decoder's error is not in the log: %s", buf.String())
	}
}

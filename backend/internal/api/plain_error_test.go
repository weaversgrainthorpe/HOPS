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

// N1 (fix round 2): an upload that isn't a readable picture says so in plain
// words, naming the kinds an icon may be; never the decoder's own words ("image: unknown format").
func TestUnreadablePictureUploadIsPlain(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	buf := captureLog(t)
	w := uploadPart(t, c, "/api/icons/upload", "x.png", "image/png", []byte("this is not a picture at all"))
	body := w.Body.String()
	if w.Code != 400 || !strings.Contains(body, "isn't a picture HOPS can read (PNG, JPEG, GIF, WebP, SVG or ICO)") || strings.Contains(body, "image:") {
		t.Fatalf("%d %s", w.Code, body)
	}
	// The kind is told from the bytes (store.IconKind) before any decoder runs, so no decoder's words exist to log.
	if strings.Contains(buf.String(), "image: unknown format") {
		t.Fatalf("a decoder ran on bytes that are no picture: %s", buf.String())
	}
}

// Task 32 C5: a picture whose header reads but whose body doesn't decode
// gets the same plain "This icon can't be used" wording as one that is no picture at all (it once said
// "Could not decode the image file"); the decoder's error goes to the log.
func TestUndecodableIconUploadIsPlain(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	buf := captureLog(t)
	var png bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	if err := pngpkg.Encode(&png, img); err != nil {
		t.Fatal(err)
	}
	cut := png.Bytes()[:len(png.Bytes())-20] // header and size intact, pixel data cut short
	w := uploadPart(t, c, "/api/icons/upload", "cut.png", "image/png", cut)
	body := w.Body.String()
	if w.Code != 400 || !strings.Contains(body, "This icon can't be used: the icon isn't a picture HOPS can read") || strings.Contains(body, "image file") || strings.Contains(body, "unexpected EOF") {
		t.Fatalf("%d %s", w.Code, body)
	}
	if !strings.Contains(buf.String(), "level=WARN") || !strings.Contains(buf.String(), "unexpected EOF") {
		t.Fatalf("the decoder's error is not in the log: %s", buf.String())
	}
}

package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
	if w.Code != 500 || msg != "Couldn't create the backup: the disk is full. See Settings › Logs." {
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
		{fmt.Errorf("write x: %w", fs.ErrPermission), "Couldn't save: HOPS isn't allowed to write to its data folder. See Settings › Logs."},
		{errors.New("database or disk is full"), "Couldn't save: the disk is full. See Settings › Logs."},
		{errors.New("vacuum into: unable to open database file: out of memory (14)"), "Couldn't save: HOPS couldn't create a file it needs (it may not be allowed to write to that folder). See Settings › Logs."},
		{errors.New("json: cannot unmarshal number into Go value"), "Couldn't save. See Settings › Logs."},
	} {
		if got := plainFailure("Couldn't save", tc.err); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.err, got, tc.want)
		}
	}
}

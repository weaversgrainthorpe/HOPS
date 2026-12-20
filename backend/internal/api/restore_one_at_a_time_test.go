package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Task 5.A5b item 5 (pen test B3): a restore asked for while another is being got ready is refused in words, and
// says nothing was restored; the first goes ahead.
func TestARestoreWhileAnotherIsBeingGotReadyIsRefusedInWords(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	_, made := send(t, h, http.MethodPost, "/api/backups", nil, session, csrf)
	name := made["name"].(string)
	entered, release := make(chan struct{}), make(chan struct{})
	held := false
	r.backups.SetHooks(store.BackupHooks{Create: func(reason string) error {
		if !held {
			held = true
			close(entered)
			<-release
		}
		return nil
	}})
	first := make(chan int, 1)
	go func() {
		code, _ := send(t, h, http.MethodPost, "/api/backups/"+name, map[string]any{"password": "a-new-password-1"}, session, csrf)
		first <- code
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the first restore never reached its safety backup")
	}
	code, b := send(t, h, http.MethodPost, "/api/backups/"+name, map[string]any{"password": "a-new-password-2"}, session, csrf)
	close(release)
	if code != http.StatusConflict || fmt_(b["error"]) != restoreBeingStagedText {
		t.Fatalf("the second restore: %d %v", code, b)
	}
	if c := <-first; c != http.StatusOK {
		t.Fatalf("the first restore: %d", c)
	}
}

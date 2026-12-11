package api

import (
	"database/sql"
	"testing"
	"time"
)

// The file checks' test helpers (their routes' tests are discovery_scan_file_test.go).

// waitIdle waits for every scan to end (the check runs in the background).
func waitIdle(t *testing.T, r *Router) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		running, err := r.discoveryStore.FileCheckRunning()
		if err != nil {
			t.Fatal(err)
		}
		if !running {
			// The slot is freed just after the state is written.
			for !r.discoveryOrch.Reserve() {
				if time.Now().After(deadline) {
					t.Fatal("scan slot still busy")
				}
				time.Sleep(5 * time.Millisecond)
			}
			r.discoveryOrch.Release()
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("file check still running after 30 s")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func hasMessage(out map[string]interface{}, want string) bool {
	msgs, _ := out["messages"].([]interface{})
	for _, m := range msgs {
		if m == want {
			return true
		}
	}
	return false
}

func countRows(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

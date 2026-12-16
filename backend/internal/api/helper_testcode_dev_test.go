//go:build dev

package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The dev hook mints one usable pairing code, in the tables, as the router is built on them (NewRouter), and writes
// it to the file; a code file left from an earlier run is never what is read.
func TestDevMintHelperCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "code")
	SetDevHelperCodeFile(path)
	defer SetDevHelperCodeFile("")
	if err := os.WriteFile(path, []byte("STALE-CODE"), 0o600); err != nil {
		t.Fatal(err)
	}
	db := newTestStoreDB(t)
	svc := testLiveSettings(t, db, nil)
	r, _ := NewRouter(db, testSignIns(t, svc), &config.Config{DataDir: t.TempDir()}, svc, time.Now(), testOrchestrator(t, svc), configdoc.MigrationResult{})
	t.Cleanup(r.Stop)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.TrimSpace(string(b))
	if ok, err := store.CheckHelperCode(context.Background(), db, code, time.Now().UnixMilli()); !ok || err != nil {
		t.Errorf("minted code %q isn't valid in the tables: %v", code, err)
	}
}

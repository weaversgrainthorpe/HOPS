//go:build dev

package api

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The dev hook mints one usable pairing code, in the tables, once start-up has handed them over (SetStore), and
// writes it to the file; never before.
func TestDevMintHelperCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "code")
	SetDevHelperCodeFile(path)
	defer SetDevHelperCodeFile("")
	// The router as start-up builds it, before it is handed the tables (setupTestRouterCfg does both at once).
	db := newTestStoreDB(t)
	svc := testLiveSettings(t, db, nil)
	r, _ := NewRouter(db, testSignIns(t, svc), &config.Config{DataDir: t.TempDir()}, svc, time.Now(), testOrchestrator(t, svc), configdoc.MigrationResult{})
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the code file is there before the tables are: %v", err)
	}
	r.SetStore(db)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.TrimSpace(string(b))
	if ok, err := store.CheckHelperCode(context.Background(), db, code, time.Now().UnixMilli()); !ok || err != nil {
		t.Errorf("minted code %q isn't valid in the tables: %v", code, err)
	}
}

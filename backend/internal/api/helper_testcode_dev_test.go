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

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The dev hook mints one usable pairing code, in the tables, once start-up has handed them over (SetStore), and
// writes it to the file; never before.
func TestDevMintHelperCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "code")
	SetDevHelperCodeFile(path)
	defer SetDevHelperCodeFile("")
	g := newHelperRig(t) // builds a Router: nothing minted yet
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the code file is there before the tables are: %v", err)
	}
	g.rt.SetStore(g.sdb)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.TrimSpace(string(b))
	if ok, err := store.CheckHelperCode(context.Background(), g.sdb, code, time.Now().UnixMilli()); !ok || err != nil {
		t.Errorf("minted code %q isn't valid in the tables: %v", code, err)
	}
}

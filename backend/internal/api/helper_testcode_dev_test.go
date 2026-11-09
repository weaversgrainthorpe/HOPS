//go:build dev

package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The dev hook mints one usable pairing code at start and writes it to the file.
func TestDevMintHelperCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "code")
	SetDevHelperCodeFile(path)
	defer SetDevHelperCodeFile("")
	g := newHelperRig(t) // builds a Router, which mints
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.TrimSpace(string(b))
	if !g.rt.helperStore.CodeValid(code, time.Now()) {
		t.Errorf("minted code %q isn't valid", code)
	}
}

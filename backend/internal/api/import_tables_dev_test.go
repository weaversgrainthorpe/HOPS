//go:build dev

package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

// Phase 3.9 b7: the look-only preview lets an import through (lookOnlyAreas), but contacts no other website: an older
// file's pictures there are removed and listed, and the reader is told why, in the preview and in the result.
func TestLookOnlyImportGoesAheadWithoutFetching(t *testing.T) {
	r, h, _ := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	var hits atomic.Int32
	r.importFetch = func(context.Context, string, io.Writer) error {
		hits.Add(1)
		return errors.New("the test's fetch")
	}
	c := newClient(t, h)
	file := []byte(outsideDoc(t, outsidePlaces{dashBg: "http://192.0.2.1/sky.png"}))
	resp, _ := previewTables(t, c, file)
	if !strings.Contains(fmt.Sprint(resp["notCarried"]), "This look-only preview contacts no other websites") {
		t.Fatalf("the preview doesn't say why the picture isn't copied: %v", resp)
	}
	if cp, _ := resp["copyIn"].(map[string]any); cp["backgrounds"] != float64(0) {
		t.Fatalf("the preview promises a copy: %v", resp["copyIn"])
	}
	code, out := chooseTables(t, c, file, "add")
	if code != http.StatusOK || out["success"] != true {
		t.Fatalf("import in the look-only preview: %d %v", code, out)
	}
	if !strings.Contains(fmt.Sprint(out["notCarried"]), "(this look-only preview contacts no other websites)") {
		t.Fatalf("the result doesn't say why the picture was removed: %v", out)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("the look-only preview fetched %d times", n)
	}
}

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

	"github.com/weaversgrainthorpe/HOPS/internal/config"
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

// Phase 3.9 b10: in the look-only preview a tile's icon at another website isn't copied in (it is removed and listed),
// so the preview's counts give it the plain icon, never "brought in as they are"; outside the preview it is counted
// as brought in, as the import copies it in.
func TestLookOnlyImportPreviewCountsAgreeWithWhatHappens(t *testing.T) {
	file := []byte(outsideDoc(t, outsidePlaces{tileIcon: "http://192.0.2.1/app.png"}))
	countsOf := func(tweak func(*config.Config)) map[string]any {
		_, h, _ := tablesInstallCfg(t, "v2_basic.v31.json", tweak)
		resp, _ := previewTables(t, newClient(t, h), file)
		c, _ := resp["counts"].(map[string]any)
		return c
	}
	normal, look := countsOf(nil), countsOf(switchCopy)
	if normal["otherIcons"] != float64(1) {
		t.Fatalf("outside the preview the outside icon isn't counted as brought in: %v", normal)
	}
	if look["otherIcons"] != float64(0) || look["generic"] != normal["generic"].(float64)+1 {
		t.Fatalf("the look-only preview counts the outside icon as brought in: %v (outside it: %v)", look, normal)
	}
}

// Phase 3.9 b10: the factory reset goes ahead in the look-only preview: it changes only the preview's own data.
func TestLookOnlyFactoryResetGoesAhead(t *testing.T) {
	r, h, _ := tablesInstallCfg(t, "v2_basic.v31.json", switchCopy)
	code, resp := newClient(t, h).do(http.MethodPost, "/api/config/reset", nil)
	if code != http.StatusOK || resp["success"] != true {
		t.Fatalf("reset in the look-only preview: %d %v", code, resp)
	}
	if got := indexNames(t, r); fmt.Sprint(got) != "[Sample 3.2 Admin tools 3.2]" {
		t.Fatalf("after the reset: %v", got)
	}
}

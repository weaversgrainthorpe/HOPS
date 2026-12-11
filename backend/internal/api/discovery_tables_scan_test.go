package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A file check started here runs in the latest-scan tables (plan phase 3.7a): started with what the upload
// read, its progress written, and ended complete.
func TestAFileCheckRunsInTheTablesWithItsCounts(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	code, out := uploadCheck(c, "http://127.0.0.1:9/ and 127.0.0.1:7")
	if code != http.StatusCreated || out["upload"].(map[string]any)["found"] != float64(2) {
		t.Fatalf("upload: %d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	got, err := store.ReadScan(context.Background(), tables.DB)
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != "file" || got.File == nil || got.File.Found != 2 || got.State != discovery.StateComplete {
		t.Fatalf("latest scan = %+v (file %+v), want the file check, complete, with its 2 addresses", got, got.File)
	}
	if got.ProgressTotal != 2 || got.ProgressDone != 2 {
		t.Fatalf("progress %d of %d, want 2 of 2", got.ProgressDone, got.ProgressTotal)
	}
}

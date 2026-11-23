package api

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// A new scan sent with a home domain (a page from before Task 110) is taken
// without it: the body has no field for it, the JSON is still accepted (like
// any field the API doesn't know), and a stored new scan has no home domain.
// Runs in the plain `go test ./...` (the end-to-end version, which starts a
// real scan of 127.0.0.1, is TestCreateScan_IgnoresHomeDomain under -tags dev).
func TestCreateScanBody_IgnoresHomeDomain(t *testing.T) {
	var body createScanBody
	if err := json.NewDecoder(strings.NewReader(`{"cidr":"192.0.2.0/24","intensity":"light","label":"L","internalDomain":"example.lan"}`)).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body != (createScanBody{CIDR: "192.0.2.0/24", Intensity: "light", Label: "L"}) {
		t.Fatalf("body = %+v", body)
	}
	// The one domain field is "domain", Your domain (Task 140): tried per
	// machine by its own name, never the old home domain's guessing. Any
	// other domain field (internalDomain) is the old one coming back.
	ty := reflect.TypeOf(body)
	for i := 0; i < ty.NumField(); i++ {
		if tag := ty.Field(i).Tag.Get("json"); tag != "domain" && strings.Contains(strings.ToLower(tag), "domain") {
			t.Errorf("the create body takes %q again", tag)
		}
	}
	_, db := setupTestRouter(t)
	sc, err := discovery.NewStore(db).CreateScan("s-new", body.CIDR, body.Intensity, body.Label, 1)
	if err != nil || sc.InternalDomain != "" {
		t.Fatalf("stored %+v %v, want no home domain", sc, err)
	}
	var stored string
	if err := db.QueryRow(`SELECT internal_domain FROM scans WHERE id = 's-new'`).Scan(&stored); err != nil || stored != "" {
		t.Fatalf("internal_domain = %q %v, want ''", stored, err)
	}
}

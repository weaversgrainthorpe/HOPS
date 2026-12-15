package api

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// backend/README.md's row for PUT /api/dashboards/{id} is where the CHANGELOG sends scripts that used the
// removed PUT /api/dashboards/{id}/settings (Task 179). The call it documents, built from exactly the
// fields that row names, must work as written: no field the server needs may be missing from it.
func TestReadmeDashboardPutWorksAsWritten(t *testing.T) {
	raw, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	var row string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(l, "| `PUT` | `/api/dashboards/{id}` |") {
			row = l
		}
	}
	if row == "" {
		t.Fatal("backend/README.md has no row for PUT /api/dashboards/{id}")
	}
	m := regexp.MustCompile("`\\{([^}`]*)\\}`").FindStringSubmatch(row)
	if m == nil {
		t.Fatalf("the README row shows no body: %s", row)
	}

	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	code, one := c.do("GET", "/api/config/dashboard/d1", nil)
	if code != 200 {
		t.Fatalf("GET /api/config/dashboard/d1: %d %v", code, one)
	}
	// What each named field holds, as the README says to fill it.
	values := map[string]interface{}{
		"dashboard": one["dashboard"],
		"revision":  one["revision"],
		"settings":  map[string]interface{}{"statusCheckIntervalMinutes": 9},
	}
	body := map[string]interface{}{}
	for _, f := range strings.Split(m[1], ",") {
		f = strings.TrimSpace(f)
		name, lit, hasLit := strings.Cut(f, ":")
		name = strings.TrimSuffix(strings.TrimSpace(name), "?")
		if hasLit {
			lit = strings.TrimSpace(lit)
			if lit != "3" {
				t.Fatalf("the README row gives %s the value %q; this test knows only 3", name, lit)
			}
			body[name] = 3
			continue
		}
		v, ok := values[name]
		if !ok {
			t.Fatalf("the README row names a field this test can't fill: %q", name)
		}
		body[name] = v
	}
	if configdoc.LayoutVersion != 3 {
		t.Fatalf("LayoutVersion is %d: the README row's layoutVersion: 3 must follow it", configdoc.LayoutVersion)
	}
	code, resp := c.do("PUT", "/api/dashboards/d1", body)
	if code != 200 {
		t.Fatalf("the README's call (body %v) answered %d %v, want 200", m[1], code, resp)
	}
	_, s := c.do("GET", "/api/dashboards/d1/settings", nil)
	if s["overrides"].(map[string]interface{})["statusCheckIntervalMinutes"] != float64(9) {
		t.Fatalf("the README's call saved, but not its settings: %v", s)
	}
}

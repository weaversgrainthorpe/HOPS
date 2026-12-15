package api

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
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

	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	code, one := c.do("GET", "/api/config/dashboard/d1", nil)
	if code != 200 {
		t.Fatalf("GET /api/config/dashboard/d1: %d %v", code, one)
	}
	// What each named field holds, as the README says to fill it: the dashboard with a change made to its own
	// setting overrides (its settings).
	d, _ := one["dashboard"].(map[string]interface{})
	own, _ := d["settings"].(map[string]interface{})
	if own == nil {
		own = map[string]interface{}{}
	}
	own["statusCheckIntervalMinutes"] = 9
	d["settings"] = own
	values := map[string]interface{}{
		"dashboard": d,
		"revision":  one["revision"],
	}
	body := map[string]interface{}{}
	for _, f := range strings.Split(m[1], ",") {
		f = strings.TrimSpace(f)
		name, lit, hasLit := strings.Cut(f, ":")
		name = strings.TrimSuffix(strings.TrimSpace(name), "?")
		if hasLit {
			lit = strings.TrimSpace(lit)
			if name != "format" || lit != strconv.Itoa(store.ReadFormat) {
				t.Fatalf("the README row gives %s the value %q; it must give format this HOPS's %d", name, lit, store.ReadFormat)
			}
			body[name] = store.ReadFormat
			continue
		}
		v, ok := values[name]
		if !ok {
			t.Fatalf("the README row names a field this test can't fill: %q", name)
		}
		body[name] = v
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

// backend/README.md's rows for reading the dashboards (GET /api/config and GET /api/config/dashboard/{id}) are what
// the CHANGELOG sends 3.1 scripts to: every field each row names is in its answer, and neither answer carries 3.1's
// markers in their place.
func TestReadmeDashboardReadsGiveWhatTheirRowsSay(t *testing.T) {
	raw, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	for path, get := range map[string]string{"/api/config": "/api/config", "/api/config/dashboard/{id}": "/api/config/dashboard/d1"} {
		var row string
		for _, l := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(l, "| `GET` | `"+path+"` |") {
				row = l
			}
		}
		if row == "" {
			t.Fatalf("backend/README.md has no row for GET %s", path)
		}
		m := regexp.MustCompile("`\\{([^}`]*)\\}`").FindStringSubmatch(row)
		if m == nil {
			t.Fatalf("the README row for %s shows no answer: %s", path, row)
		}
		code, got := c.do("GET", get, nil)
		if code != 200 {
			t.Fatalf("GET %s: %d %v", get, code, got)
		}
		for _, f := range strings.Split(m[1], ",") {
			f = strings.TrimSpace(f)
			if strings.HasSuffix(f, "?") {
				continue // there only when it has something
			}
			if _, ok := got[f]; !ok {
				t.Errorf("GET %s: the README names %q, the answer has no such field: %v", get, f, got)
			}
		}
		for _, old := range []string{"schema", "schemaVersion", "layoutVersion"} {
			if _, ok := got[old]; ok {
				t.Errorf("GET %s still carries 3.1's %q", get, old)
			}
		}
	}
}

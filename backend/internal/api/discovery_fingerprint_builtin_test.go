//go:build dev

package api

// Built-in fingerprint behaviour uses an injected built-in (independent of the
// shipped table), so these run with -tags dev.

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

func withAPIBuiltin(t *testing.T) {
	t.Helper()
	t.Cleanup(discovery.SetBuiltinFingerprintsForTest(map[int32]discovery.FaviconMatch{
		42: {Name: "Known App", Category: "other", Desc: "ships built in"},
	}))
}

func TestAddBuiltinHashRefusedNamesIt(t *testing.T) {
	withAPIBuiltin(t)
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	code, out := c.do("POST", fpPath, map[string]interface{}{"hash": 42, "name": "X", "category": "other"})
	if code != 409 || !strings.Contains(errText(out), "Known App") {
		t.Fatalf("%d %v", code, out)
	}
}

func TestEditBuiltinRefused(t *testing.T) {
	withAPIBuiltin(t)
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	if code, out := c.do("PATCH", fpPath+"/42", map[string]interface{}{"name": "Hacked"}); code != 403 {
		t.Fatalf("patch: %d %v", code, out)
	}
	if code, out := c.do("DELETE", fpPath+"/42", nil); code != 403 {
		t.Fatalf("delete: %d %v", code, out)
	}
}

func TestSwitchOffBuiltinAndBack(t *testing.T) {
	withAPIBuiltin(t)
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	if code, out := c.do("POST", fpPath+"/42/builtin", map[string]interface{}{"off": true}); code != 200 {
		t.Fatalf("off: %d %v", code, out)
	}
	_, out := c.do("GET", fpPath, nil)
	l := out["fingerprints"].([]interface{})
	if len(l) != 1 || l[0].(map[string]interface{})["enabled"] != false {
		t.Fatalf("list after off: %v", l)
	}
	if code, _ := c.do("GET", fpPath+"/42", nil); code != 404 {
		t.Fatalf("switched-off lookup: %d", code)
	}
	// Editing a switched-off built-in is still 403, not 404.
	if code, _ := c.do("PATCH", fpPath+"/42", map[string]interface{}{"name": "x"}); code != 403 {
		t.Fatalf("patch off builtin: %d", code)
	}
	if code, out := c.do("POST", fpPath+"/42/builtin", map[string]interface{}{"off": false}); code != 200 {
		t.Fatalf("on: %d %v", code, out)
	}
	if code, out := c.do("GET", fpPath+"/42", nil); code != 200 || out["name"] != "Known App" {
		t.Fatalf("lookup after on: %d %v", code, out)
	}
}

// Your own row on a switched-off built-in's hash: allowed; switching the
// built-in back on is then refused (409) with a plain reason.
func TestOwnRowOnSwitchedOffBuiltin(t *testing.T) {
	withAPIBuiltin(t)
	h, _ := setupTestRouter(t)
	c := newClient(t, h)
	if code, out := c.do("POST", fpPath, map[string]interface{}{"hash": 42, "name": "Mine", "category": "other"}); code != 409 || !strings.Contains(errText(out), "switch the built-in off") {
		t.Fatalf("add while on: %d %v", code, out)
	}
	if code, out := c.do("POST", fpPath+"/42/builtin", map[string]interface{}{"off": true}); code != 200 {
		t.Fatalf("off: %d %v", code, out)
	}
	if code, out := c.do("POST", fpPath, map[string]interface{}{"hash": 42, "name": "Mine", "category": "other"}); code != 201 || out["name"] != "Mine" {
		t.Fatalf("add while off: %d %v", code, out)
	}
	if code, out := c.do("POST", fpPath+"/42/builtin", map[string]interface{}{"off": false}); code != 409 || !strings.Contains(errText(out), "Delete your own one first") {
		t.Fatalf("on with own row: %d %v", code, out)
	}
	if code, out := c.do("DELETE", fpPath+"/42", nil); code != 200 {
		t.Fatalf("delete own: %d %v", code, out)
	}
	if code, out := c.do("POST", fpPath+"/42/builtin", map[string]interface{}{"off": false}); code != 200 {
		t.Fatalf("on after delete: %d %v", code, out)
	}
}

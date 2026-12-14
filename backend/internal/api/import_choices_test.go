package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"os"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// newDash creates a dashboard through the API and returns its id.
func newDash(t *testing.T, c *apiClient, name, path string) string {
	t.Helper()
	code, resp := c.do("POST", "/api/dashboards", map[string]interface{}{"name": name, "path": path})
	if code != 200 {
		t.Fatalf("create %s: %d %v", name, code, resp)
	}
	return resp["id"].(string)
}

func dashByName(doc configdoc.Obj, name string) configdoc.Obj {
	for _, d := range dashList(doc) {
		if d["name"] == name {
			return d
		}
	}
	return nil
}

func idsOf(d configdoc.Obj) map[string]bool {
	return collectIDs(configdoc.Obj{"dashboards": []any{d}})
}

// choicesField sends choices with no clash targets (each ""): enough for a
// refusal test; choose sends the targets a preview gave, as the dialog does.
func choicesField(cs ...string) map[string]string {
	b, _ := json.Marshal(cs)
	ts, _ := json.Marshal(make([]string, len(cs)))
	return map[string]string{"choices": string(b), "targets": string(ts)}
}

// previewTargets previews file and returns each row's clash id ("" for none).
func previewTargets(t *testing.T, c *apiClient, file []byte) []string {
	t.Helper()
	code, resp := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, resp)
	}
	var out []string
	for _, r := range resp["dashboards"].([]interface{}) {
		id := ""
		if cl, ok := r.(map[string]interface{})["clash"].(map[string]interface{}); ok {
			id = cl["id"].(string)
		}
		out = append(out, id)
	}
	return out
}

// choose previews file, then imports it with cs and the preview's targets.
func choose(t *testing.T, c *apiClient, file []byte, cs ...string) (int, map[string]interface{}) {
	t.Helper()
	b, _ := json.Marshal(cs)
	ts, _ := json.Marshal(previewTargets(t, c, file))
	return c.importFileWith(file, map[string]string{"choices": string(b), "targets": string(ts)})
}

func storedJSON(t *testing.T, db *sql.DB) string {
	t.Helper()
	b, _ := json.Marshal(storedDoc(t, db))
	return string(b)
}

// delDash deletes a dashboard at its stored revision.
func delDash(t *testing.T, c *apiClient, db *sql.DB, id string) {
	t.Helper()
	rev, _ := intRevision(storedDashboards(storedDoc(t, db))[id]["revision"])
	if code, resp := c.do("DELETE", fmt.Sprintf("/api/dashboards/%s?revision=%d", id, rev), nil); code != 200 {
		t.Fatalf("delete %s: %d %v", id, code, resp)
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// peakRSS is this process's peak resident memory in bytes (Linux VmHWM), or 0 when unknown.
func peakRSS() int64 {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "VmHWM:" {
			var kb int64
			fmt.Sscan(f[1], &kb)
			return kb << 10
		}
	}
	return 0
}

// peakGrowth runs f and returns how much this process's peak memory grew while it ran, the peak
// reset first (/proc/self/clear_refs) as the converters' growthCheck does; it fails the test when the
// peak can't be reset or read, never passing a check that can't measure.
func peakGrowth(t *testing.T, f func()) int64 {
	t.Helper()
	runtime.GC()
	debug.FreeOSMemory()
	if err := os.WriteFile("/proc/self/clear_refs", []byte("5"), 0); err != nil {
		t.Fatalf("can't reset the peak memory to measure it: %v", err)
	}
	before := peakRSS()
	if before <= 0 {
		t.Fatal("can't read the peak memory to measure it")
	}
	f()
	after := peakRSS()
	if after <= 0 {
		t.Fatal("can't read the peak memory after the run")
	}
	return after - before
}

// importMeasured imports file and returns how much the peak memory grew while HOPS handled it: the
// request is built first, outside the measurement, so only the server's work is counted.
func importMeasured(t *testing.T, c *apiClient, file []byte) (int, map[string]interface{}, int64) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "import.dat")
	fw.Write(file)
	mw.Close()
	var code int
	var body []byte
	grew := peakGrowth(t, func() { code, body = c.raw("POST", "/api/config/import", buf.Bytes(), mw.FormDataContentType()) })
	var out map[string]interface{}
	_ = json.Unmarshal(body, &out)
	return code, out, grew
}

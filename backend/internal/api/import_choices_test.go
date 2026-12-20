package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

// choicesField sends choices with no clash targets (each ""): enough for a
// refusal test; choose sends the targets a preview gave, as the dialog does.
func choicesField(cs ...string) map[string]string {
	b, _ := json.Marshal(cs)
	ts, _ := json.Marshal(make([]string, len(cs)))
	return map[string]string{"choices": string(b), "targets": string(ts)}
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
	return importMeasuredAt(t, c, "/api/config/import", file)
}

// importMeasuredAt is importMeasured sent to path (the import, or its preview).
func importMeasuredAt(t *testing.T, c *apiClient, path string, file []byte) (int, map[string]interface{}, int64) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "import.dat")
	fw.Write(file)
	mw.Close()
	var code int
	var body []byte
	grew := peakGrowth(t, func() { code, body = c.raw("POST", path, buf.Bytes(), mw.FormDataContentType()) })
	var out map[string]interface{}
	_ = json.Unmarshal(body, &out)
	return code, out, grew
}

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Task 72 (plain words 1.4): a refusal only a bug in a page can cause carries
// code developer_refusal, so the page shows its own plain sentence instead of
// "Invalid JSON" or "Icon ID required".
func TestWriteDevRefusalCarriesTheCode(t *testing.T) {
	w := httptest.NewRecorder()
	writeDevRefusal(w, "Invalid JSON", http.StatusBadRequest)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status %d", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["code"] != devRefusalCode || body["error"] != "Invalid JSON" {
		t.Fatalf("body %v", body)
	}
}

// Guard: the developer-shaped refusals (Invalid JSON, Invalid request body,
// "… ID required", "Missing or invalid …") go through writeDevRefusal, never
// writeJSONError, so their words never reach a toast.
func TestDeveloperRefusalsAreMarked(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	devShaped := regexp.MustCompile(`writeJSONError\(w, "(Invalid JSON|Invalid request body|[A-Za-z ]* (ID|IDs|id|key) required|Missing or invalid|Either |[a-zA-Z]+ must be |Unknown export scope|Not found"|Unknown setting")`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, l := range strings.Split(string(b), "\n") {
			if devShaped.MatchString(l) {
				t.Errorf("%s:%d a developer refusal must use writeDevRefusal: %s", f, i+1, strings.TrimSpace(l))
			}
		}
	}
}

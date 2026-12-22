package api

import (
	"net/http"
	"testing"
)

// Task 5.A8b, W8: Add checks an entry of Other names for HOPS at once, in Save's own sentence.
func TestHostNameCheck_SaysSavesSentence(t *testing.T) {
	_, _, a, _, _ := leaseSetupTables(t)
	code, resp := a.do("GET", "/api/host-name-check?name=http%3A%2F%2Fhops.example.lan%3A18431%2F", nil)
	want := `"http://hops.example.lan:18431/": that is a whole address. Type only the name in it: hops.example.lan.`
	if code != http.StatusOK || resp["problem"] != want || resp["name"] != nil {
		t.Fatalf("a whole address: %d %v, want %q", code, resp, want)
	}
	code, resp = a.do("GET", "/api/host-name-check?name=HOPS.Example.LAN.", nil)
	if code != http.StatusOK || resp["name"] != "hops.example.lan" || resp["problem"] != nil {
		t.Fatalf("a good name: %d %v", code, resp)
	}
	if code, _ := a.do("POST", "/api/host-name-check?name=x", nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", code)
	}
}

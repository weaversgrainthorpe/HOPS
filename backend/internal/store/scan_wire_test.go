package store

import (
	"context"
	"encoding/json"
	"testing"
)

// The latest scan as GET /api/discovery/scan sends it (phase 3.7b, the wire): the store's read, named in
// camelCase, its times UTC ending in Z (tenet 13), its lists [] never null, and a group a restored check left out
// still absent (an unknown number, never 0).

func wireOf(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	must(t, err)
	var m map[string]any
	must(t, json.Unmarshal(b, &m))
	return m
}

func TestTheLatestScanIsSentInTheWireForm(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	fillScan(t, db, run)
	got, err := ReadScan(ctx, db)
	must(t, err)
	m := wireOf(t, ScanAnswer{Scan: got})
	s, ok := m["scan"].(map[string]any)
	if !ok {
		t.Fatalf("no scan in %v", m)
	}
	if s["startedAt"] != "1970-01-01T00:00:00Z" || s["source"] != "network" || s["ranges"] != "192.168.1.0/24" ||
		s["state"] != "running" || s["domainTried"] != "example.lan" {
		t.Errorf("scan's own fields: %v", s)
	}
	if _, has := s["finishedAt"]; has {
		t.Errorf("a running scan sent a finish time: %v", s["finishedAt"])
	}
	for _, key := range []string{"StartedAt", "FinishedAt", "Results", "Edits"} {
		if _, has := s[key]; has {
			t.Errorf("Go name %s sent", key)
		}
	}
	results, _ := s["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("results: %v", s["results"])
	}
	r := results[0].(map[string]any)
	if r["name"] != "Plex" || r["pageIconUrl"] != "http://192.168.1.10:32400/favicon.ico" || r["choice"] != "none" ||
		r["added"] != false || r["id"] == nil {
		t.Errorf("result: %v", r)
	}
	e, _ := r["edits"].(map[string]any)
	codes, _ := e["upCodes"].([]any)
	if e["name"] != "My Plex" || e["icon"] != "mdi:server" || len(codes) != 1 ||
		codes[0].(map[string]any)["from"] != float64(200) || codes[0].(map[string]any)["to"] != float64(299) {
		t.Errorf("edits: %v", e)
	}
	if d, _ := r["domain"].(map[string]any); d["outcome"] != "same" || d["words"] == "" || d["words"] == nil {
		t.Errorf("domain check: %v", r["domain"])
	}
	if g, _ := s["gateway"].(map[string]any); g["state"] != "checked" || g["inRange"] != true {
		t.Errorf("gateway: %v", s["gateway"])
	}
	if l, _ := s["leftOut"].([]any); len(l) != 1 || l[0].(map[string]any)["words"] == "" {
		t.Errorf("left out: %v", s["leftOut"])
	}
	if w, _ := s["warnings"].([]any); len(w) != 1 || w[0].(map[string]any)["kind"] != "names-missing" {
		t.Errorf("warnings: %v", s["warnings"])
	}
	if c, _ := s["fileGroupCounts"].(map[string]any); c["lookup"] != float64(1) {
		t.Errorf("file group counts: %v", s["fileGroupCounts"])
	}

	// Finished: its finish time, in UTC with a Z.
	_, err = FinishScan(ctx, db, run, ScanEnd{State: "complete", At: 1_765_000_000_000})
	must(t, err)
	got, err = ReadScan(ctx, db)
	must(t, err)
	if f := wireOf(t, got)["finishedAt"]; f != "2025-12-06T05:46:40Z" {
		t.Errorf("finishedAt %v", f)
	}
}

func TestAnEmptyLatestScanSendsEmptyListsAndNoScanSendsNull(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	if m := wireOf(t, ScanAnswer{}); m["scan"] != nil {
		t.Errorf("no scan sent as %v, not null", m["scan"])
	} else if _, has := m["scan"]; !has {
		t.Error("no scan left the field out; it is sent as null")
	}
	startNetwork(t, db)
	got, err := ReadScan(ctx, db)
	must(t, err)
	s := wireOf(t, got)
	for _, key := range []string{"results", "leftOut", "slowHosts", "fileEntries", "warnings"} {
		if l, ok := s[key].([]any); !ok || len(l) != 0 {
			t.Errorf("%s sent as %v, not []", key, s[key])
		}
	}
}

// Phase 3.7c E2 (a): a file check's every group is counted and sent (0 when empty), and nothing on the wire says a
// backup left a group out: a backup keeps a check whole.
func TestAFileCheckSendsEveryGroupCounted(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	_, err := StartScan(ctx, db, NewScan{Source: "file", File: fileFactsForTest(), At: 100})
	must(t, err)
	got, err := ReadScan(ctx, db)
	must(t, err)
	s := wireOf(t, got)
	c, _ := s["fileGroupCounts"].(map[string]any)
	for _, g := range FileGroups {
		if v, has := c[g]; !has || (g != "not-read" && v != float64(0)) {
			t.Errorf("group %s sent as %v (has %v), want counted", g, v, has)
		}
	}
	for _, k := range []string{"privateEntriesLeftOut", "privateEntriesWords"} {
		if v, has := s[k]; has {
			t.Errorf("%s sent (%v): a backup no longer leaves a check's addresses out", k, v)
		}
	}
}

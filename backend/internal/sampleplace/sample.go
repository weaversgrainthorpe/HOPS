package sampleplace

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// SampleConfig is the configuration a fresh install starts with (and a
// factory reset restores): the 3.2 sample (design/specs/2026-11-20-sample-
// dashboards-design.md). Two native v3 dashboards, always named so (owner,
// 2026-12-09): Sample 3.2, /sample-3-2 (tabs Home, Homelab, Tiles, Folders and
// Look: a calm Home of well-known public sites, then HOPS's features), and
// Admin tools 3.2, /admin-tools-3-2, Admin only. Every
// internal address is a made-up name under .lan and every public one is a
// well-known site; status checks are off for both dashboards (only the three
// Status dots tiles on the Tiles tab have their own check On, for when they
// are turned on); every icon and picture is packaged (TestSample_* assert all
// of these). An upgrade adds it once (sample_add.go).
//
//go:embed sample.json
var SampleConfig string

// SampleDoc returns a fresh, verified copy of the Sample document.
func SampleDoc() (configdoc.Obj, error) { return parseSample(SampleConfig) }

// parseSample decodes raw as a v3 document and verifies it as the store and
// import paths do: schemaVersion 3, the current layout version, unique ids,
// and every dashboard well-formed (placements, folder minimums, tile URLs,
// size bounds). Anything else is an error; nothing is ever silently fixed.
func parseSample(raw string) (configdoc.Obj, error) {
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, fmt.Errorf("default config is not valid JSON: %w", err)
	}
	if err := configdoc.VerifyIDs(doc); err != nil {
		return nil, fmt.Errorf("default config verification failed: %w", err)
	}
	if err := configdoc.CheckLayoutVersion(doc); err != nil {
		return nil, fmt.Errorf("default config verification failed: %w", err)
	}
	ds, _ := doc["dashboards"].([]any)
	if len(ds) == 0 {
		return nil, fmt.Errorf("default config verification failed: no dashboards")
	}
	for _, d := range ds {
		dash, ok := d.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("default config verification failed: a dashboard is not an object")
		}
		if err := configdoc.VerifyDashboard(dash); err != nil {
			return nil, fmt.Errorf("default config verification failed: %w", err)
		}
	}
	return doc, nil
}

package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"testing"

	"gopkg.in/yaml.v3"
)

// legacyDetect is a deliberately frozen, verbatim copy of the v2.2.1
// converters.DetectFormat branches for YAML and JSON-object detection. It
// stands in for an older HOPS install receiving a v3 export.
func legacyDetect(data []byte) (string, error) {
	var yamlMap map[string]interface{}
	if err := yaml.Unmarshal(data, &yamlMap); err == nil {
		if _, hasServices := yamlMap["services"]; hasServices {
			return "homer", nil
		}
		if _, hasSections := yamlMap["sections"]; hasSections {
			return "dashy", nil
		}
	}
	var jsonMap map[string]interface{}
	if err := json.Unmarshal(data, &jsonMap); err == nil {
		if _, hasDashboards := jsonMap["dashboards"]; hasDashboards {
			return "hops", nil
		}
	}
	var jsonArray []map[string]interface{}
	if err := json.Unmarshal(data, &jsonArray); err == nil {
		if len(jsonArray) > 0 {
			first := jsonArray[0]
			if _, hasTitle := first["title"]; hasTitle {
				if _, hasURL := first["url"]; hasURL {
					return "heimdall", nil
				}
			}
		}
	}
	return "", fmt.Errorf("unknown dashboard format")
}

// HOPS 2.2.1 takes any JSON with a top-level "dashboards" key as its own file: an export of this HOPS keeps its lists
// inside "content", so an older HOPS refuses it as a kind of file it can't read, never misreads it (was
// TestExportEnvelope_RejectedByV2Detector, on the old copy).
func TestExportTablesRejectedByV2Detector(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	ids := indexIDs(t, r)
	for _, q := range []string{"?scope=dashboards", "?dashboardId=" + url.QueryEscape(ids[0])} {
		code, data, _ := exportGet(t, h, "/api/config/export"+q)
		if code != 200 {
			t.Fatalf("export%s: %d %s", q, code, data)
		}
		if got, err := legacyDetect(data); err == nil {
			t.Errorf("export%s is taken by the v2.2.1 detector as %q", q, got)
		}
		var top map[string]json.RawMessage
		if err := json.Unmarshal(data, &top); err != nil {
			t.Fatal(err)
		}
		if _, has := top["content"]; !has {
			t.Errorf("export%s has no content: %s", q, data)
		}
	}
}

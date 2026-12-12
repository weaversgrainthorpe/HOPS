package store

import "strings"

// The answers and bodies of Settings › Discovery › Detectors' routes (api/discovery_detectors.go, 3.7b step b12):
// the list is DetectorsAnswer (detectors_list.go). Their browser types are generated (cmd/twinsgen), so the page
// sends and reads them as they are.

// DetectorSave is what Add detector and a detector's Edit… send: its whole definition (a save replaces it).
type DetectorSave struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Icon is a pointer: "" nothing chosen (no icon), "none" No icon, a built-in icon's key ("mdi:server",
	// "app:plex"), or "yours:<id>". Category is a discovery category's ref ("" = Other).
	Icon       string              `json:"icon"`
	Category   string              `json:"category"`
	URLPath    string              `json:"urlPath"`
	Confidence string              `json:"confidence"` // "" = medium
	Enabled    bool                `json:"enabled"`
	Ports      []int               `json:"ports"`
	Rules      map[string][]string `json:"rules"` // by DetectorRuleKinds; a kind absent or [] = none
}

// Definition is the detector s describes, with its id (0 for a new one of yours).
func (s DetectorSave) Definition(id int64) Detector {
	conf := strings.TrimSpace(s.Confidence)
	if conf == "" {
		conf = "medium"
	}
	rules := map[string][]string{}
	for kind, l := range s.Rules {
		if len(l) > 0 {
			rules[kind] = append([]string(nil), l...)
		}
	}
	return Detector{ID: id, Name: s.Name, Description: strings.TrimSpace(s.Description), Icon: strings.TrimSpace(s.Icon),
		Category: strings.TrimSpace(s.Category), URLPath: strings.TrimSpace(s.URLPath), Confidence: conf, Enabled: s.Enabled,
		Ports: append([]int(nil), s.Ports...), Rules: rules}
}

// DetectorSwitch is a detector switched on or off: yours, or a built-in (store.SwitchBuiltIn).
type DetectorSwitch struct {
	Enabled *bool `json:"enabled"`
}

// DetectorSaved is Add detector's and Edit…'s answer: the detector's ref (yours:<id>, or the built-in's key).
type DetectorSaved struct {
	Ref string `json:"ref"`
	// Warning: what the admin must also be told (that the backup HOPS takes before each change couldn't be made:
	// tenet 9, said on every write as the pictures' writes say it).
	Warning string `json:"warning,omitempty"`
}

// DetectorChanged is the answer of a change with nothing more to say: on or off, Keep mine, Reset to built-in.
type DetectorChanged struct {
	OK      bool   `json:"ok"`
	Warning string `json:"warning,omitempty"`
}

// DetectorDeleted is a detector of yours deleted: how many results of the latest scan went with it.
type DetectorDeleted struct {
	Results int    `json:"results"`
	Warning string `json:"warning,omitempty"`
}

// DetectorsReset is Reset all to built-in's answer: how many built-ins you had changed went back.
type DetectorsReset struct {
	Reset   int    `json:"reset"`
	Warning string `json:"warning,omitempty"`
}

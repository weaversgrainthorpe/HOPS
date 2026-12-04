package configdoc

import (
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Effective is a dashboard's settings after inheritance from the globals.
type Effective struct {
	// StatusChecksEnabled is the gate: true only when the global setting is on
	// and the dashboard is not Disabled (explicit false). A dashboard can stop
	// checks but never turn them on against the global (EffectiveStatusChecks).
	StatusChecksEnabled        bool
	StatusCheckIntervalMinutes int
	StatusCheckTimeoutSeconds  int
	EditIdleTimeoutMinutes     int
	AnimatedFolderBackgrounds  bool
}

// SettingKeys maps each DashboardSettings JSON key to its global settings key.
var SettingKeys = map[string]string{
	"statusChecksEnabled":        settings.KeyStatusChecksEnabled,
	"statusCheckIntervalMinutes": settings.KeyStatusCheckIntervalMinutes,
	"statusCheckTimeoutSeconds":  settings.KeyStatusCheckTimeoutSeconds,
	"editIdleTimeoutMinutes":     settings.KeyEditModeIdleTimeoutMinutes,
	"animatedFolderBackgrounds":  settings.KeyFoldersAnimatedBackgrounds,
}

// overrideLabels name each dashboard setting as Edit dashboard › Settings
// labels its row (the global setting's label, frontend SETTING_LABELS), so a
// refusal never shows a key.
var overrideLabels = map[string]string{
	"statusChecksEnabled":        "Status checks for tiles in this dashboard",
	"statusCheckIntervalMinutes": "Check every",
	"statusCheckTimeoutSeconds":  "Wait for an answer for",
	"editIdleTimeoutMinutes":     "Leave edit mode after",
	"animatedFolderBackgrounds":  "Moving folder backgrounds",
}

// overrideLabel is k's row label in quotes, or the key itself for one without
// a label (a newer page).
func overrideLabel(k string) string {
	if l, ok := overrideLabels[k]; ok {
		return `"` + l + `"`
	}
	return fmt.Sprintf("%q", k)
}

// settingsKeys is the sorted key list, derived from SettingKeys so the two
// can never drift.
var settingsKeys = func() []string {
	keys := make([]string, 0, len(SettingKeys))
	for k := range SettingKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}()

// asInt accepts any JSON-decoded or Go integer, and whole-valued floats.
func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if n == math.Trunc(n) && math.Abs(n) < 1<<31 {
			return int(n), true
		}
	}
	return 0, false
}

// overrideString renders a non-null override as the string form the global
// settings validator expects. ok is false when the type is wrong for the key.
func overrideString(svc settings.Reader, jsonKey string, v any) (string, bool) {
	def, _ := settings.Lookup(SettingKeys[jsonKey])
	switch def.Type {
	case "bool":
		b, ok := v.(bool)
		return strconv.FormatBool(b), ok
	case "enum", "log_level":
		s, ok := v.(string)
		return s, ok
	default: // integer-typed
		n, ok := asInt(v)
		return strconv.Itoa(n), ok
	}
}

// Resolve returns the dashboard's effective settings: each non-null override
// wins, otherwise the global value; statusChecksEnabled is the gate instead
// (global on and the dashboard not Disabled). Writes are gated by ValidateOverrides, so a
// stored override that is the wrong type or out of range is unexpected; it
// falls back to the global and is logged at WARN (never silently coerced).
func Resolve(svc settings.Reader, dash Obj) Effective {
	id, _ := dash["id"].(string)
	var ov Obj
	if raw := dash["settings"]; raw != nil {
		if m, ok := raw.(Obj); ok {
			ov = m
		} else {
			slog.Warn("dashboard settings is not an object; using globals for every key",
				"component", "configdoc", "dashboard", id, "type", fmt.Sprintf("%T", raw))
		}
	}

	// pick returns the override as a validated string, or the global value.
	pick := func(jsonKey string) string {
		gk := SettingKeys[jsonKey]
		v, present := ov[jsonKey]
		if !present || v == nil {
			return svc.Text(gk)
		}
		s, ok := overrideString(svc, jsonKey, v)
		if ok {
			if err := checkOverride(gk, s); err == nil {
				return s
			} else {
				slog.Warn("dashboard setting override invalid; using global",
					"component", "configdoc", "dashboard", id, "key", jsonKey, "error", err)
				return svc.Text(gk)
			}
		}
		slog.Warn("dashboard setting override has wrong type; using global",
			"component", "configdoc", "dashboard", id, "key", jsonKey, "value", fmt.Sprintf("%v", v))
		return svc.Text(gk)
	}
	toInt := func(s, gk string) int {
		if n, err := strconv.Atoi(s); err == nil {
			return n
		}
		return svc.Int(gk)
	}
	gateOpen, _, _ := EffectiveStatusChecks(svc, dash, nil, nil, nil)
	return Effective{
		StatusChecksEnabled:        gateOpen,
		StatusCheckIntervalMinutes: toInt(pick("statusCheckIntervalMinutes"), settings.KeyStatusCheckIntervalMinutes),
		StatusCheckTimeoutSeconds:  toInt(pick("statusCheckTimeoutSeconds"), settings.KeyStatusCheckTimeoutSeconds),
		EditIdleTimeoutMinutes:     toInt(pick("editIdleTimeoutMinutes"), settings.KeyEditModeIdleTimeoutMinutes),
		AnimatedFolderBackgrounds:  pick("animatedFolderBackgrounds") == "true",
	}
}

// ValidateOverrides checks each non-null override against the global key's
// validator. Unknown keys and wrong types are errors.
func ValidateOverrides(svc settings.Reader, overrides Obj) error {
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		gk, known := SettingKeys[k]
		if !known {
			return fmt.Errorf("unknown dashboard setting %q", k)
		}
		v := overrides[k]
		if v == nil {
			continue
		}
		s, ok := overrideString(svc, k, v)
		if !ok {
			return fmt.Errorf("dashboard setting %q: wrong type %T", k, v)
		}
		if err := checkOverride(gk, s); err != nil {
			return fmt.Errorf("%s: %w", overrideLabel(k), err)
		}
	}
	return nil
}

// InvalidOverride is a stored dashboard override HOPS can't use (the wrong
// type, or a value no longer allowed), so the global value applies instead.
type InvalidOverride struct {
	Key    string // the DashboardSettings JSON key
	Label  string // its row label in Edit dashboard › Settings, unquoted
	Stored string // the stored value as it reads
	Global string // the global value used instead
}

// InvalidOverrides lists dash's stored overrides that Resolve (and the status
// gate) can't use, in key order, so the admin is told rather than finding
// checks or edit mode quietly following the global value while the dialog
// shows the stored one (Task 162, M4). A settings block that isn't an object
// at all is one entry with an empty Key.
func InvalidOverrides(svc settings.Reader, dash Obj) []InvalidOverride {
	raw := dash["settings"]
	if raw == nil {
		return nil
	}
	ov, ok := raw.(Obj)
	if !ok {
		return []InvalidOverride{{Stored: fmt.Sprintf("%v", raw)}}
	}
	var out []InvalidOverride
	for _, k := range settingsKeys {
		v, present := ov[k]
		if !present || v == nil {
			continue
		}
		gk := SettingKeys[k]
		s, ok := overrideString(svc, k, v)
		if ok && checkOverride(gk, s) == nil {
			continue
		}
		label := k
		if l, has := overrideLabels[k]; has {
			label = l
		}
		out = append(out, InvalidOverride{Key: k, Label: label, Stored: shownValue(svc, gk, fmt.Sprintf("%v", v)), Global: shownValue(svc, gk, svc.Text(gk))})
	}
	return out
}

// shownValue says a setting's value as a person reads it: "on"/"off", or a
// length of time in the shared words ("1 minute", "1 hour 30 minutes"); a
// wrong amount (0 or less) as stored, with its unit; anything else as it is.
func shownValue(svc settings.Reader, globalKey, v string) string {
	def, _ := settings.Lookup(globalKey)
	unit, per := "", time.Duration(0)
	switch def.Type {
	case "bool":
		switch v {
		case "true":
			return "on"
		case "false":
			return "off"
		}
		return v
	case "duration_seconds":
		unit, per = "second", time.Second
	case "duration_minutes":
		unit, per = "minute", time.Minute
	case "duration_hours":
		unit, per = "hour", time.Hour
	}
	n, err := strconv.Atoi(v)
	if unit == "" || err != nil {
		return v
	}
	if n > 0 {
		// A length of time in THE words every length is said in (hopstime.DurationWords).
		return hopstime.DurationWords(time.Duration(n) * per)
	}
	// Zero or less is the wrong value being named: said as stored, in its unit.
	return strconv.Itoa(n) + " " + unit + "s"
}

// checkOverride checks a dashboard's own value with its global setting's own check (one rule, the
// same words).
func checkOverride(globalKey, value string) error {
	_, err := settings.CheckValue(globalKey, value)
	return err
}

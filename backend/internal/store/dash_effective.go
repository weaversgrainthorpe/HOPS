package store

import "github.com/weaversgrainthorpe/HOPS/internal/settings"

// The one rule for a dashboard's settings in effect: its own value where it has one (DashSettings; the tables' CHECKs
// hold each to its global setting's own range), else the global setting it follows (configdoc.SettingKeys). The checker (checkedTiles), Edit dashboard ›
// Settings, the edit lease and the display block all use it.

// GlobalValues is what the rule reads of the global settings: a settings.Reader, or the checker's one read of them.
type GlobalValues interface {
	Int(key string) int
	Bool(key string) bool
}

// EffectiveSettings is a dashboard's settings in effect.
type EffectiveSettings struct {
	// StatusChecksEnabled is the gate: true only when the global setting is On and the dashboard's own is not Off. A
	// dashboard can stop the checks, never turn them on against the global setting.
	StatusChecksEnabled        bool
	StatusCheckIntervalMinutes int
	StatusCheckTimeoutSeconds  int
	EditIdleTimeoutMinutes     int
	AnimatedFolderBackgrounds  bool
}

// ChecksOff reports whether the dashboard's own status checks setting is Off (its only value besides following the
// global setting).
func (s DashSettings) ChecksOff() bool {
	return s.StatusChecksEnabled != nil && !*s.StatusChecksEnabled
}

// Effective is s in effect, with global for each setting s has no value of its own for.
func (s DashSettings) Effective(global GlobalValues) EffectiveSettings {
	num := func(own *int, key string) int {
		if own != nil {
			return *own
		}
		return global.Int(key)
	}
	e := EffectiveSettings{
		StatusChecksEnabled:        global.Bool(settings.KeyStatusChecksEnabled) && !s.ChecksOff(),
		StatusCheckIntervalMinutes: num(s.StatusCheckIntervalMinutes, settings.KeyStatusCheckIntervalMinutes),
		StatusCheckTimeoutSeconds:  num(s.StatusCheckTimeoutSeconds, settings.KeyStatusCheckTimeoutSeconds),
		EditIdleTimeoutMinutes:     num(s.EditIdleTimeoutMinutes, settings.KeyEditModeIdleTimeoutMinutes),
		AnimatedFolderBackgrounds:  global.Bool(settings.KeyFoldersAnimatedBackgrounds),
	}
	if s.AnimatedFolderBackgrounds != nil {
		e.AnimatedFolderBackgrounds = *s.AnimatedFolderBackgrounds
	}
	return e
}

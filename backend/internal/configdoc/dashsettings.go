package configdoc

import (
	"sort"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// SettingKeys maps each of a dashboard's own settings (its key under "settings", as the converter writes it and the
// tables' wire form names it, store.DashSettings) to the global setting it follows when it has no value of its own.
// What is in effect is the store's rule (store.DashSettings.Effective).
var SettingKeys = map[string]string{
	"statusChecksEnabled":        settings.KeyStatusChecksEnabled,
	"statusCheckIntervalMinutes": settings.KeyStatusCheckIntervalMinutes,
	"statusCheckTimeoutSeconds":  settings.KeyStatusCheckTimeoutSeconds,
	"editIdleTimeoutMinutes":     settings.KeyEditModeIdleTimeoutMinutes,
	"animatedFolderBackgrounds":  settings.KeyFoldersAnimatedBackgrounds,
}

// settingsKeys is SettingKeys' keys, sorted: each converted dashboard has every one (null: follow the global).
var settingsKeys = func() []string {
	keys := make([]string, 0, len(SettingKeys))
	for k := range SettingKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}()

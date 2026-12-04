package api

import (
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// settingUnusable: the stored value of key can't be used, so HOPS runs on its default. The setting's row on
// Settings › Global settings says so (store.SettingValue.Unusable has the words), and so does a sticky
// notice: the setting's own (Number of backups kept, the time zone) or settingsUnusableNotice for the rest.
func settingUnusable(svc *store.LiveSettings, key string) bool {
	v, ok := svc.Snapshot().Get(key)
	return ok && v.Unusable != ""
}

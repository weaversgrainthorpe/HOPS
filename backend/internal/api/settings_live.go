package api

import (
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// settingUnusable: the stored value of key can't be used, so HOPS runs on its default (the Settings page and
// a notice say so; store.SettingValue.Unusable has the words).
func settingUnusable(svc *store.LiveSettings, key string) bool {
	v, ok := svc.Snapshot().Get(key)
	return ok && v.Unusable != ""
}

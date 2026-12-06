package api

import (
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// globalSettingsLink is Settings › Global settings, where every setting is saved.
var globalSettingsLink = &noticeLink{Href: "/settings/global", Label: "Settings › Global settings"}

// settingsUnusableNotice is the sticky admin notice for every saved setting HOPS can't use (one a later
// release wrote before a downgrade, or another program): HOPS runs on that setting's default, and that is
// never said only in the log or on the setting's own row (R2). It names each setting as its page does and
// goes once each is saved again (the copy in memory is read again after every save). Number of backups
// kept and the time zone have their own notices, with their own words, so they are left to those.
func (r *Router) settingsUnusableNotice() (notice, bool) {
	var names []string
	for _, v := range r.settings.Snapshot().Unusable() {
		if v.Key == settings.KeyBackupCount || v.Key == settings.KeyTimeZone {
			continue
		}
		names = append(names, `"`+store.SettingLabel(v.Key)+`"`)
	}
	if len(names) == 0 {
		return notice{}, false
	}
	text := fmt.Sprintf("HOPS can't use the saved value of %s, so it uses its default. "+
		"Open Settings › Global settings, choose a value for it and click Save.", names[0])
	if len(names) > 1 {
		text = fmt.Sprintf("HOPS can't use the saved values of %s settings, so it uses its defaults for them: %s. "+
			"Open Settings › Global settings, choose a value for each one and click Save.", counted.Text(len(names)), strings.Join(names, ", "))
	}
	return notice{ID: "settings-unusable", Text: text, Level: "warning", Sticky: true, Link: globalSettingsLink}, true
}

package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// A saved setting HOPS can't use (one a later release wrote, or another program) runs on its default: a
// sticky notice names each one and says where to put it right, and goes once they are saved again. Number
// of backups kept and the time zone have notices of their own, so they aren't said twice.
func TestSettingsUnusableNotice_NamesEachSettingAndGoesWhenSaved(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, "", nil, map[string]string{
		rawSettingPrefix + "discovery_max_parallel_probes": "0",
		rawSettingPrefix + "status_interval_minutes":       "99999999",
		rawSettingPrefix + "backup_count":                  "2",
	}, t.TempDir())
	n, ok := r.settingsUnusableNotice()
	if !ok || !n.Sticky || n.Level != "warning" || n.ID != "settings-unusable" {
		t.Fatalf("the notice: %+v (%v)", n, ok)
	}
	want := `HOPS can't use the saved values of 2 settings, so it uses its defaults for them: ` +
		`"Check every", "Devices scanned at once". ` +
		`Open Settings › Global settings, choose a value for each one and click Save.`
	if n.Text != want {
		t.Fatalf("words:\n got %s\nwant %s", n.Text, want)
	}
	if n.Link == nil || n.Link.Href != "/settings/global" {
		t.Fatalf("link: %+v", n.Link)
	}

	c := newClient(t, h)
	if w := c.rawReq("PUT", "/api/settings/"+settings.KeyDiscoveryMaxParallelProbes, []byte(`{"value":"64"}`), "application/json"); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	n, ok = r.settingsUnusableNotice()
	want = `HOPS can't use the saved value of "Check every", so it uses its default. ` +
		`Open Settings › Global settings, choose a value for it and click Save.`
	if !ok || n.Text != want {
		t.Fatalf("one left:\n got %s\nwant %s", n.Text, want)
	}
	if w := c.rawReq("DELETE", "/api/settings/"+settings.KeyStatusCheckIntervalMinutes, nil, ""); w.Code != 200 {
		t.Fatalf("reset: %d %s", w.Code, w.Body.String())
	}
	if n, ok := r.settingsUnusableNotice(); ok {
		t.Fatalf("still said after both were saved: %+v", n)
	}
	// Number of backups kept is still unusable, and still has its own notice only.
	if noticeByID(r.backupNotices(true), "backup-count-unreadable") == nil {
		t.Fatal("the backup count's own notice is gone")
	}
}

// Nothing unusable: no notice.
func TestSettingsUnusableNotice_NoneWhenEverySettingIsUsable(t *testing.T) {
	r, _, _ := setupTestRouterCore(t, "", nil, nil, t.TempDir())
	if n, ok := r.settingsUnusableNotice(); ok {
		t.Fatalf("a notice with nothing wrong: %+v", n)
	}
}

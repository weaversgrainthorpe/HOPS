package store

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/settings/settingstest"
)

// A dashboard's settings in effect: its own where it has one, else the global setting; its status checks setting
// can stop the checks (Off) but never turn them on against the global one (was configdoc's TestResolve_*).
func TestDashSettingsEffective(t *testing.T) {
	global := settingstest.New()
	none := DashSettings{}.Effective(global)
	if !none.StatusChecksEnabled || none.StatusCheckIntervalMinutes != 5 || none.StatusCheckTimeoutSeconds != 10 ||
		none.EditIdleTimeoutMinutes != 15 || !none.AnimatedFolderBackgrounds {
		t.Errorf("with none of its own: %+v, want the global settings", none)
	}
	own := DashSettings{StatusCheckIntervalMinutes: new(2), StatusCheckTimeoutSeconds: new(30), EditIdleTimeoutMinutes: new(60),
		AnimatedFolderBackgrounds: new(false)}.Effective(global)
	if !own.StatusChecksEnabled || own.StatusCheckIntervalMinutes != 2 || own.StatusCheckTimeoutSeconds != 30 ||
		own.EditIdleTimeoutMinutes != 60 || own.AnimatedFolderBackgrounds {
		t.Errorf("with its own: %+v", own)
	}
	off := DashSettings{StatusChecksEnabled: new(false)}
	if !off.ChecksOff() || off.Effective(global).StatusChecksEnabled {
		t.Error("its status checks Off: the checks must be off")
	}
	if err := global.Set(settings.KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []DashSettings{{}, off, {StatusChecksEnabled: new(true)}} {
		if s.Effective(global).StatusChecksEnabled {
			t.Errorf("global Off, dashboard %+v: the checks must be off", s)
		}
	}
}

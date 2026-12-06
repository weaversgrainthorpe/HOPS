package store

import (
	"context"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Controller, 2026-12-06: the pages HOPS shows before it can serve itself (the "HOPS is updating" page, the "can't
// start safely" page) listen where HOPS itself will: the port and Listen on saved in the data, whatever its form,
// worked out by the one rule the upgrade carries them by. Before an upgrade, SavedListen reads what the upgrade
// will make of the old settings; after it, today's settings row: the two agree, for every old release.
func TestSavedListenIsWhereHOPSWillListen(t *testing.T) {
	ctx := context.Background()
	for _, rel := range []string{"v2.2.1", "v3.0.1", "v3.1.0", "3.2-dev"} {
		for _, raw := range []string{"18094", "8080", "70000", "not a port"} {
			t.Run(rel+" "+raw, func(t *testing.T) {
				shortBudget(t)
				doc := "configdoc/testdata/v2_basic.v31.json"
				if rel == "v2.2.1" {
					doc = "configdoc/testdata/v2_basic.json"
				}
				in := oldInstall(t, rel, doc, `UPDATE app_settings SET value = '`+raw+`' WHERE key = 'server.port'`)
				port, listen, err := SavedListen(ctx, in.db)
				if err != nil {
					t.Fatal(err)
				}
				in.mustUpgrade()
				s, err := ReadSettings(ctx, in.db)
				if err != nil {
					t.Fatal(err)
				}
				if want := s.Int(settings.KeyServerPort); port != want {
					t.Errorf("before the upgrade %d, after it HOPS listens on %d", port, want)
				}
				if want := s.mustGet(settings.KeyServerListen).Value; listen != want {
					t.Errorf("Listen on before the upgrade %q, after it %q", listen, want)
				}
				if raw == "18094" && port != 18094 {
					t.Errorf("the saved port 18094 reads as %d", port)
				}
				// Data in today's form: today's settings row.
				if p, l, err := SavedListen(ctx, in.db); err != nil || p != port || l != listen {
					t.Errorf("after the upgrade %d %q %v, want %d %q", p, l, err, port, listen)
				}
			})
		}
	}
	// 3.2-dev builds saved Listen on too.
	in := oldInstall(t, "3.2-dev", "configdoc/testdata/v2_basic.v31.json", `UPDATE app_settings SET value = 'local' WHERE key = 'server.listen'`)
	if _, l, err := SavedListen(ctx, in.db); err != nil || l != settings.ListenLocal {
		t.Errorf("3.2-dev Listen on %q %v, want local", l, err)
	}
	// A fresh install (no tables yet): HOPS's defaults.
	if p, l, err := SavedListen(ctx, openIn(t, t.TempDir())); err != nil || p != 8080 || l != settings.ListenAll {
		t.Errorf("fresh install %d %q %v, want 8080 all", p, l, err)
	}
	// Data HOPS can't read: an error, never a made-up port.
	bad := openIn(t, t.TempDir())
	if _, err := bad.Exec(`CREATE TABLE something_else (x)`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SavedListen(ctx, bad); err == nil {
		t.Error("data HOPS can't read gave a port")
	}
}

// Review 3.6c list fixes, M5: old data with no settings table at all. The upgrade reads that as "every setting has
// HOPS's default" (old-table-missing), so HOPS then listens on the default port; the start page must say the same,
// never an error that sends it to a remembered port.
func TestSavedListenWithNoSettingsTableIsTheDefault(t *testing.T) {
	ctx := context.Background()
	for _, rel := range []string{"v2.2.1", "v3.1.0"} {
		t.Run(rel, func(t *testing.T) {
			shortBudget(t)
			doc := "configdoc/testdata/v2_basic.v31.json"
			if rel == "v2.2.1" {
				doc = "configdoc/testdata/v2_basic.json"
			}
			in := oldInstall(t, rel, doc, `DROP TABLE app_settings`)
			port, listen, err := SavedListen(ctx, in.db)
			if err != nil {
				t.Fatalf("no settings table: %v", err)
			}
			in.mustUpgrade()
			s, err := ReadSettings(ctx, in.db)
			if err != nil {
				t.Fatal(err)
			}
			if want := s.Int(settings.KeyServerPort); port != want {
				t.Errorf("before the upgrade %d, after it HOPS listens on %d", port, want)
			}
			if want := s.mustGet(settings.KeyServerListen).Value; listen != want {
				t.Errorf("Listen on before the upgrade %q, after it %q", listen, want)
			}
		})
	}
}
